// Package skillmgr installs portable skills and records their provenance.
package skillmgr

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const usage = `imoogi-emacs skill list [NAME] [--provider PROVIDER] [--scope SCOPE]
imoogi-emacs skill import HTTPS_URL|LOCAL_PATH [--subdir ZIP_FOLDER]
imoogi-emacs skill install [NAME] --provider PROVIDER [--scope SCOPE] [--allow-hooks]
imoogi-emacs skill status|used [NAME] --provider PROVIDER [--scope SCOPE]
imoogi-emacs skill remove NAME --provider PROVIDER [--scope SCOPE]

Providers: codex, claude-code, hermes, antigravity
Scopes: project (default), project-local, global
Sources: GitHub tree/blob links, raw SKILL.md, ZIP with resources, or local skill directory`

type options struct {
	action, name, provider, scope, subdir string
	hooks, scopeExplicit                  bool
}

func validScope(scope string) bool {
	return scope == "global" || scope == "project" || scope == "project-local"
}

func parse(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return o, errors.New(usage)
	}
	o.action = args[0]
	o.scope = "project"
	seen := map[string]bool{}
	for i := 1; i < len(args); i++ {
		v := args[i]
		if strings.HasPrefix(v, "--") {
			if seen[v] {
				return o, fmt.Errorf("repeated flag %s", v)
			}
			seen[v] = true
			if v == "--allow-hooks" && o.action == "install" {
				o.hooks = true
				continue
			}
			if i+1 >= len(args) {
				return o, fmt.Errorf("missing value for %s", v)
			}
			i++
			switch v {
			case "--provider":
				o.provider = args[i]
			case "--scope":
				o.scope = args[i]
				o.scopeExplicit = true
			case "--subdir":
				o.subdir = args[i]
			default:
				return o, fmt.Errorf("unknown option %s", v)
			}
		} else if o.name == "" {
			o.name = v
		} else {
			return o, errors.New(usage)
		}
	}
	switch o.action {
	case "list":
		if o.name != "" && !validSkillName(o.name) || seen["--subdir"] {
			return o, errors.New(usage)
		}
		if seen["--provider"] && !ValidProvider(o.provider) {
			return o, errors.New("unknown provider")
		}
		if !validScope(o.scope) {
			return o, errors.New(usage)
		}
	case "import":
		if o.name == "" || seen["--scope"] || seen["--provider"] {
			return o, errors.New(usage)
		}
	case "install", "status", "remove", "used":
		if !ValidProvider(o.provider) {
			return o, errors.New("select --provider codex, claude-code, hermes or antigravity")
		}
		if o.name == "" && o.action != "remove" {
			o.name = DefaultSkill
		}
		if !validSkillName(o.name) || o.subdir != "" || !validScope(o.scope) {
			return o, errors.New(usage)
		}
	default:
		return o, errors.New(usage)
	}
	return o, nil
}

type receipt struct {
	Name       string `json:"name"`
	Provider   string `json:"provider"`
	Scope      string `json:"scope"`
	Source     string `json:"source"`
	Version    string `json:"version"`
	SourceHash string `json:"source_sha256"`
	Hash       string `json:"installed_sha256"`
}

func dataDir() (string, error) {
	root := os.Getenv("XDG_DATA_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".local", "share")
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("XDG_DATA_HOME must be absolute")
	}
	return filepath.Join(root, "imoogi", "skills"), nil
}

