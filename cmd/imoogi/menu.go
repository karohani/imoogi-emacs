package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/karohani/imoogi-emacs/internal/skillmgr"
)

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
		huh.NewOption("하위 작업 추가", "subtask"),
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
			err := skillmgr.RunTo([]string{"list", skillmgr.DefaultSkill, "--scope", "global", "--provider", p.Value}, &list)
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
		return initWithSkills([]string{"project", "init"}, selected, printNotes)
	case "add", "subtask":
		command := []string{"add", "task"}
		label := "작업 제목"
		if action == "subtask" {
			parent, err := chooseParent()
			if err != nil {
				return err
			}
			command = []string{"add", "subtask", parent}
			label = "하위 작업 제목"
		}
		var title string
		if err := prompt(huh.NewInput().Title(label).Value(&title).Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("제목을 입력하세요")
			}
			return nil
		})); err != nil {
			return err
		}
		return printNotes(append(command, title)...)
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

func chooseParent() (string, error) {
	raw, err := notes([]string{"query", "tasks", "--json", "--parent-options"})
	if err != nil {
		return "", err
	}
	var tasks []struct {
		Selector string `json:"selector"`
		Title    string `json:"title"`
		State    string `json:"state"`
		Level    int    `json:"level"`
	}
	if err := json.Unmarshal([]byte(raw), &tasks); err != nil {
		return "", err
	}
	if len(tasks) == 0 {
		return "", errors.New("부모로 선택할 작업이 없습니다. 먼저 ‘작업 추가’로 등록하세요")
	}
	options := make([]huh.Option[string], 0, len(tasks))
	for _, task := range tasks {
		if task.Selector == "" {
			return "", errors.New("부모 작업을 식별할 수 없습니다")
		}
		indent := strings.Repeat("  ", min(max(task.Level-1, 0), 8))
		options = append(options, huh.NewOption(indent+task.State+" "+task.Title, task.Selector))
	}
	var parent string
	err = prompt(huh.NewSelect[string]().Title("부모 작업 선택").Options(options...).Value(&parent))
	return parent, err
}

func printNotes(args ...string) error {
	text, err := notes(args)
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}

func initWithSkills(initArgs, selected []string, runNotes func(...string) error) error {
	if err := runNotes(initArgs...); err != nil {
		return err
	}
	if err := applySkills("install", skillmgr.DefaultSkill, "project", selected, nil, os.Stdout); err != nil {
		return fmt.Errorf("프로젝트 노트를 연결했습니다. 스킬 설치 실패: %w", err)
	}
	return nil
}

// A failed provider must not prevent other independent selections from running.
func runProviders(selected []string, run func(provider string) error) error {
	var failures []error
	for _, provider := range selected {
		if err := run(provider); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", provider, err))
		}
	}
	return errors.Join(failures...)
}

func applySkills(action, name, scope string, selected, installed []string, out io.Writer) error {
	return runProviders(selected, func(provider string) error {
		if action != "install" && !slices.Contains(installed, provider) {
			_, err := fmt.Fprintf(out, "[%s] 선택한 범위의 작업 대상에 없어 건너뜁니다.\n", provider)
			return err
		}
		var result strings.Builder
		if err := skillmgr.RunTo([]string{action, name, "--provider", provider, "--scope", scope}, &result); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "[%s] %s", provider, result.String())
		return err
	})
}

func skillNames(args []string) ([]string, error) {
	var list strings.Builder
	if err := skillmgr.RunTo(args, &list); err != nil {
		return nil, err
	}
	var names []string
	for line := range strings.Lines(list.String()) {
		if name, _, ok := strings.Cut(line, "\t"); ok {
			names = append(names, name)
		}
	}
	return names, nil
}

func installedSkills(selected []string, scope string) (map[string][]string, error) {
	owners := make(map[string][]string)
	err := runProviders(selected, func(provider string) error {
		names, err := skillNames([]string{"list", "--provider", provider, "--scope", scope})
		if err != nil {
			return err
		}
		for _, name := range names {
			owners[name] = append(owners[name], provider)
		}
		return nil
	})
	return owners, err
}

func skillMenu() error {
	var action, scope, name string
	var selected []string
	err := prompt(
		huh.NewSelect[string]().Title("스킬 작업").Options(
			huh.NewOption("설치", "install"), huh.NewOption("상태 확인", "status"), huh.NewOption("삭제", "remove"),
		).Value(&action),
		huh.NewMultiSelect[string]().Title("에이전트").Options(providers...).Value(&selected).Validate(func(providers []string) error {
			if len(providers) == 0 {
				return errors.New("에이전트를 하나 이상 고르세요")
			}
			return nil
		}),
		huh.NewSelect[string]().Title("설치 범위").Options(
			huh.NewOption("프로젝트 공유", "project"), huh.NewOption("프로젝트 개인용", "project-local"), huh.NewOption("전역", "global"),
		).Value(&scope),
	)
	if err != nil {
		return err
	}
	var choices []huh.Option[string]
	var owners map[string][]string
	var listErr error
	if action == "install" {
		names, err := skillNames([]string{"list"})
		if err != nil {
			return err
		}
		choices = huh.NewOptions(names...)
	} else {
		owners, listErr = installedSkills(selected, scope)
		for _, name := range slices.Sorted(maps.Keys(owners)) {
			choices = append(choices, huh.NewOption(name+" · "+strings.Join(owners[name], ", "), name))
		}
	}
	if len(choices) == 0 {
		if listErr == nil {
			fmt.Println("선택한 범위에 설치된 스킬이 없습니다.")
		}
		return listErr
	}
	if err := prompt(huh.NewSelect[string]().Title("스킬 선택").Options(choices...).Value(&name)); err != nil {
		return err
	}
	if action == "remove" {
		var remove bool
		title := fmt.Sprintf("%s에서 %s 스킬을 삭제할까요?", strings.Join(owners[name], ", "), name)
		if err := prompt(huh.NewConfirm().Title(title).Affirmative("삭제").Negative("취소").Value(&remove)); err != nil {
			return err
		}
		if !remove {
			return listErr
		}
	}
	return errors.Join(listErr, applySkills(action, name, scope, selected, owners[name], os.Stdout))
}
