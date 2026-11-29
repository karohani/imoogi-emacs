package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirectMultiProviderInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	project := t.TempDir()
	t.Chdir(project)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}

	prefix := []string{"skill", "install", projectSkill, "--provider", "codex", "--provider"}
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
		if _, err := os.Stat(filepath.Join(project, dir, "skills", projectSkill, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
}
