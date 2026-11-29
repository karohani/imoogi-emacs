package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

func isolateHome(t *testing.T) (home, data string) {
	t.Helper()
	home = t.TempDir()
	data = filepath.Join(home, "data")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("HERMES_HOME", filepath.Join(home, ".hermes"))
	return home, data
}

func isolateProject(t *testing.T) (home, project string) {
	t.Helper()
	home, _ = isolateHome(t)
	project = t.TempDir()
	t.Chdir(project)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	return home, project
}

func TestMenuProjectInitReusesGlobalAndAddsSelectedProjectSkills(t *testing.T) {
	home, project := isolateProject(t)
	if err := skillmgr.Run([]string{"install", "--scope", "global", "--provider", "codex"}); err != nil {
		t.Fatal(err)
	}
	runNotes := func(args ...string) error {
		if !reflect.DeepEqual(args, []string{"project", "init"}) {
			t.Fatalf("unexpected args %v", args)
		}
		return nil
	}
	if err := initWithSkills([]string{"project", "init"}, []string{"codex", "claude-code"}, runNotes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", skillmgr.DefaultSkill)); !os.IsNotExist(err) {
		t.Fatalf("unexpected project Codex skill: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".claude", "skills", skillmgr.DefaultSkill, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".agents", "skills", skillmgr.DefaultSkill, "SKILL.md")
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initWithSkills([]string{"project", "init"}, []string{"codex"}, runNotes); err == nil {
		t.Fatal("modified global install silently accepted")
	}
}

func TestMenuPartialFailureAndScopedRemoval(t *testing.T) {
	home, project := isolateProject(t)
	if err := skillmgr.Run([]string{"install", skillmgr.DefaultSkill, "--provider", "codex", "--scope", "global"}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".agents", "skills", skillmgr.DefaultSkill, "SKILL.md")
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	selected := []string{"codex", "claude-code"}
	err := initWithSkills([]string{"project", "init"}, selected, func(...string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("expected Codex error, got %v", err)
	}
	inventory, err := installedSkills(selected, "project")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(inventory[skillmgr.DefaultSkill], []string{"claude-code"}) {
		t.Fatalf("wrong project owners: %v", inventory)
	}
	var output strings.Builder
	if err := applySkills("remove", skillmgr.DefaultSkill, "project", selected, inventory[skillmgr.DefaultSkill], &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "codex") || !strings.Contains(output.String(), "claude-code") {
		t.Fatal(output.String())
	}
	if _, err := os.Stat(filepath.Join(project, ".claude", "skills", skillmgr.DefaultSkill)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "edited" {
		t.Fatal("global skill changed", err)
	}
}

func TestMenuReadOnlyProviderInventory(t *testing.T) {
	_, data := isolateHome(t)
	if _, err := installedSkills([]string{"codex", "claude-code", "hermes", "antigravity"}, "global"); err != nil {
		t.Fatal(err)
	}
	names, err := skillNames([]string{"list"})
	if err != nil || !reflect.DeepEqual(names, []string{skillmgr.DefaultSkill}) {
		t.Fatalf("catalog=%v error=%v", names, err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatalf("a read created state: %v", err)
	}
}
