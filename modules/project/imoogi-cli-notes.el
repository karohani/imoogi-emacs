;;; imoogi-cli-notes.el --- Org commands for the imoogi CLI -*- lexical-binding: t; -*-

(require 'imoogi-project-notes)
(require 'imoogi-emacsctl)

(defun imoogi-cli--options (args allowed)
  "Read CLI option ARGS, permitting only names in ALLOWED."
  (let (options)
    (while args
      (let ((name (pop args)))
        (unless (member name allowed) (user-error "알 수 없는 옵션: %s" name))
        (when (assoc name options) (user-error "중복 옵션: %s" name))
        (push (cons name
                    (if (member name '("--json" "--parent-options")) t
                      (let ((value (pop args)))
                        (unless (and value (not (string-prefix-p "--" value))
                                     (imoogi-emacsctl--task-line-p value))
                          (user-error "%s 옵션에 한 줄 값을 입력하세요" name))
                        value)))
              options)))
    (when-let* ((agent (cdr (assoc "--agent" options))))
      (unless (member agent '("codex" "claude-code" "hermes" "antigravity"))
        (user-error "지원하지 않는 provider: %s" agent)))
    options))

(defun imoogi-cli--add-task (entry title agent &optional parent)
  "Append TITLE to ENTRY's tasks or PARENT's subtree and return its ID."
  (unless (and title (imoogi-emacsctl--task-line-p title))
    (user-error "작업 제목은 한 줄로 입력하세요"))
  (imoogi-project-notes--ensure-entry-mutable entry "작업 추가")
  (let ((file (alist-get 'tasks-file entry))
        (id (org-id-new)))
    (when (stringp (file-locked-p file)) (user-error "작업 파일이 잠겨 있습니다: %s" file))
    (imoogi-project-notes--endpoint-preimage 'task (current-buffer) "작업 추가")
    (unless (car org-not-done-keywords) (user-error "미완료 TODO 상태가 없습니다"))
    (atomic-change-group
      (let ((level 1))
        (if parent
            (let ((matches (cl-remove-if-not
                            (lambda (task) (equal parent (alist-get 'selector (cdr task))))
                            (imoogi-cli--select-tasks entry '(("--parent-options" . t))))))
              (unless (length= matches 1)
                (user-error "상위 작업을 찾을 수 없거나 중복되었습니다. 작업 목록을 다시 확인하세요"))
              (goto-char (caar matches))
              (setq level (org-get-valid-level (org-outline-level) 1))
              (org-end-of-subtree t t))
          (goto-char (point-max)))
        (unless (bolp) (insert "\n"))
        (insert (make-string level ?*) " " (car org-not-done-keywords) " " title "\n"))
      (forward-line -1)
      (org-entry-put nil "ID" id)
      (when (eq 'central (imoogi-project-notes--entry-todo-storage entry))
        (org-entry-put nil "CATEGORY" (imoogi-project-notes--entry-name entry))
        (org-entry-put nil "IMOOGI_PROJECT_ID" (imoogi-project-notes--entry-derived-note-id entry)))
      (when agent (org-entry-put nil "IMOOGI_AGENT" agent))
      (imoogi-emacsctl--task-save))
    (ignore-errors (org-id-add-location id file))
    id))

(defun imoogi-cli--select-tasks (entry options)
  "Return selected (POSITION . ROW) pairs for ENTRY in file order."
  (let* ((central (eq 'central (imoogi-project-notes--entry-todo-storage entry)))
         (candidates (when central (imoogi-project-notes--entries-for-tasks-file buffer-file-name)))
         (note-id (imoogi-project-notes--entry-derived-note-id entry))
         (state-filter (cdr (assoc "--state" options)))
         (id-filter (cdr (assoc "--id" options)))
         (agent-filter (cdr (assoc "--agent" options)))
         (parent-options (assoc "--parent-options" options))
         (snapshot (when parent-options
                     (secure-hash 'sha256 (concat (file-truename buffer-file-name) "\0"
                                                  (secure-hash 'sha256 (current-buffer))))))
         rows)
    (org-map-entries
     (lambda ()
       (let ((state (org-get-todo-state))
             (id (org-entry-get nil "ID"))
             (agent (org-entry-get nil "IMOOGI_AGENT"))
             (owner (org-entry-get nil "IMOOGI_PROJECT_ID")))
         (when (and state
                    (or (not state-filter) (equal state-filter state))
                    (or (not id-filter) (equal id-filter id))
                    (or (not agent-filter) (equal agent-filter agent))
                    (or (not central)
                        (if owner (and (equal owner note-id)
                                       (imoogi-project-notes--entry-from-project-id
                                        owner candidates "조회"))
                          (let ((legacy (imoogi-project-notes--entry-from-category
                                         (org-get-category) candidates)))
                            (and legacy (imoogi-project-notes--entry-equal-p entry legacy))))))
           (push (cons (point)
                       `((id . ,id) (state . ,state) (title . ,(org-get-heading t t t t))
                         (agent . ,agent)
                         ,@(when parent-options
                             `((selector . ,(or id (format "org-pos:%s:%d" snapshot (point))))
                               (level . ,(org-outline-level))))))
                 rows)))))
    (nreverse rows)))

(defun imoogi-cli--artifact (entry id options)
  "Attach an acceptance-test artifact to ENTRY's task ID."
  (let ((matches (imoogi-cli--select-tasks entry (list (cons "--id" id)))))
    (unless (length= matches 1) (user-error "프로젝트에서 고유한 작업 ID를 찾지 못했습니다: %s" id))
    (goto-char (caar matches))
    (let* ((title (or (cdr (assoc "--title" options))
                      (concat (org-get-heading t t t t) " 인수 테스트")))
           (scenario (cdr (assoc "--scenario" options)))
           (sections (concat "** 인수 테스트 시나리오\n"
                             (when scenario (concat "- " scenario "\n"))
                             "\n*** 사전 조건\n\n*** 실행 절차\n\n*** 기대 결과\n"))
           (imoogi-project-notes--artifact-types
            (cons (list 'acceptance-test "인수 테스트" "acceptance-test" sections)
                  imoogi-project-notes--artifact-types)))
      (buffer-file-name
       (imoogi-project-notes-create-artifact
        'acceptance-test title entry (cdr (assoc "--agent" options)))))))

(defun imoogi-cli--format-tasks (entry options)
  (let ((rows (mapcar #'cdr (imoogi-cli--select-tasks entry options))))
    (if (assoc "--json" options)
        (json-encode (vconcat rows))
      (mapconcat (lambda (row)
                   (mapconcat (lambda (key) (or (alist-get key row) ""))
                              '(id state title agent) "\t"))
                 rows "\n"))))

(defun imoogi-cli--nearest-entry (directory entries paths)
  "Find the closest registered parent of canonical DIRECTORY using PATHS."
  ;; On macOS even file-in-directory-p can compare differently normalized
  ;; names as text. Walk upward and compare actual directory identities.
  (let ((ancestor (directory-file-name (file-truename directory)))
        (candidates
         (cl-loop for entry in entries
                  for dir = (funcall paths entry)
                  when (and dir (not (file-remote-p dir)) (file-directory-p dir))
                  collect (cons dir entry)))
        match)
    (while (and ancestor candidates (not match))
      (setq match (cl-assoc ancestor candidates :test #'file-equal-p))
      (let ((next (directory-file-name (file-name-directory ancestor))))
        (setq ancestor (unless (equal ancestor next) next))))
    (cdr match)))

(defun imoogi-cli--workspace-entry (directory root project)
  "Resolve DIRECTORY to its registered notes or source workspace.
A note directory takes precedence over its enclosing Git repository.
A separate nested source project keeps its own project.el identity."
  (let ((entries (imoogi-project-notes--all-entries)))
    (or (imoogi-cli--nearest-entry directory entries (lambda (e) (alist-get 'notes-dir e)))
        (imoogi-project-notes--find-entry-by-key (imoogi-project-notes--identity-key root) entries)
        (let ((source (lambda (e) (or (alist-get 'effective-source-root e)
                                      (alist-get 'source-root e)))))
          (if project
              (cl-find-if (lambda (entry)
                            (when-let* ((dir (funcall source entry))
                                        ((not (file-remote-p dir))))
                              (file-equal-p root dir)))
                          entries)
            (imoogi-cli--nearest-entry directory entries source))))))

(defun imoogi-cli-dispatch (cwd args)
  "Run an imoogi note command with string ARGS in the caller's CWD."
  (unless (and (stringp cwd) (file-name-absolute-p cwd)
               (not (file-remote-p cwd)) (file-directory-p cwd))
    (user-error "로컬 개발 폴더를 찾지 못했습니다: %s" cwd))
  (with-temp-buffer
    (setq default-directory (file-name-as-directory (file-truename cwd)))
    (let* ((imoogi-project-notes-directory (imoogi-project-notes-root))
           (project (project-current nil default-directory))
           (root (if project (project-root project) default-directory))
           (entry (imoogi-cli--workspace-entry default-directory root project)))
      (save-window-excursion
        (if (and (equal (car args) "project") (equal (cadr args) "init"))
            (let* ((options (imoogi-cli--options (cddr args) '("--number")))
                   (requested (cdr (assoc "--number" options))))
              (if entry
                  (progn
                    (when (and requested (not (equal requested (alist-get 'number-id entry))))
                      (user-error "이미 다른 번호로 연결된 프로젝트입니다"))
                    (alist-get 'notes-dir entry))
                (imoogi-project-notes-setup
                 root nil (or requested (imoogi-project-notes--next-number-id
                                          'monthly (format-time-string "%y%m"))))))
          (unless entry (user-error "프로젝트에 연결된 노트가 없습니다. imoogi project init을 실행하세요"))
          (let ((file (alist-get 'tasks-file entry)))
            (unless (file-regular-p file) (user-error "작업 파일을 찾지 못했습니다: %s" file))
            (with-current-buffer (find-file-noselect file)
              (save-excursion
                (save-restriction
                  (widen)
                  (pcase args
                    (`("add" "task" ,title . ,rest)
                     (imoogi-cli--add-task
                      entry title (cdr (assoc "--agent" (imoogi-cli--options rest '("--agent"))))))
                    (`("add" "subtask" ,parent ,title . ,rest)
                     (imoogi-cli--add-task
                      entry title (cdr (assoc "--agent" (imoogi-cli--options rest '("--agent"))))
                      parent))
                    (`("add" "task-id" ,id "acceptance-test" . ,rest)
                     (imoogi-cli--artifact entry id (imoogi-cli--options
                                                     rest '("--title" "--scenario" "--agent"))))
                    (`("query" "tasks" . ,rest)
                     (imoogi-cli--format-tasks entry (imoogi-cli--options
                                                      rest '("--state" "--id" "--agent" "--json" "--parent-options"))))
                    (_ (user-error "지원하지 않는 노트 명령: %s" args))))))))))))

(provide 'imoogi-cli-subtasks)
(provide 'imoogi-cli-notes)
;;; imoogi-cli-notes.el ends here
