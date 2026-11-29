package skillmgr

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makeZIP(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestImportOfflineAndObserve(t *testing.T) {
	project := isolate(t)
	data := makeZIP(t, map[string]string{
		"archive/guide/SKILL.md":             "---\nname: guide\ndescription: |\n  절차 안내\nversion: 1.2.0\n---\nbody",
		"archive/guide/references/setup.txt": "hello", "archive/guide/agents/openai.yaml": "interface:\n  display_name: Guide\n",
		"archive/another/SKILL.md": "unused",
	})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer server.Close()
	orig := downloadClient
	downloadClient = server.Client()
	t.Cleanup(func() { downloadClient = orig })
	if err := Run([]string{"import", server.URL + "/guide.zip?token=secret", "--subdir", "archive/guide"}); err != nil {
		t.Fatal(err)
	}
	server.Close()
	var out bytes.Buffer
	if err := run([]string{"list"}, &out); err != nil || strings.Contains(out.String(), "secret") || !strings.Contains(out.String(), "guide\t1.2.0") {
		t.Fatalf("list %s, %v", out.String(), err)
	}
	args := []string{"guide", "--provider", "claude-code", "--scope", "project-local"}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(project, ".claude", "skills", "guide")
	if _, err := os.Stat(filepath.Join(root, "agents/openai.yaml")); !os.IsNotExist(err) {
		t.Fatal("copied Codex-only metadata")
	}
	if b, err := os.ReadFile(filepath.Join(root, "references/setup.txt")); err != nil || string(b) != "hello" {
		t.Fatal(err)
	}
	if msg, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %s %v", msg, err)
	}
	if msg, err := exec.Command("git", "check-ignore", "--", ".claude/skills/guide/SKILL.md", ".claude/skills/guide/.gitignore").CombinedOutput(); err != nil || strings.Count(string(msg), "\n") != 2 {
		t.Fatalf("local visibility: %s %v", msg, err)
	}
	if err := Run([]string{"used", "guide", "--provider", "claude-code"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(append([]string{"status"}, args...), &out); err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	if err := json.Unmarshal(out.Bytes(), &status); err != nil || status["last_reported_use"] == nil || status["modified"] != false {
		t.Fatal(out.String())
	}
}
func TestRejectUnsafeSources(t *testing.T) {
	for _, name := range []string{"../outside", ".git/config", ".IMOOGI-INSTALL.JSON"} {
		data := makeZIP(t, map[string]string{"SKILL.md": "body", name: "v"})
		if _, err := archiveFiles(data, "."); err == nil {
			t.Fatal(name)
		}
	}
}
func TestHookPolicy(t *testing.T) {
	b, err := buildBundle("file", map[string]asset{"SKILL.md": {Data: []byte("---\nname: h\ndescription: hooks\nhooks:\n  Stop: []\n---\nHello\n")}})
	if err != nil {
		t.Fatal(err)
	}
	for name := range providers {
		for _, allow := range []bool{false, true} {
			files, err := adapt(b, name, allow)
			if (err == nil) != (name == "claude-code" && allow) {
				t.Fatal(name, allow, err)
			}
			if err == nil && !strings.Contains(string(files["SKILL.md"].Data), "hooks:") {
				t.Fatal("lost hooks")
			}
		}
	}
}
func TestSymlinkDestination(t *testing.T) {
	project := isolate(t)
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(project, ".agents")); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"install", "--provider", "codex"}); err == nil {
		t.Fatal("installed through project symlink")
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Fatal(fmt.Sprint(entries, err))
	}
}

func TestHermesUsage(t *testing.T) {
	isolate(t)
	args := []string{"--provider", "hermes", "--scope", "global"}
	if err := Run(append([]string{"install"}, args...)); err != nil {
		t.Fatal(err)
	}
	path, err := skillPath("hermes", "global", ".usage.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(`{"imoogi-project-notes":{"use_count":3,"last_used_at":"2026-11-26T04:05:00Z"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(append([]string{"status"}, args...), &out); err != nil || !strings.Contains(out.String(), "2026-11-26T04:05:00Z") {
		t.Fatal(err, out.String())
	}
}
