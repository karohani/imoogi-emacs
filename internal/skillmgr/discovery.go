package skillmgr

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Filtered lists enumerate installations on disk, including skills shared by a
// teammate before this host's catalog existed. Without filters list shows the catalog.
func listInstalled(o options, out io.Writer) error {
	for _, p := range slices.Sorted(maps.Keys(providers)) {
		if o.provider != "" && o.provider != p {
			continue
		}
		for _, location := range []string{"global", "project"} {
			if o.scopeExplicit && (location == "global") != (o.scope == "global") {
				continue
			}
			dir, err := skillPath(p, location, "")
			if errors.Is(err, errNoRepo) && !o.scopeExplicit {
				continue
			}
			if err != nil {
				return err
			}
			entries, err := os.ReadDir(dir)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			for _, e := range entries {
				if !e.IsDir() || !validSkillName(e.Name()) || o.name != "" && o.name != e.Name() {
					continue
				}
				skill := filepath.Join(dir, e.Name())
				r, err := readReceipt(skill)
				scope, owner := location, "unmanaged"
				if err == nil {
					if r.Provider != p || r.Name != e.Name() {
						return fmt.Errorf("invalid install receipt at %s", skill)
					}
					scope, owner = r.Scope, "managed"
				} else if errors.Is(err, errUnmanaged) {
					if _, err := manualEntry(skill, e.Name()); err != nil {
						continue
					}
				} else {
					return err
				}
				if o.scopeExplicit && scope != o.scope {
					continue
				}
				if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", e.Name(), p, scope, owner, skill); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func manualEntry(dir, name string) ([]byte, error) {
	file := filepath.Join(dir, "SKILL.md")
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular %s", file)
	}
	data, err := readFileLimited(file, maxBytes)
	if err != nil {
		return nil, err
	}
	meta, _, err := frontmatter(data)
	if err != nil {
		return nil, err
	}
	if meta["name"] != name {
		return nil, fmt.Errorf("SKILL.md name differs from directory at %s", dir)
	}
	return data, nil
}

// A same-named manual install satisfies the request only when it contains
// the requested bundle or its provider-specific rendering, including resources.
func unmanaged(o options, dir, dest, scope string, out io.Writer) error {
	data, err := manualEntry(dest, o.name)
	if err != nil {
		return fmt.Errorf("invalid unmanaged skill at %s: %w", dest, err)
	}
	useFile := usageFile(dir, dest, fmt.Sprintf("%x", sha256.Sum256(data)))
	switch o.action {
	case "used":
		return writeJSON(useFile, time.Now().UTC())
	case "status":
		result := map[string]any{
			"name": o.name, "provider": o.provider, "path": dest,
			"scope": scope, "requested_scope": o.scope,
			"installed": true, "managed": false, "usage": "unobserved",
			"discovery": "unmanaged skill in provider search path; runtime loading unverified",
		}
		if err = reportedUse(useFile, result); err != nil {
			return err
		}
		if err = addProviderStatus(o.provider, o.name, result); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	case "install":
		b, err := loadBundle(dir, o.name)
		if err != nil {
			return err
		}
		files, err := readTree(dest, false)
		if err != nil {
			return err
		}
		rendered, err := adapt(b, o.provider, o.hooks)
		if err != nil {
			return err
		}
		sum := digest(files)
		if sum != b.SHA256 && sum != digest(rendered) {
			return fmt.Errorf("existing unmanaged skill at %s differs from requested version", dest)
		}
		_, err = fmt.Fprintf(out, "available %s (%s, unmanaged)\n", dest, scope)
		return err
	default:
		return fmt.Errorf("unmanaged skill at %s; %s requires a managed installation", dest, o.action)
	}
}
