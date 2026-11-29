package skillmgr

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type provider struct {
	global, project string
	fields          []string
}

var providers = map[string]provider{
	"codex":       {".agents/skills", ".agents/skills", nil},
	"claude-code": {".claude/skills", ".claude/skills", []string{"allowed-tools", "argument-hint", "arguments", "context", "agent", "model", "effort", "user-invocable", "disable-model-invocation", "paths", "shell", "hooks"}},
	"hermes":      {".hermes/skills", ".hermes/skills", []string{"version", "author", "platforms", "required_environment_variables", "metadata"}},
	// The documented compatibility directory avoids colliding with Codex-owned files.
	"antigravity": {".gemini/config/skills", ".agent/skills", nil},
}

// ValidProvider reports whether name is a supported skill provider identifier.
func ValidProvider(name string) bool {
	_, ok := providers[name]
	return ok
}

func adapt(b bundle, p string, allowHooks bool) (map[string]asset, error) {
	meta, body, err := frontmatter(b.Files["SKILL.md"].Data)
	if err != nil {
		return nil, err
	}
	if _, found := meta["hooks"]; found {
		if p != "claude-code" {
			return nil, fmt.Errorf("skill has Claude frontmatter hooks that %s cannot install", p)
		}
		if !allowHooks {
			return nil, errors.New("this skill declares hooks; review them, then install with --allow-hooks")
		}
	}
	portable := []string{"name", "description", "license", "compatibility", "metadata"}
	for k := range meta {
		if !slices.Contains(portable, k) && !slices.Contains(providers[p].fields, k) {
			delete(meta, k)
		}
	}
	header, err := yaml.Marshal(meta)
	if err != nil {
		return nil, err
	}
	files := map[string]asset{}
	for path, a := range b.Files {
		if p != "codex" && path == "agents/openai.yaml" {
			continue
		}
		files[path] = a
	}
	files["SKILL.md"] = asset{Data: bytes.Join([][]byte{[]byte("---\n"), header, []byte("---\n"), body}, nil)}
	return files, nil
}

var errNoRepo = errors.New("project scope requires a Git workspace")

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errNoRepo
		}
		dir = up
	}
}

func skillPath(p, scope, name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	spec := providers[p]
	base, rel := home, spec.global
	if scope != "global" {
		base, err = repoRoot()
		if err != nil {
			return "", err
		}
		rel = spec.project
	} else {
		var override string
		switch p {
		case "claude-code":
			override = os.Getenv("CLAUDE_CONFIG_DIR")
		case "hermes":
			override = os.Getenv("HERMES_HOME")
		}
		if override != "" {
			if !filepath.IsAbs(override) {
				return "", errors.New("provider profile path must be absolute")
			}
			base, rel = override, "skills"
		}
	}
	// A checkout may contain symlinks pointing outside it. Never install through one.
	dir := base
	for _, part := range strings.Split(rel, "/") {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err == nil && !info.IsDir() {
			return "", fmt.Errorf("expected a real skills directory at %s", dir)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return filepath.Join(dir, name), nil
}
