package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/charmbracelet/x/term"
	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

const usage = `Usage: %s [COMMAND]

명령 없이 터미널에서 실행하면 대화형 메뉴가 열립니다.

  project init [--number N] [--provider PROVIDER ...]
  add task TITLE [--agent PROVIDER]
  add subtask PARENT_ID TITLE [--agent PROVIDER]
  add task-id ID acceptance-test [--title TITLE] [--scenario TEXT] [--agent PROVIDER]
  query tasks [--state STATE] [--id ID] [--agent PROVIDER] [--json]
  doctor [--dry-run]    데이터 버전을 한 단계씩 갱신
  migrate [--apply]     이전 절차 보기: migrate --help
  skill list [NAME] [--provider PROVIDER] [--scope SCOPE]
  skill import SOURCE [--subdir PATH]
  skill install [NAME] --provider PROVIDER [--scope SCOPE] [--allow-hooks]
  skill status|used [NAME] --provider PROVIDER [--scope SCOPE]
  skill remove NAME --provider PROVIDER [--scope SCOPE]

Note commands use the calling workspace and start Emacs if needed.
Migration previews changes unless --apply is given.
Providers: codex, claude-code, hermes, antigravity.
Repeat --provider for project init and skill install, status, or remove.
Scopes: project (default), project-local, global.
`

const doctorHelp = `이 PC의 데이터를 설치한 CLI가 지원하는 버전까지 한 단계씩 갱신합니다.

  %[1]s doctor --dry-run   적용할 단계와 현재 상태를 확인합니다.
  %[1]s doctor             각 단계를 실행하고 검증에 성공할 때마다 버전을 기록합니다.

첫 단계는 기존 프로젝트·학습 노트를 satelite로 이전합니다.
중단되면 doctor를 다시 실행하세요. 이미 최신이면 적용할 단계가 없습니다.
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
	if len(args) == 2 {
		command := ""
		switch {
		case args[0] == "help":
			command = args[1]
		case args[1] == "--help" || args[1] == "-h":
			command = args[0]
		}
		switch command {
		case "doctor":
			fmt.Printf(doctorHelp, name)
			return
		case "migrate":
			fmt.Printf(migrationHelp, name)
			return
		case "skill":
			_ = skillmgr.Run([]string{"help"})
			return
		}
	}
	if len(args) == 0 {
		if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
			if err := interactiveMenu(); err != nil {
				fmt.Fprintln(os.Stderr, name+":", err)
				os.Exit(1)
			}
		} else {
			fmt.Printf(usage, name)
		}
		return
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Printf(usage, name)
		return
	}
	if err := dispatch(args); err != nil {
		fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
}

// dispatch also serves scripts that select the same providers as the menu.
func dispatch(args []string) error {
	if len(args) >= 2 && (args[0] == "project" && args[1] == "init" ||
		args[0] == "skill" && slices.Contains([]string{"install", "remove", "status"}, args[1])) {
		command, selected, err := splitProviders(args)
		if err != nil {
			return err
		}
		if args[0] == "project" && len(selected) > 0 {
			return initWithSkills(command, selected, printNotes)
		}
		if len(selected) > 0 {
			return runProviders(selected, func(provider string) error {
				return skillmgr.Run(slices.Concat(command[1:], []string{"--provider", provider}))
			})
		}
	}
	if args[0] == "skill" {
		return skillmgr.Run(args[1:])
	}
	return printNotes(args...)
}

// Validate the entire selection before initializing notes or installing any skill.
func splitProviders(args []string) (command, selected []string, err error) {
	for i := 0; i < len(args); i++ {
		if args[i] != "--provider" {
			command = append(command, args[i])
			continue
		}
		i++
		if i == len(args) {
			return nil, nil, fmt.Errorf("--provider 뒤에 에이전트 이름을 입력하세요")
		}
		name := args[i]
		if !skillmgr.ValidProvider(name) {
			return nil, nil, fmt.Errorf("지원하지 않는 에이전트: %s", name)
		}
		if !slices.Contains(selected, name) {
			selected = append(selected, name)
		}
	}
	return command, selected, nil
}
