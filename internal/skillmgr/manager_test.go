package skillmgr

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("HERMES_HOME", "")
	project := filepath.Join(home, "workspace", "test")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	return project
}

func writeManualSkill(t *testing.T, provider, scope, name string, content []byte) string {
	t.Helper()
	dest, err := skillPath(provider, scope, name)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dest, "SKILL.md")
	if err = os.WriteFile(file, content, 0644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestManagedScopes(t *testing.T) {
	project := isolate(t)
	for _, p := range slices.Sorted(maps.Keys(providers)) {
		for _, s := range []string{"global", "project", "project-local"} {
			t.Run(p+"/"+s, func(t *testing.T) {
				args := []string{DefaultSkill, "--provider", p, "--scope", s}
				for _, action := range []string{"install", "install", "status", "used", "remove"} {
					if err := Run(append([]string{action}, args...)); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
	args := []string{DefaultSkill, "--provider", "codex"}
	if err := Run(append([]string{"install", "--scope", "global"}, args...)); err != nil {
		t.Fatal(err)
	}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", DefaultSkill)); !os.IsNotExist(err) {
		t.Fatal("duplicated global skill")
	}
}

func TestKeepEditedInstall(t *testing.T) {
	project := isolate(t)
	args := []string{"--provider", "codex"}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, ".agents", "skills", DefaultSkill, "custom.txt")
	if err := os.WriteFile(file, []byte("mine"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Run(append([]string{"remove", DefaultSkill}, args...)); err == nil {
		t.Fatal("removed edited install")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestListFilters(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{{"install", "--provider", "codex", "--scope", "project-local"}, {"install", "--provider", "hermes", "--scope", "global"}} {
		if err := Run(args); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args        []string
		want, avoid string
	}{
		{[]string{"list", DefaultSkill, "--scope", "global"}, "hermes", "codex"},
		{[]string{"list", "--provider", "codex", "--scope", "project-local"}, "project-local", "hermes"},
		{[]string{"list", "--provider", "codex", "--scope", "global"}, "", DefaultSkill},
		{[]string{"list", DefaultSkill}, "builtin", "hermes"},
	} {
		var b bytes.Buffer
		if err := run(tc.args, &b); err != nil || !strings.Contains(b.String(), tc.want) || strings.Contains(b.String(), tc.avoid) {
			t.Fatalf("%v → %q, %v", tc.args, b.String(), err)
		}
	}
}

func TestGlobalUsageOutsideGit(t *testing.T) {
	isolate(t)
	t.Chdir(t.TempDir())
	if err := Run([]string{"install", "--provider", "codex", "--scope", "global"}); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"used", "--provider", "codex"}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := run([]string{"status", "--provider", "codex"}, &b); err != nil || !strings.Contains(b.String(), "last_reported_use") {
		t.Fatal(b.String(), err)
	}
}

func TestManualGlobalInstall(t *testing.T) {
	project := isolate(t)
	file := writeManualSkill(t, "codex", "global", DefaultSkill, builtin)
	if err := Run([]string{"install", DefaultSkill, "--provider", "codex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", DefaultSkill)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected project copy")
	}
	var b bytes.Buffer
	if err := Run([]string{"used", "--provider", "codex"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"status", "--provider", "codex"}, &b); err != nil || !strings.Contains(b.String(), `"managed":false`) || !strings.Contains(b.String(), "last_reported_use") {
		t.Fatal(b.String(), err)
	}
	if err := Run([]string{"remove", DefaultSkill, "--provider", "codex", "--scope", "global"}); err == nil {
		t.Fatal("removed unmanaged installation")
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, builtin) {
		t.Fatal("changed user's original", err)
	}
	if err = os.WriteFile(file, append(append([]byte(nil), builtin...), []byte("custom")...), 0644); err != nil {
		t.Fatal(err)
	}
	if err = Run([]string{"install", DefaultSkill, "--provider", "codex"}); err == nil {
		t.Fatal("treated different unmanaged version as identical")
	}
}

func TestUnmanagedStatusIncludesProviderMetadataAndLengthBound(t *testing.T) {
	isolate(t)
	writeManualSkill(t, "claude-code", "global", DefaultSkill, builtin)
	overlong := strings.Repeat("a", 65)
	writeManualSkill(t, "claude-code", "global", overlong, []byte("---\nname: "+overlong+"\ndescription: long\n---\nbody\n"))
	var out bytes.Buffer
	if err := run([]string{"status", DefaultSkill, "--provider", "claude-code"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"requested_scope":"project"`) || !strings.Contains(out.String(), `"/skill-doctor"`) {
		t.Fatalf("missing provider status fields: %s", out.String())
	}
	out.Reset()
	if err := run([]string{"list", "--provider", "claude-code", "--scope", "global"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), overlong) {
		t.Fatalf("overlong skill name was listed: %s", out.String())
	}
}
