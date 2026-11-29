package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/karohani/imoogi-emacs/internal/emacsctl"
)

// Consume the path as an emacsclient argument before loading any Lisp.
// Responses use a private UTF-8 file so Emacs print limits never truncate queries.
const receiver = `(let* ((path (pop server-eval-args-left))
       (req (with-temp-buffer
              (let ((coding-system-for-read 'utf-8)) (insert-file-contents path))
              (json-parse-buffer :object-type 'alist :array-type 'list)))
       (args (alist-get 'args req))
       (root (or (alist-get 'moduleRoot req) (and (boundp 'imoogi-emacs-dir) imoogi-emacs-dir)))
       (imoogi-emacs-dir root)
       (coding-system-for-write 'utf-8-unix))
  (unless root (error "Install the imoogi-emacs configuration first"))
  (unless (equal (bound-and-true-p imoogi-project-notes-cli-version) 1)
    (load (expand-file-name "modules/project/26-project-notes.el" root) nil t))
  (let ((value
         (cond
          ((equal (car args) "doctor")
           (load (expand-file-name "modules/project/lib/project-notes-doctor.el" root) nil t)
           (json-encode (imoogi-project-notes-doctor (member "--dry-run" args))))
          ((equal (car args) "migrate")
           (json-encode (vconcat (imoogi-project-notes-migrate (member "--apply" args)))))
          (t
           (unless (featurep 'imoogi-cli-subtasks)
             (unless (featurep 'imoogi-emacsctl)
               (load (expand-file-name "modules/development/30-emacsctl.el" root) nil t))
             (load (expand-file-name "modules/project/imoogi-cli-notes.el" root) nil t))
           (imoogi-cli-dispatch (alist-get 'cwd req) args)))))
    (write-region value nil (concat path ".response") nil 'silent))
  t)`

func validate(args []string) error {
	if len(args) == 1 && (args[0] == "migrate" || args[0] == "doctor") {
		return nil
	}
	if len(args) >= 2 {
		switch args[0] {
		case "doctor":
			if len(args) == 2 && args[1] == "--dry-run" {
				return nil
			}
		case "migrate":
			if len(args) == 2 && args[1] == "--apply" {
				return nil
			}
		case "add":
			if len(args) >= 4 && args[1] == "subtask" {
				return nil
			}
			if len(args) >= 3 && (args[1] == "task" || args[1] == "task-id") {
				return nil
			}
		case "project":
			if args[1] == "init" {
				return nil
			}
		case "query":
			if args[1] == "tasks" {
				return nil
			}
		}
	}
	return errors.New("unknown command or missing arguments (see --help)")
}

func notes(args []string) (string, error) {
	if err := validate(args); err != nil {
		return "", err
	}
	client, err := emacsctl.FindEmacsclient()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "imoogi-request-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	req := struct {
		Cwd        string   `json:"cwd"`
		Args       []string `json:"args"`
		ModuleRoot string   `json:"moduleRoot,omitempty"`
	}{Cwd: cwd, Args: args}
	// A checkout build can serve its own modules before the editor is restarted.
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil {
			root := filepath.Dir(filepath.Dir(exe))
			if _, err := os.Stat(filepath.Join(root, "modules/project/imoogi-cli-notes.el")); err == nil {
				req.ModuleRoot = root
			}
		}
	}
	data, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "request.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", err
	}
	cmd := exec.Command(client, "--alternate-editor=", "--eval", receiver, path)
	// On macOS the app bundle carries Emacs one directory above bin/emacsclient.
	bundle := filepath.Dir(filepath.Dir(client))
	if filepath.Base(bundle) == "MacOS" {
		cmd.Env = append(os.Environ(), "PATH="+bundle+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("emacsclient: %w: %s", err, strings.TrimSpace(string(out)))
	}
	result, err := os.ReadFile(path + ".response")
	if err != nil {
		return "", fmt.Errorf("Emacs did not confirm completion: %w", err)
	}
	return string(result), nil
}
