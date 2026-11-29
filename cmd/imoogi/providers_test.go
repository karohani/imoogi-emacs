package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

func TestDirectMultiProviderInstall(t *testing.T) {
	_, project := isolateProject(t)

	prefix := []string{"skill", "install", skillmgr.DefaultSkill, "--provider", "codex", "--provider"}
	if err := dispatch(append(prefix, "unknown")); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if _, err := os.Stat(filepath.Join(project, ".agents")); !os.IsNotExist(err) {
		t.Fatal("wrote before validating all providers")
	}
	if err := dispatch(append(prefix, "claude-code")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".agents", ".claude"} {
		if _, err := os.Stat(filepath.Join(project, dir, "skills", skillmgr.DefaultSkill, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSplitProvidersPreservesProjectInitFlags(t *testing.T) {
	command, selected, err := splitProviders([]string{"project", "init", "--number", "2611.01", "--provider", "codex", "--provider", "claude-code", "--provider", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(command, []string{"project", "init", "--number", "2611.01"}) {
		t.Fatalf("unexpected command: %v", command)
	}
	if !slices.Equal(selected, []string{"codex", "claude-code"}) {
		t.Fatalf("unexpected selected: %v", selected)
	}
}
