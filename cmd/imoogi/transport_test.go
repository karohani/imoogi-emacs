package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/karohani/imoogi-emacs/internal/emacsctl"
)

// Exercise the real emacsclient protocol against a private, auto-started server.
// Opt in because a GUI-capable Emacs installation may require OS permissions.
func TestAutoStartAndRoundTrip(t *testing.T) {
	if os.Getenv("IMOOGI_EMACS_INTEGRATION") != "1" {
		t.Skip("set IMOOGI_EMACS_INTEGRATION=1 to launch a private Emacs server")
	}
	client, err := emacsctl.FindEmacsclient()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	server := fmt.Sprintf("imoogi-test-%d", os.Getpid())
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("PATH", filepath.Dir(filepath.Dir(client))+string(os.PathListSeparator)+os.Getenv("PATH"))
	initDir := filepath.Join(home, ".emacs.d")
	if err := os.Mkdir(initDir, 0700); err != nil {
		t.Fatal(err)
	}
	init := `(setq imoogi-emacs-dir user-emacs-directory imoogi-project-notes-cli-version 1)
(defun imoogi-project-notes-root () user-emacs-directory)
(provide 'imoogi-cli-subtasks)
(defun imoogi-cli-dispatch (cwd args) (concat cwd "\n" (nth 2 args)))`
	if err := os.WriteFile(filepath.Join(initDir, "init.el"), []byte(init), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IMOOGI_TEST_CLIENT", client)
	t.Setenv("IMOOGI_TEST_SOCKET", server)
	wrapper := filepath.Join(home, "client")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec \"$IMOOGI_TEST_CLIENT\" -s \"$IMOOGI_TEST_SOCKET\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EMACSCLIENT", wrapper)
	t.Cleanup(func() { _ = exec.Command(client, "-s", server, "--eval", "(kill-emacs)").Run() })
	title := "한글 \"quote\" $(touch ignored)\n" + strings.Repeat("글", 8192)
	got, err := notes([]string{"add", "task", title})
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got != cwd+"\n"+title {
		t.Fatal("emacsclient response changed caller directory or text")
	}
}
