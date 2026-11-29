;;; project-notes-doctor.el --- Sequential installation data upgrades -*- lexical-binding: t; -*-

(require 'cl-lib)
(require 'json)

(declare-function imoogi-project-notes-migrate "project-notes-migration")
(declare-function imoogi-project-notes--migration-write-json "project-notes-migration")

(defun imoogi-doctor--observe-notes ()
  (vconcat (imoogi-project-notes-migrate nil)))

(defun imoogi-doctor--classify-notes (folders)
  "Compute step readiness from observed FOLDERS without reading the filesystem."
  (let ((statuses (mapcar (lambda (folder) (alist-get 'status folder)) folders)))
    (cond ((cl-every (lambda (status) (equal status "done")) statuses) "done")
          ((cl-every (lambda (status) (member status '("done" "ready" "resume"))) statuses)
           "ready")
          (t "conflict"))))

(defun imoogi-doctor--apply-notes ()
  (imoogi-project-notes-migrate t))

(defconst imoogi-doctor--steps
  '((0 1 "satelite-project-notes" imoogi-doctor--observe-notes
       imoogi-doctor--classify-notes imoogi-doctor--apply-notes))
  "Ordered upgrade data.  Each entry is (FROM TO NAME OBSERVE CLASSIFY APPLY).
OBSERVE returns JSON-encodable evidence.  CLASSIFY is a pure function of it
returning ready, done or conflict.  APPLY is a replayable action.")

(defun imoogi-doctor--plan (current steps)
  "Compute all adjacent STEPS after CURRENT and reject invalid version chains."
  (let ((expected 0))
    (dolist (step steps)
      (unless (and (eql (nth 0 step) expected)
                   (eql (nth 1 step) (1+ expected)))
        (user-error "Doctor upgrade chain is incomplete at data version %d" expected))
      (cl-incf expected))
    (unless (and (natnump current) (<= current expected))
      (user-error "Unsupported local data version %S (this CLI supports 0..%d)" current expected))
    (nthcdr current steps)))

(defun imoogi-doctor--read-version (file)
  "Read the last verified local version from FILE.  An absent file means zero."
  (cond ((file-symlink-p file) (user-error "Doctor state is a symbolic link: %s" file))
        ((not (file-exists-p file)) 0)
        (t
         (let ((version (with-temp-buffer
                          (insert-file-contents file)
                          (alist-get 'data_version
                                     (json-parse-string (buffer-string) :object-type 'alist)))))
           (unless (natnump version) (user-error "Invalid data_version in %s" file))
           version))))

(defun imoogi-doctor--run (file dry-run)
  (let* ((start (imoogi-doctor--read-version file))
         (current start)
         (steps (imoogi-doctor--plan current imoogi-doctor--steps))
         reports)
    (dolist (step steps)
      (pcase-let* ((`(,from ,to ,name ,observe ,classify ,apply-step) step)
                   ;; A later step can depend on the preceding action's effects.
                   (pending (and dry-run (/= from start)))
                   (details (unless pending (funcall observe)))
                   (status (if pending "pending" (funcall classify details))))
        (unless dry-run
          (pcase status
            ("ready" (funcall apply-step)
             (setq details (funcall observe) status (funcall classify details)))
            ("done" nil))
          (unless (equal status "done")
            (user-error "Doctor step %d -> %d (%s): %s. Inspect with doctor --dry-run"
                        from to name status))
          (imoogi-project-notes--migration-write-json file `((data_version . ,to)))
          (setq current to))
        (push `((from_version . ,from) (to_version . ,to) (name . ,name)
                (status . ,status) ,@(unless pending `((details . ,details))))
              reports)))
    `((from_version . ,start) (target_version . ,(length imoogi-doctor--steps))
      (current_version . ,current) (dry_run . ,(if dry-run t :json-false))
      (steps . ,(vconcat (nreverse reports))))))

(defun imoogi-project-notes-doctor (&optional dry-run)
  "Upgrade this Emacs installation one data version at a time.
With DRY-RUN, return the plan without running actions or writing state.
Return an alist suitable for `json-encode'."
  (let ((file (expand-file-name "imoogi/data-version.json" user-emacs-directory)))
    (if dry-run
        (imoogi-doctor--run file t)
      (make-directory (file-name-directory file) t)
      (let ((create-lockfiles t))
        (when (file-locked-p file) (user-error "Another doctor is active: %s" file))
        ;; Concurrent starts must not prompt or steal the winning process's lock.
        (cl-letf (((symbol-function 'ask-user-about-lock)
                   (lambda (&rest _) (user-error "Another doctor is active: %s" file))))
          (lock-file file))
        (unless (eq t (file-locked-p file)) (user-error "Could not lock doctor state: %s" file))
        (unwind-protect (imoogi-doctor--run file nil) (unlock-file file))))))

(provide 'imoogi-project-notes-doctor)
;;; project-notes-doctor.el ends here
