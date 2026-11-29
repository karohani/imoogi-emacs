---
name: imoogi-project-notes
description: 개발 폴더에 연결된 satelite 프로젝트 노트를 만들고, 할 일과 인수 테스트를 기록하거나 기존 작업을 조회할 때 사용한다.
---
# 프로젝트 노트

개발 프로젝트 디렉터리에서 명령을 실행한다. 호출 위치로 프로젝트를 식별하므로 노트 디렉터리로 이동할 필요가 없다. 작업을 시작할 때 `imoogi-emacs skill used imoogi-project-notes --provider codex`로 스킬 사용을 기록한다. 아래 예시의 `codex`는 현재 실행 중인 에이전트 이름(`claude-code`, `codex`, `hermes`, `antigravity`)으로 바꾼다.

- **프로젝트 연결**. `imoogi-emacs project init --number 2611.01`을 실행한다. 번호는 사용자가 지정한 값을 사용한다. 기본 위치는 `~/satelite/010. projects/`이며 기존 Emacs 템플릿에 따라 문서가 생성된다.
- **할 일 추가**. `imoogi-emacs add task '로그인 뒤 원래 화면으로 돌아가기' --agent codex`를 실행하고 출력된 작업 ID를 보관한다. 에이전트가 작성할 때는 `--agent`로 Org 속성에 작성 주체를 남긴다.
- **하위 작업 추가**. 부모 작업의 ID로 `imoogi-emacs add subtask "$PARENT_ID" '실패 조건 확인' --agent codex`를 실행한다. 출력은 새 하위 작업의 ID다.
- **인수 테스트**. 실제 작업 ID를 넣어 `imoogi-emacs add task-id ID acceptance-test --scenario '로그아웃 상태에서 상세 화면에 접근한 뒤 로그인하면 같은 화면으로 돌아온다.' --agent codex`를 실행한다. 생성된 산출물은 작업과 연결된다.
- **작업 조회**. `imoogi-emacs query tasks --state TODO --json`으로 프로젝트의 열린 작업을 조회한다. 특정 작업은 `--id ID`, 에이전트가 작성한 작업은 `--agent codex`로 찾는다.

Emacs가 꺼져 있으면 CLI가 자동으로 시작한다. 명령이 실패하면 실제 오류를 확인하고 기존 작업 ID를 조회한 뒤 재시도한다.
