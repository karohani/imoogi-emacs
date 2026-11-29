# Makefile --- imoogi-emacs 진입점
#
# 두 갈래를 담는다.
#   1. 설치 — Emacs 본체(OS 별) + 이 저장소를 ~/.emacs.d 로 연결
#   2. 개발 — 테스트/린트/빌드, 그리고 pre-push 훅이 부르는 ci-local
#
# [HARD] ci-local 을 지우거나 이름을 바꾸지 말 것.
# .git/hooks/pre-push 는 Makefile 이 "존재하기만 하면" 무조건
# `make -C <repo> -s ci-local` 을 부르고, 그 실패를 push 실패로 취급한다.
# 이 타깃이 없으면 "No rule to make target 'ci-local'" 로 모든 push 가 막힌다.
# 훅을 건너뛰려면(기록됨): SKIP_MOAI_PREPUSH=1 git push

SHELL := /usr/bin/env bash
.SHELLFLAGS := -eu -o pipefail -c

# 설치할 Emacs 버전. macOS 는 emacsformacosx.com 의 이 버전 .dmg 를 받는다.
EMACS_VERSION ?= 31.1

# 테스트에 쓸 Emacs 실행 파일.
# 주의: 이 저장소의 개발 머신에서 `emacs` 는 zsh alias 일 뿐 PATH 상의 바이너리가
# 아니다(실측). Make 는 alias 를 모르므로 PATH 에서 못 찾으면 macOS 표준 위치로
# 물러선다. 다른 빌드로 돌리려면: make test EMACS=/경로/Emacs
EMACS ?= $(shell command -v emacs 2>/dev/null || echo /Applications/Emacs.app/Contents/MacOS/Emacs)

GO ?= go
DIST_DIR := .cache/dist

# Org→Anki 백엔드 바이너리 설치 위치. 24-anki.el 은 이 바이너리를
# `exec-path' 에서 이름으로 찾으므로, 여기가 PATH 에 있어야 한다.
ANKI_PREFIX ?= $(HOME)/.local/bin
CLIPBOARD_PREFIX ?= $(HOME)/.local/bin
IMOOGI_CLIP_VERSION ?= dev

.DEFAULT_GOAL := help
.PHONY: help emacs-install emacs-prewarm emacs-where install toolchain-setup tmux-install tmux-check grammars build build-all build-anki-bin build-toolchain build-provenance build-anki build-org-preview build-clipboard build-notes build-imoogi install-imoogi build-emacsctl install-clipboard clipboard-version provenance-generate provenance-verify outdated doctor verify-vendor fmt fmt-check lint test test-elisp test-go test-shell ci-local clean-elc clean

help: ## 이 도움말
	@echo "imoogi-emacs"
	@echo
	@echo "설치"
	@echo "  make emacs-install       Emacs 본체 설치 (OS 자동 감지, 기본 $(EMACS_VERSION))"
	@echo "  make emacs-prewarm       네이티브 컴파일 예열 (설치 시 자동, 끊겼을 때 재실행)"
	@echo "  make emacs-where         이 머신에서 찾은 Emacs 실행 파일 나열"
	@echo "  make install             이 저장소를 ~/.emacs.d 에 연결"
	@echo "  make toolchain-setup     OS/아키텍처를 감지해 동봉 언어 서버 설치"
	@echo "  make tmux-install        tmux 기본 설정 연결 (선택 — 안 해도 Emacs 는 동작)"
	@echo "  make tmux-check          tmux 설정만 검사 (아무것도 바꾸지 않음)"
	@echo "  make grammars            tree-sitter 문법 빌드 (온라인 전용)"
	@echo
	@echo "개발"
	@echo "  make test                elisp + go 테스트"
	@echo "  make provenance-verify   동봉 외부 파일의 출처·SHA-256·누락 여부 검사"
	@echo "  make verify-vendor       provenance-verify의 CI용 이름"
	@echo "  make doctor              bin/ CLI 도구·설치 링크가 최신 소스인지 확인 (ARGS=--fix 로 복구)"
	@echo "  make outdated            동봉 외부 구성 요소의 새 버전 확인 (온라인, ARGS=--all|--json)"
	@echo "  make provenance-generate 온라인 갱신 후 provenance manifest 재생성"
	@echo "  make lint                go vet"
	@echo "  make fmt                 go fmt"
	@echo "  make build               모든 Go 패키지 컴파일 검사"
	@echo "  make build-all           모든 Go CLI를 bin/에 빌드"
	@echo "  make build-anki          Org→Anki 백엔드를 $(ANKI_PREFIX) 에 설치"
	@echo "  make build-clipboard     클립보드 자산 CLI를 bin/에 빌드"
	@echo "  make build-notes         프로젝트 노트 안전 이동 CLI를 bin/에 빌드"
	@echo "  make install-imoogi         노트·스킬 CLI를 ~/.local/bin/imoogi-emacs로 설치"
	@echo "  make build-emacsctl         에이전트→Emacs 알림 CLI를 bin/에 빌드"
	@echo "  make install-clipboard   클립보드 자산 CLI를 $(CLIPBOARD_PREFIX) 에 설치"
	@echo "  make clipboard-version   빌드된 클립보드 CLI 버전 확인"
	@echo "  make ci-local            pre-push 훅이 부르는 전체 검사"
	@echo "  make clean-elc           modules 바이트컴파일 산출물 삭제 (버전 올린 뒤 필수)"
	@echo "  make clean               내려받은 배포본 캐시 삭제"
	@echo
	@echo "변수"
	@echo "  EMACS_VERSION=$(EMACS_VERSION)"
	@echo "  EMACS=$(EMACS)"

