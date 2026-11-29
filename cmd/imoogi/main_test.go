package main

import (
	"strings"
	"testing"
)

func TestNotesCommandValidation(t *testing.T) {
	for _, args := range [][]string{{"add", "subtask", "only-parent"}, {"doctor", "--apply"}, {"doctor", "--dry-run", "extra"}, {"migrate", "--typo"}, {"query"}, {"unknown"}} {
		if err := validate(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, args := range [][]string{{"add", "subtask", "parent-id", "하위 작업"}, {"doctor"}, {"doctor", "--dry-run"}, {"migrate"}, {"migrate", "--apply"}, {"query", "tasks"}, {"project", "init"}, {"add", "task", "한글 메시지"}} {
		if err := validate(args); err != nil {
			t.Fatal(err)
		}
	}
}
func TestStaticReceiver(t *testing.T) {
	if !strings.Contains(receiver, "server-eval-args-left") {
		t.Fatal("receiver must read arguments as data")
	}
}
