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
  migrate [--apply]     이전 절차 보기: migrate --help
  skill list [NAME] [--provider PROVIDER] [--scope SCOPE]
  skill import SOURCE [--subdir PATH]
  skill install|remove|status|used NAME --provider PROVIDER --scope SCOPE

Note commands use the calling workspace and start Emacs if needed.
Migration previews changes unless --apply is given.
Providers: claude-code, codex, hermes, antigravity.
Scopes: global, project, project-local.
`

const migrationHelp = `이 PC의 기존 프로젝트·학습 노트를 이전합니다.

  %[1]s migrate           원본, 목적지, 폴더별 상태를 JSON으로 확인합니다.
  %[1]s migrate --apply   파일을 복사·검증하고 워크스페이스 연결을 갱신한 뒤 원본을 정리합니다.

기본 이전 경로는 ~/project-notes/ → ~/satelite/010. projects/ 입니다.
이 PC의 폴더를 찾아 처리하므로 프로젝트 수나 이름을 지정할 필요가 없습니다.
저장하지 않은 노트는 먼저 저장하세요. conflict가 표시되면 해당 목적지를 확인하세요.
중단된 경우 같은 --apply 명령으로 재개합니다. 다시 migrate를 실행해 done 상태를 확인하세요.
`

func main() {
	name := filepath.Base(os.Args[0])
	args := os.Args[1:]
	if len(args) == 2 && ((args[0] == "migrate" && (args[1] == "--help" || args[1] == "-h")) ||
		(args[0] == "help" && args[1] == "migrate")) {
		fmt.Printf(migrationHelp, name)
		return
	}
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