## ---------------------------------------------------------------- 설치

emacs-install: ## Emacs 본체를 설치한다 (macOS: emacsformacosx.com, Linux: 배포판 패키지)
	@EMACS_VERSION=$(EMACS_VERSION) ./scripts/install-emacs.sh

emacs-prewarm: ## 네이티브 컴파일을 미리 끝내둔다 (emacs-install 이 자동으로 하지만, 끊겼을 때 이어서)
	@EMACS_VERSION=$(EMACS_VERSION) ./scripts/install-emacs.sh --prewarm "$(EMACS)"

emacs-where: ## 이 머신에서 찾은 Emacs 실행 파일을 모두 보여준다
	@echo "PATH:"
	@command -v emacs || echo "  (없음 — zsh alias 는 Make 에서 보이지 않는다)"
	@echo "/Applications:"
	@ls -d /Applications/Emacs*.app 2>/dev/null || echo "  (없음)"
	@echo
	@echo "make 가 쓸 값: $(EMACS)"
	@"$(EMACS)" --version 2>/dev/null | head -1 || echo "  (실행할 수 없음)"

install: ## 이 저장소를 ~/.emacs.d 로 연결한다
	@./scripts/install.sh

toolchain-setup: ## OS/아키텍처를 감지해 호환되는 동봉 언어 서버를 설치한다
	@./scripts/setup-toolchain.sh

tmux-install: ## tmux 기본 설정을 ~/.tmux.conf 로 연결한다 (선택 사항)
	@./scripts/install-tmux.sh

tmux-check: ## tmux 설정을 임시 서버에서 검사만 한다 (파일을 바꾸지 않는다)
	@./scripts/install-tmux.sh --check

grammars: ## tree-sitter 문법을 vendor/tree-sitter/ 로 빌드한다 (온라인 머신 전용)
	@./scripts/build-grammars.sh

## ---------------------------------------------------------------- 개발

build: ## 모든 Go 패키지가 컴파일되는지 검사한다
	@$(GO) build ./...

build-all: build-toolchain build-anki-bin build-org-preview build-clipboard build-notes build-imoogi build-emacsctl build-provenance ## 모든 Go CLI를 bin/에 빌드한다
	@echo "모든 Go CLI 빌드 완료: bin/"

build-toolchain: ## 언어 도구 설치 CLI를 bin/에 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-toolchain ./cmd/imoogi-toolchain

build-anki-bin: ## Org→Anki 백엔드를 bin/에 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-anki ./cmd/imoogi-anki

build-provenance: ## 공급망 매니페스트 CLI를 bin/에 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-provenance ./cmd/imoogi-provenance

build-org-preview: ## 로컬 Org 브라우저 미리보기 서버를 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-org-preview ./cmd/imoogi-org-preview

build-clipboard: ## 클립보드 텍스트·파일·이미지 판별 및 자산 복사 CLI를 빌드한다
	@mkdir -p bin
	@$(GO) build -ldflags "-X main.version=$(IMOOGI_CLIP_VERSION)" -o bin/imoogi-clip ./cmd/imoogi-clip

build-imoogi: ## 노트와 스킬을 관리하는 통합 CLI를 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi ./cmd/imoogi

install-imoogi: build-imoogi ## ~/.local/bin/imoogi-emacs로 연결한다
	@mkdir -p "$(HOME)/.local/bin"
	@dest="$(HOME)/.local/bin/imoogi-emacs"; target="$(CURDIR)/bin/imoogi"; \
	if [ -L "$$dest" ] && [ "$$(readlink "$$dest")" = "$$target" ]; then exit 0; fi; \
	if [ -e "$$dest" ] && [ ! -L "$$dest" ]; then echo "install-imoogi: refusing to overwrite non-symlink $$dest" >&2; exit 1; fi; \
	ln -sfn "$$target" "$$dest"

build-notes: ## 프로젝트 노트 검증 이동 CLI를 bin/에 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-notes ./cmd/imoogi-notes

build-emacsctl: ## 코딩 에이전트가 Emacs 에 알림을 보내는 CLI를 bin/에 빌드한다
	@mkdir -p bin
	@$(GO) build -o bin/imoogi-emacsctl ./cmd/imoogi-emacsctl

