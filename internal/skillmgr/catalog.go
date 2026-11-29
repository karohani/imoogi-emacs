package skillmgr

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

//go:embed builtin/SKILL.md
var builtin []byte

// DefaultSkill is the name of the Korean project-notes skill embedded in the binary.
const DefaultSkill = "imoogi-project-notes"
const maxBytes = 32 << 20
const maxFiles = 1024
const receiptFile = ".imoogi-install.json"

var validName = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func validSkillName(name string) bool {
	return len(name) <= 64 && validName.MatchString(name)
}

type asset struct {
	Data       []byte
	Executable bool
}
type bundle struct {
	Name    string
	Source  string
	Version string
	SHA256  string
	Files   map[string]asset
}

func digest(files map[string]asset) string {
	// encoding/json sorts map keys. Include executable permissions and relative paths.
	data, _ := json.Marshal(files)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func frontmatter(data []byte) (map[string]any, []byte, error) {
	// Keep the body bytes intact, including CRLF.
	line, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok || string(bytes.TrimSuffix(line, []byte("\r"))) != "---" {
		return nil, nil, errors.New("SKILL.md requires YAML frontmatter")
	}
	pos := 0
	for pos < len(rest) {
		end := bytes.IndexByte(rest[pos:], '\n')
		if end < 0 {
			end = len(rest) - pos
		}
		if string(bytes.TrimSuffix(rest[pos:pos+end], []byte("\r"))) == "---" {
			var meta map[string]any
			if err := yaml.Unmarshal(rest[:pos], &meta); err != nil {
				return nil, nil, err
			}
			body := rest[min(len(rest), pos+end+1):]
			return meta, body, nil
		}
		pos += end + 1
	}
	return nil, nil, errors.New("unclosed SKILL.md frontmatter")
}

func buildBundle(source string, files map[string]asset) (bundle, error) {
	meta, _, err := frontmatter(files["SKILL.md"].Data)
	if err != nil {
		return bundle{}, err
	}
	name, _ := meta["name"].(string)
	desc, _ := meta["description"].(string)
	if !validSkillName(name) || strings.TrimSpace(desc) == "" {
		return bundle{}, errors.New("SKILL.md requires a lowercase hyphenated name (1–64 characters) and a description")
	}
	sum := digest(files)
	version := sum[:12]
	if v := meta["version"]; v != nil {
		version = fmt.Sprint(v)
	}
	return bundle{name, source, version, sum, files}, nil
}

func builtinBundle() bundle {
	b, err := buildBundle("builtin", map[string]asset{"SKILL.md": {Data: builtin}})
	if err != nil {
		panic(err)
	}
	return b
}

func validAsset(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		switch strings.ToLower(part) {
		case ".git", ".gitmodules", ".gitattributes", ".gitignore", receiptFile:
			return false
		}
	}
	return true
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("skill exceeds size limit")
	}
	return b, err
}

func readFileLimited(file string, limit int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, limit)
}

func readTree(root string, installed bool) (map[string]asset, error) {
	files := map[string]asset{}
	var size int64
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if name == "." && entry.IsDir() {
			return nil
		}
		if installed && name == receiptFile && entry.Type().IsRegular() {
			return nil
		}
		if !(installed && name == ".gitignore") && !validAsset(name) {
			return fmt.Errorf("reserved or invalid skill path %q", name)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() || len(files) >= maxFiles {
			return fmt.Errorf("unsupported skill entry %q", name)
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := readLimited(f, maxBytes-size)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err != nil {
			return err
		}
		size += int64(len(data))
		files[name] = asset{data, info.Mode()&0111 != 0}
		return nil
	})
	return files, err
}

