package main

import (
	"strings"
	"testing"
)

func TestNotesCommandValidation(t *testing.T) {
	for _, args := range [][]string{{"migrate", "--typo"}, {"query"}, {"unknown"}} {
		if err := validate(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, args := range [][]string{{"migrate"}, {"migrate", "--apply"}, {"query", "tasks"}, {"project", "init"}, {"add", "task", "한글 메시지"}} {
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