func writeJSON(file string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".imoogi-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}
func loadBundle(dir, name string) (bundle, error) {
	if name == DefaultSkill {
		return builtinBundle(), nil
	}
	var b bundle
	data, err := os.ReadFile(filepath.Join(dir, "catalog", name+".json"))
	if err != nil {
		return b, err
	}
	if err = json.Unmarshal(data, &b); err != nil {
		return b, err
	}
	if name != b.Name || digest(b.Files) != b.SHA256 {
		return b, errors.New("catalog integrity check failed")
	}
	for path := range b.Files {
		if !validAsset(path) {
			return b, errors.New("invalid catalog path")
		}
	}
	return b, nil
}

var errUnmanaged = errors.New("skill is unmanaged")

func readReceipt(dir string) (receipt, error) {
	var r receipt
	info, err := os.Lstat(dir)
	if err != nil {
		return r, err
	}
	if !info.IsDir() {
		return r, fmt.Errorf("expected a managed directory at %s", dir)
	}
	path := filepath.Join(dir, receiptFile)
	info, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, errUnmanaged
	}
	if err != nil {
		return r, err
	}
	if !info.Mode().IsRegular() {
		return r, fmt.Errorf("invalid install receipt in %s", dir)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(data, &r)
	return r, err
}

// Run dispatches the arguments following "imoogi-emacs skill".
func Run(args []string) error { return run(args, os.Stdout) }

// RunTo dispatches a skill command and writes the result to out.
func RunTo(args []string, out io.Writer) error { return run(args, out) }

func listSkills(o options, dir string, out io.Writer) error {
	if o.provider != "" || o.scopeExplicit {
		return listInstalled(o, out)
	}
	names := []string{DefaultSkill}
	entries, err := os.ReadDir(filepath.Join(dir, "catalog"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok && validSkillName(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		if o.name != "" && n != o.name {
			continue
		}
		b, err := loadBundle(dir, n)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", n, b.Version, b.SHA256, b.Source)
	}
	return nil
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	o, err := parse(args)
	if err != nil {
		return err
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if o.action == "list" {
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			// A new installation can list bundled and manually installed skills before any writes.
			return listSkills(o, dir, out)
		}
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	switch o.action {
	case "list":
		return listSkills(o, dir, out)
	case "import":
		b, err := importBundle(o.name, o.subdir, downloadClient)
		if err != nil {
			return err
		}
		if b.Name == DefaultSkill {
			return errors.New("name reserved by the embedded skill")
		}
		if err = writeJSON(filepath.Join(dir, "catalog", b.Name+".json"), b); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "imported %s %s\n", b.Name, b.SHA256)
		return err
	}
	scope := o.scope
	dest, err := skillPath(o.provider, scope, o.name)
	if errors.Is(err, errNoRepo) && !o.scopeExplicit && (o.action == "used" || o.action == "status") {
		scope = "global"
		dest, err = skillPath(o.provider, scope, o.name)
	}
	if err != nil {
		return err
	}
	r, err := readReceipt(dest)
	if errors.Is(err, os.ErrNotExist) && scope != "global" && o.action != "remove" {
		global, e := skillPath(o.provider, "global", o.name)
		if e != nil {
			return e
		}
		gr, e := readReceipt(global)
		if !errors.Is(e, os.ErrNotExist) {
			dest, scope, r, err = global, "global", gr, e
		}
	}
	if errors.Is(err, errUnmanaged) {
		return unmanaged(o, dir, dest, scope, out)
	}
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if exists && (r.Name != o.name || r.Provider != o.provider) {
		return errors.New("install ownership mismatch")
	}
	if exists && r.Scope != o.scope && r.Scope != "global" && o.action != "used" && o.action != "status" {
		return fmt.Errorf("installed under scope %s", r.Scope)
	}
	if exists && o.scope == "global" && r.Scope != "global" {
		return errors.New("install scope mismatch")
	}
	current := ""
	if exists {
		files, err := readTree(dest, true)
		if err != nil {
			return err
		}
		current = digest(files)
	}
	useFile := usageFile(dir, dest, r.Hash)
	switch o.action {
	case "install":
		b, err := loadBundle(dir, o.name)
		if err != nil {
			return err
		}
		if exists {
			if current != r.Hash {
				return errors.New("installed skill has local edits")
			}
			if r.SourceHash != b.SHA256 {
				return errors.New("catalog changed; remove the installed version before installing the new one")
			}
			fmt.Fprintf(out, "available %s (%s)\n", dest, r.Scope)
			return nil
		}
		files, err := adapt(b, o.provider, o.hooks)
		if err != nil {
			return err
		}
		if o.scope == "project-local" {
			files[".gitignore"] = asset{Data: []byte("*\n")}
		}
		r = receipt{b.Name, o.provider, o.scope, b.Source, b.Version, b.SHA256, digest(files)}
		if err = install(dest, files, r); err != nil {
			return err
		}
		fmt.Fprintf(out, "installed %s\n", dest)
		if o.provider == "hermes" && o.scope != "global" {
			fmt.Fprintln(out, "Hermes project discovery requires: hermes skills trust")
		}
	case "remove":
		if !exists {
			return fmt.Errorf("no %s installation at %s", o.scope, dest)
		}
		if r.Scope != o.scope || current != r.Hash {
			return errors.New("scope or contents changed; keeping installed files")
		}
		if err = os.RemoveAll(dest); err != nil {
			return err
		}
		fmt.Fprintf(out, "removed %s\n", dest)
	case "used":
		if !exists {
			return errors.New("no managed installation to record")
		}
		if err = writeJSON(useFile, time.Now().UTC()); err != nil {
			return err
		}
	case "status":
		result := map[string]any{"name": o.name, "provider": o.provider, "requested_scope": o.scope, "installed": exists, "managed": exists, "path": dest, "usage": "unobserved"}
		if exists {
			result["installation"] = r
			result["modified"] = current != r.Hash
			result["discovery"] = "installed in provider search path; runtime loading unverified"
			if o.provider == "hermes" && r.Scope != "global" {
				result["discovery"] = "requires project trust in Hermes"
			}
			if err = reportedUse(useFile, result); err != nil {
				return err
			}
			if err = addProviderStatus(o.provider, o.name, result); err != nil {
				return err
			}
		}
		return json.NewEncoder(out).Encode(result)
	}
	return nil
}

func install(dest string, files map[string]asset, r receipt) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".imoogi-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, a := range files {
		path := filepath.Join(stage, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if a.Executable {
			mode = 0755
		}
		if err = os.WriteFile(path, a.Data, mode); err != nil {
			return err
		}
	}
	// Verify the actual filesystem representation before publication (case aliases,
	// Unicode normalization, permissions and per-platform filename rules).
	written, err := readTree(stage, true)
	if err != nil {
		return err
	}
	if digest(written) != r.Hash {
		return errors.New("installed representation differs from the skill bundle")
	}
	if err = writeJSON(filepath.Join(stage, receiptFile), r); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}

func usageFile(dir, dest, hash string) string {
	return filepath.Join(dir, "usage", fmt.Sprintf("%x.json", sha256.Sum256([]byte(dest+"\x00"+hash))))
}
func reportedUse(useFile string, result map[string]any) error {
	data, err := os.ReadFile(useFile)
	if err == nil {
		var when time.Time
		if err = json.Unmarshal(data, &when); err != nil {
			return err
		}
		result["last_reported_use"] = when
		result["usage"] = "reported by skill used"
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func addProviderStatus(provider, name string, result map[string]any) error {
	if provider == "hermes" {
		// Hermes records by profile and skill name, not project or installed content hash.
		usagePath, err := skillPath("hermes", "global", ".usage.json")
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(usagePath)
		if err == nil {
			var records map[string]struct {
				Count *int       `json:"use_count"`
				Last  *time.Time `json:"last_used_at"`
			}
			if err = json.Unmarshal(raw, &records); err != nil {
				return fmt.Errorf("read Hermes usage: %w", err)
			}
			if record, ok := records[name]; ok {
				result["hermes_profile_usage"] = record
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if provider == "claude-code" {
		result["provider_usage_command"] = "/skill-doctor"
	}
	return nil
}