func archiveFiles(data []byte, subdir string) (map[string]asset, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	prefix := subdir
	if prefix != "" && !fs.ValidPath(prefix) {
		return nil, errors.New("invalid archive subdirectory")
	}
	if prefix == "" {
		var roots []string
		for _, f := range archive.File {
			if path.Base(f.Name) == "SKILL.md" {
				roots = append(roots, path.Dir(f.Name))
			}
		}
		if len(roots) != 1 {
			return nil, errors.New("archive must contain one SKILL.md, or select its folder with --subdir")
		}
		prefix = roots[0]
	}
	if prefix == "." {
		prefix = ""
	} else {
		prefix += "/"
	}
	files := map[string]asset{}
	var size int64
	for _, f := range archive.File {
		name, ok := strings.CutPrefix(f.Name, prefix)
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		if !validAsset(name) || !f.Mode().IsRegular() || len(files) >= maxFiles {
			return nil, fmt.Errorf("invalid archive entry %q", name)
		}
		if _, ok := files[name]; ok {
			return nil, fmt.Errorf("duplicate archive entry %q", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := readLimited(r, maxBytes-size)
		r.Close()
		if err != nil {
			return nil, err
		}
		size += int64(len(b))
		files[name] = asset{b, f.Mode()&0111 != 0}
	}
	return files, nil
}

func importBundle(source, subdir string, client *http.Client) (bundle, error) {
	var data []byte
	u, err := url.Parse(source)
	if err != nil {
		return bundle{}, err
	}
	if u.Scheme != "" {
		if u.Scheme != "https" || u.Host == "" || u.User != nil {
			return bundle{}, errors.New("use an HTTPS skill URL without embedded credentials")
		}
		download := source
		// GitHub folder links preserve sibling resources; a blob SKILL.md link
		// selects the same folder. Codeload adds one top-level archive directory.
		githubFolder := false
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if strings.EqualFold(u.Host, "github.com") && len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
			if subdir != "" {
				return bundle{}, errors.New("--subdir is redundant with a GitHub folder URL")
			}
			for _, part := range parts {
				if !fs.ValidPath(part) || part == "." {
					return bundle{}, errors.New("invalid GitHub path")
				}
			}
			selection := parts[4:]
			if parts[2] == "blob" {
				if len(selection) == 0 || selection[len(selection)-1] != "SKILL.md" {
					return bundle{}, errors.New("expected a GitHub SKILL.md link")
				}
				selection = selection[:len(selection)-1]
			}
			subdir = path.Join(selection...)
			download = "https://codeload.github.com/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + "/zip/" + url.PathEscape(parts[3])
			githubFolder = true
		}
		resp, err := client.Get(download)
		if err != nil {
			return bundle{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return bundle{}, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
		}
		data, err = readLimited(resp.Body, maxBytes)
		if err != nil {
			return bundle{}, err
		}
		if githubFolder {
			z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if e != nil {
				return bundle{}, e
			}
			if len(z.File) == 0 {
				return bundle{}, errors.New("empty GitHub archive")
			}
			root, _, ok := strings.Cut(z.File[0].Name, "/")
			if !ok || !fs.ValidPath(root) {
				return bundle{}, errors.New("invalid GitHub archive root")
			}
			subdir = path.Join(root, subdir)
		}
		// Do not persist signed URL tokens.
		u.RawQuery = ""
		u.Fragment = ""
		source = u.String()
	} else {
		source, err = filepath.Abs(source)
		if err != nil {
			return bundle{}, err
		}
		info, err := os.Lstat(source)
		if err != nil {
			return bundle{}, err
		}
		if info.IsDir() {
			if subdir != "" {
				return bundle{}, errors.New("--subdir applies to zip archives")
			}
			files, err := readTree(source, false)
			if err != nil {
				return bundle{}, err
			}
			return buildBundle(source, files)
		}
		if !info.Mode().IsRegular() {
			return bundle{}, errors.New("expected a skill directory, SKILL.md or ZIP")
		}
		data, err = readFileLimited(source, maxBytes)
		if err != nil {
			return bundle{}, err
		}
	}
	files := map[string]asset{"SKILL.md": {Data: data}}
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		files, err = archiveFiles(data, subdir)
		if err != nil {
			return bundle{}, err
		}
	} else if subdir != "" {
		return bundle{}, errors.New("--subdir applies to zip archives")
	}
	return buildBundle(source, files)
}

var downloadClient = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil {
		return errors.New("invalid download redirect")
	}
	return nil
}}
