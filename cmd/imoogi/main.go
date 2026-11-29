package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

const usage = `Usage: %s COMMAND

  project init [--number N]
  add task TITLE [--agent PROVIDER]
  add task-id ID acceptance-test [--title TITLE] [--scenario TEXT] [--agent PROVIDER]
  query tasks [--state STATE] [--id ID] [--agent PROVIDER] [--json]
  migrate [--apply]
  skill list [NAME] [--provider PROVIDER] [--scope SCOPE]
  skill import SOURCE [--subdir PATH]
  skill install|remove|status|used NAME --provider PROVIDER --scope SCOPE

Note commands use the calling workspace and start Emacs if needed.
Migration previews changes unless --apply is given.
Providers: claude-code, codex, hermes, antigravity.
Scopes: global, project, project-local.
`

func main() {
	name := filepath.Base(os.Args[0])
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Printf(usage, name)
		return
	}
	var err error
	if args[0] == "skill" {
		err = skillmgr.Run(args[1:])
	} else {
		var result string
		result, err = notes(args)
		if err == nil {
			fmt.Println(result)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
}