install-clipboard: ## 클립보드 자산 CLI를 CLIPBOARD_PREFIX 에 설치한다
	@mkdir -p "$(CLIPBOARD_PREFIX)"
	@$(GO) build -ldflags "-X main.version=$(IMOOGI_CLIP_VERSION)" -o "$(CLIPBOARD_PREFIX)/imoogi-clip" ./cmd/imoogi-clip
	@echo "설치됨: $(CLIPBOARD_PREFIX)/imoogi-clip"
	@case ":$$PATH:" in \
	  *":$(CLIPBOARD_PREFIX):"*) echo "PATH 에 이미 포함돼 있다 — 28-clipboard.el 이 바로 찾는다." ;; \
	  *) echo "주의: $(CLIPBOARD_PREFIX) 가 PATH 에 없다. PATH 에 넣거나 저장소의 bin/imoogi-clip을 사용하려면 make build-clipboard를 실행할 것." ;; \
	esac

clipboard-version: build-clipboard ## 빌드 결과의 버전을 표시한다
	@bin/imoogi-clip --version

build-anki: ## Org→Anki 백엔드 바이너리를 ANKI_PREFIX 에 설치한다
	@mkdir -p "$(ANKI_PREFIX)"
	@$(GO) build -o "$(ANKI_PREFIX)/imoogi-anki" ./cmd/imoogi-anki
	@echo "설치됨: $(ANKI_PREFIX)/imoogi-anki"
	@case ":$$PATH:" in \
	  *":$(ANKI_PREFIX):"*) echo "PATH 에 이미 포함돼 있다 — 24-anki.el 이 바로 찾는다." ;; \
	  *) echo "주의: $(ANKI_PREFIX) 가 PATH 에 없다. PATH 에 넣거나 (setq imoogi-binary-path \"$(ANKI_PREFIX)/imoogi-anki\") 로 지정할 것." ;; \
	esac

fmt: ## Go 코드를 포맷한다
	@$(GO) fmt ./...

fmt-check: ## 포맷이 어긋난 파일이 있으면 실패한다 (ci-local 용)
	@unformatted="$$(gofmt -l . | grep -v -e '^vendor/' -e '^\.claude/worktrees/' -e '^\.moai/worktrees/' || true)"; \
	 if [ -n "$$unformatted" ]; then \
	   echo "gofmt 필요:" >&2; echo "$$unformatted" >&2; \
	   echo "고치려면: make fmt" >&2; exit 1; \
	 fi

lint: ## go vet
	@$(GO) vet ./...

test-elisp: ## elisp 테스트 (check-parens + 오프라인 부팅 + ert)
	@EMACS="$(EMACS)" ./tests/run.sh

test-go: ## Go 테스트
	@$(GO) test ./...

test-shell: ## 설치/플랫폼 감지 셸 테스트
	@bash ./tests/setup-toolchain-test.sh

provenance-generate: ## 온라인 vendoring/build 후 고정 출처와 파일 SHA-256을 갱신한다
	@$(GO) run ./cmd/imoogi-provenance generate

provenance-verify: ## 동봉 외부 파일이 provenance manifest와 정확히 일치하는지 검사한다
	@$(GO) run ./cmd/imoogi-provenance verify

doctor: ## bin/ CLI 도구와 설치 링크가 현재 소스로 만들어졌는지 확인한다 (ARGS=--fix 로 다시 빌드·연결)
	@$(GO) run ./cmd/imoogi-doctor $(ARGS)

outdated: ## 동봉 외부 구성 요소의 새 버전을 확인한다 (온라인, 읽기 전용)
	@$(GO) run ./cmd/imoogi-provenance outdated $(ARGS)

verify-vendor: provenance-verify ## CI/감사용 vendored provenance 검사

test: verify-vendor test-elisp test-go test-shell ## 전체 테스트

ci-local: fmt-check lint test ## pre-push 훅 진입점 — 지우지 말 것 (파일 상단 [HARD] 참고)

clean-elc: ## modules 의 바이트컴파일 산출물을 지운다 (다음 부팅에 재생성)
	@echo "지우기 전 — 어느 Emacs 가 컴파일했는지:"
	@find modules -name '*.elc' -print | while IFS= read -r f; do \
	   [ -e "$$f" ] || continue; \
	   head -c 200 "$$f" | strings | grep -o 'in Emacs version [0-9.]*' | head -1; \
	 done | sort | uniq -c | sed 's/^/  /' || true
	@find modules -name '*.elc' -delete
	@echo "== modules/**/*.elc 삭제됨 — 다음 Emacs 부팅에서 재생성됩니다"
	@echo "   (vendor/elpa 의 .elc 는 커밋 대상이라 건드리지 않습니다)"

clean: ## 내려받은 Emacs 배포본 캐시를 지운다
	@rm -rf $(DIST_DIR)
	@echo "== 삭제됨: $(DIST_DIR)"
