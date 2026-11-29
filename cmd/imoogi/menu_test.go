package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func TestMenuPartialFailureAndScopedRemoval(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Chdir(project)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	if err := skillmgr.Run([]string{"install", projectSkill, "--provider", "codex", "--scope", "global"}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".agents", "skills", projectSkill, "SKILL.md")
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	selected := []string{"codex", "claude-code"}
	err := initWithSkills(selected, func(...string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("expected Codex error, got %v", err)
	}
	inventory, err := installedSkills(selected, "project")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(inventory[projectSkill], []string{"claude-code"}) {
		t.Fatalf("wrong project owners: %v", inventory)
	}
	var output strings.Builder
	if err := applySkills("remove", projectSkill, "project", selected, inventory[projectSkill], &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "codex") || !strings.Contains(output.String(), "claude-code") {
		t.Fatal(output.String())
	}
	if _, err := os.Stat(filepath.Join(project, ".claude", "skills", projectSkill)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "edited" {
		t.Fatal("global skill changed", err)
	}
}

func TestMenuReadOnlyProviderInventory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	data := filepath.Join(home, "data")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("HERMES_HOME", filepath.Join(home, ".hermes"))
	if _, err := installedSkills([]string{"codex", "claude-code", "hermes", "antigravity"}, "global"); err != nil {
		t.Fatal(err)
	}
	names, err := skillNames([]string{"list"})
	if err != nil || !reflect.DeepEqual(names, []string{projectSkill}) {
		t.Fatalf("catalog=%v error=%v", names, err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatalf("a read created state: %v", err)
	}
}
