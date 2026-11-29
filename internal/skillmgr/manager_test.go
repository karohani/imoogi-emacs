package skillmgr

import (
	"os"
	"path/filepath"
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

func TestManagedScopes(t *testing.T) {
	project := isolate(t)
	for _, p := range []string{"codex", "claude-code", "antigravity", "hermes"} {
		for _, s := range []string{"global", "project", "project-local"} {
			t.Run(p+"/"+s, func(t *testing.T) {
				args := []string{"imoogi-project-notes", "--provider", p, "--scope", s}
				for _, action := range []string{"install", "install", "status", "used", "remove"} {
					if err := Run(append([]string{action}, args...)); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
	args := []string{"imoogi-project-notes", "--provider", "codex"}
	if err := Run(append([]string{"install", "--scope", "global"}, args...)); err != nil {
		t.Fatal(err)
	}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", "imoogi-project-notes")); !os.IsNotExist(err) {
		t.Fatal("duplicated global skill")
	}
}

func TestKeepEditedInstall(t *testing.T) {
	project := isolate(t)
	args := []string{"--provider", "codex"}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, ".agents/skills/imoogi-project-notes/custom.txt")
	if err := os.WriteFile(file, []byte("mine"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Run(append([]string{"remove", "imoogi-project-notes"}, args...)); err == nil {
		t.Fatal("removed edited install")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}
