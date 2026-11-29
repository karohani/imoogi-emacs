package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

func TestMenuProjectInitReusesGlobalAndAddsSelectedProjectSkills(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Chdir(project)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	if err := skillmgr.Run([]string{"install", "--scope", "global", "--provider", "codex"}); err != nil {
		t.Fatal(err)
	}
	runNotes := func(args ...string) error {
		if !reflect.DeepEqual(args, []string{"project", "init"}) {
			t.Fatalf("unexpected args %v", args)
		}
		return nil
	}
	if err := initWithSkills([]string{"codex", "claude-code"}, runNotes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", projectSkill)); !os.IsNotExist(err) {
		t.Fatalf("unexpected project Codex skill: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".claude", "skills", projectSkill, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".agents", "skills", projectSkill, "SKILL.md")
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initWithSkills([]string{"codex"}, runNotes); err == nil {
		t.Fatal("modified global install silently accepted")
	}
}
