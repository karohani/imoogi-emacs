package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

const projectSkill = "imoogi-project-notes"

var providers = []huh.Option[string]{
	huh.NewOption("Codex", "codex"),
	huh.NewOption("Claude Code", "claude-code"),
	huh.NewOption("Hermes Agent", "hermes"),
	huh.NewOption("Antigravity", "antigravity"),
}

func interactiveMenu() error {
	err := runMenu()
	if errors.Is(err, huh.ErrUserAborted) {
		return nil
	}
	return err
}

func prompt(fields ...huh.Field) error {
	keys := huh.NewDefaultKeyMap()
	keys.Quit.SetKeys("ctrl+c", "esc")
	return huh.NewForm(huh.NewGroup(fields...)).WithKeyMap(keys).WithInput(os.Stdin).WithOutput(os.Stdout).Run()
}

func runMenu() error {
	var action string
	err := prompt(huh.NewSelect[string]().Title("작업 선택").Options(
		huh.NewOption("프로젝트 초기화", "init"),
		huh.NewOption("작업 추가", "add"),
		huh.NewOption("작업 조회", "query"),
		huh.NewOption("스킬 관리", "skill"),
		huh.NewOption("doctor · 데이터 업그레이드", "doctor"),
		huh.NewOption("종료", "exit"),
	).Value(&action))
	if err != nil {
		return err
	}
	switch action {
	case "init":
		choices := append([]huh.Option[string](nil), providers...)
		for i, p := range choices {
			var list strings.Builder
			err := skillmgr.RunTo([]string{"list", projectSkill, "--scope", "global", "--provider", p.Value}, &list)
			if err != nil {
				choices[i].Key += " (설치 상태 확인 필요)"
			} else if list.Len() > 0 {
				choices[i].Key += " (전역 설치됨)"
			}
		}
		var selected []string
		if err := prompt(huh.NewMultiSelect[string]().Title("기본 스킬을 설치할 에이전트").
			Description("선택 없이 진행하면 프로젝트 노트만 연결합니다.").
			Options(choices...).Value(&selected)); err != nil {
			return err
		}
		return initWithSkills(selected, printNotes)
	case "add":
		var title string
		if err := prompt(huh.NewInput().Title("작업 제목").Value(&title).Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("제목을 입력하세요")
			}
			return nil
		})); err != nil {
			return err
		}
		return printNotes("add", "task", title)
	case "query":
		return printNotes("query", "tasks")
	case "skill":
		return skillMenu()
	case "doctor":
		if err := printNotes("doctor", "--dry-run"); err != nil {
			return err
		}
		var apply bool
		if err := prompt(huh.NewConfirm().Title("위 계획을 적용할까요?").Affirmative("적용").Negative("취소").Value(&apply)); err != nil {
			return err
		}
		if apply {
			return printNotes("doctor")
		}
	}
	return nil
}

func printNotes(args ...string) error {
	text, err := notes(args)
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}

func initWithSkills(selected []string, runNotes func(...string) error) error {
	if err := runNotes("project", "init"); err != nil {
		return err
	}
	for _, provider := range selected {
		if err := skillmgr.Run([]string{"install", projectSkill, "--provider", provider, "--scope", "project"}); err != nil {
			return fmt.Errorf("프로젝트 노트를 연결했습니다. %s 스킬 설치 실패: %w", provider, err)
		}
	}
	return nil
}

func skillMenu() error {
	var action, provider, scope, name string
	err := prompt(
		huh.NewSelect[string]().Title("스킬 작업").Options(
			huh.NewOption("설치", "install"), huh.NewOption("상태 확인", "status"), huh.NewOption("삭제", "remove"),
		).Value(&action),
		huh.NewSelect[string]().Title("에이전트").Options(providers...).Value(&provider),
		huh.NewSelect[string]().Title("설치 범위").Options(
			huh.NewOption("프로젝트 공유", "project"), huh.NewOption("프로젝트 개인용", "project-local"), huh.NewOption("전역", "global"),
		).Value(&scope),
	)
	if err != nil {
		return err
	}
	flags := []string{"--provider", provider, "--scope", scope}
	listArgs := []string{"list"}
	if action != "install" {
		listArgs = append(listArgs, flags...)
	}
	var list strings.Builder
	if err := skillmgr.RunTo(listArgs, &list); err != nil {
		return err
	}
	var names []string
	for line := range strings.Lines(list.String()) {
		if n, _, ok := strings.Cut(line, "\t"); ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		fmt.Println("선택한 범위에 설치된 스킬이 없습니다.")
		return nil
	}
	if err := prompt(huh.NewSelect[string]().Title("스킬 선택").Options(huh.NewOptions(names...)...).Value(&name)); err != nil {
		return err
	}
	if action == "remove" {
		var remove bool
		if err := prompt(huh.NewConfirm().Title(name + " 스킬을 삭제할까요?").Affirmative("삭제").Negative("취소").Value(&remove)); err != nil {
			return err
		}
		if !remove {
			return nil
		}
	}
	return skillmgr.Run(append([]string{action, name}, flags...))
}
