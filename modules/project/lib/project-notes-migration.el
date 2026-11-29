;;; project-notes-migration.el --- Move local note collections -*- lexical-binding: t; -*-

(require 'cl-lib)
(require 'json)

(defun imoogi-project-notes--migration-file-hash (file)
  (with-temp-buffer
    (set-buffer-multibyte nil)
    (insert-file-contents-literally file)
    (secure-hash 'sha256 (current-buffer))))

(defun imoogi-project-notes--migration-manifest (root)
  "List names, content hashes and link targets beneath ROOT, including dotfiles."
  (let (entries)
    (cl-labels
        ((walk (dir)
           (dolist (file (directory-files dir t directory-files-no-dot-files-regexp))
             (let ((relative (file-relative-name file root)))
               (cond
                ((file-symlink-p file)
                 (push (list relative 'link (file-symlink-p file)) entries))
                ((file-directory-p file)
                 (push (list relative 'directory) entries)
                 (walk file))
                ((file-regular-p file)
                 (push (list relative 'file
                             (imoogi-project-notes--migration-file-hash file))
                       entries))
                (t (user-error "Unsupported note file: %s" file)))))))
      (walk root))
    entries))

(defun imoogi-project-notes--migration-digest (root)
  (let ((print-length nil) (print-level nil))
    (secure-hash 'sha256 (encode-coding-string
                          (prin1-to-string (imoogi-project-notes--migration-manifest root))
                          'utf-8))))

(defun imoogi-project-notes--migration-path (file old new)
  "Map FILE at or beneath OLD to NEW.  Preserve directory spelling."
  (when (and (stringp file) (file-name-absolute-p file) (not (file-remote-p file)))
    (let ((path (expand-file-name file))
          (prefix (file-name-as-directory old)))
      (cond ((equal path old) new)
            ((string-prefix-p prefix path)
             (concat (file-name-as-directory new) (substring path (length prefix))))
            ;; macOS can enumerate NFD while the registry retains NFC.  Check
            ;; directory identity before folding spellings so Linux siblings
            ;; with distinct inodes remain independent.
            ((let* ((base (file-name-directory old))
                    (relative (and (string-prefix-p base path)
                                   (substring path (length base))))
                    (slash (and relative (string-match "/" relative)))
                    (first (and relative (substring relative 0 slash)))
                    (candidate (and first (expand-file-name first base))))
               (when (and candidate
                          (or (file-equal-p candidate old)
                              ;; Done replay may see a decomposed legacy name
                              ;; after OLD was retired.  Confirm the matching
                              ;; spelling names the same destination object.
                              (and (not (file-exists-p old))
                                   (equal (ucs-normalize-NFC-string first)
                                          (ucs-normalize-NFC-string (file-name-nondirectory old)))
                                   (file-equal-p new (expand-file-name first (file-name-directory new))))))
                 (concat new (if slash (substring relative slash) "")))))))))

(defun imoogi-project-notes--migration-write (file contents coding)
  "Atomically publish CONTENTS in FILE using CODING."
  (make-directory (file-name-directory file) t)
  (let ((temp (make-temp-file (concat file ".tmp-"))))
    (unwind-protect
        (progn
          (let ((coding-system-for-write coding))
            (write-region contents nil temp nil 'silent))
          (when (file-exists-p file) (set-file-modes temp (file-modes file)))
          (rename-file temp file t))
      (when (file-exists-p temp) (delete-file temp)))))

(defun imoogi-project-notes--migration-write-json (file value)
  "Atomically publish VALUE as JSON in FILE."
  (let ((json-encoding-pretty-print t))
    (imoogi-project-notes--migration-write file (concat (json-encode value) "\n") 'utf-8-unix)))

(defun imoogi-project-notes--with-file-lock (file active-message fn)
  "Run FN while holding an exclusive Emacs lockfile on FILE.
Signal a `user-error' with ACTIVE-MESSAGE if FILE is already locked."
  (make-directory (file-name-directory file) t)
  (let ((create-lockfiles t))
    (when (file-locked-p file) (user-error "%s" active-message))
    ;; Concurrent starts must not prompt or steal the winning process's lock.
    (cl-letf (((symbol-function 'ask-user-about-lock)
               (lambda (&rest _) (user-error "%s" active-message))))
      (lock-file file))
    (unless (eq t (file-locked-p file))
      (user-error "Could not lock %s" file))
    (unwind-protect (funcall fn) (unlock-file file))))

(defun imoogi-project-notes--migration-write-registry (entries)
  "Atomically write ENTRIES to the project notes registry."
  (imoogi-project-notes--migration-write-json
   (imoogi-project-notes--registry-file)
   `((version . 1) (projects . ,(vconcat entries)))))

(defun imoogi-project-notes--migration-backup-path (source)
  "Return the sibling retirement path for SOURCE."
  (expand-file-name
   (concat ".imoogi-retired-" (secure-hash 'sha256 source))
   (file-name-directory source)))

(defun imoogi-project-notes--migration-source-matches-p (record dir)
  "Return non-nil if DIR matches RECORD's verified source ID and digest."
  (and (equal (alist-get 'original record) (imoogi-project-notes--migration-id dir))
       (equal (alist-get 'digest record) (imoogi-project-notes--migration-digest dir))))

(defun imoogi-project-notes--migration-dest-matches-p (record dir)
  "Return non-nil if DIR matches RECORD's verified copy ID and digest."
  (and (equal (alist-get 'copy record) (imoogi-project-notes--migration-id dir))
       (equal (or (alist-get 'destination_digest record) (alist-get 'digest record))
              (imoogi-project-notes--migration-digest dir))))

(defun imoogi-project-notes--migration-id (dir)
  "Identify the directory object at DIR, rejecting symlink substitution."
  (when (and (not (file-symlink-p dir)) (file-directory-p dir))
    (let ((attrs (file-attributes dir)))
      (format "%s:%s" (file-attribute-device-number attrs)
              (file-attribute-inode-number attrs)))))

(defun imoogi-project-notes--migration-central-links (old new stage)
  "Rebase generated external agenda references in the verified STAGE copy.
Return the names of changed files so their open buffers can be refreshed."
  (let ((entry (cl-find-if
                (lambda (row)
                  (and (equal "central" (alist-get 'todo-storage row))
                       (file-equal-p old (alist-get 'notes-dir row))))
                (imoogi-project-notes--read-registry)))
        changed)
    (when entry
      (let* ((agenda (alist-get 'tasks-file entry))
             (before (file-relative-name agenda old))
             (after (file-relative-name agenda new)))
        (unless (equal before after)
          (dolist (name '("project.org" "tasks.org" "journal.org"))
            (let ((file (expand-file-name name stage)))
              (when (and (file-regular-p file) (not (file-symlink-p file)))
                (with-temp-buffer
                  (insert-file-contents file)
                  (delay-mode-hooks (org-mode))
                  (let ((positions (org-element-map (org-element-parse-buffer) 'link
                                                    (lambda (link)
                                                      (when (and (eq (org-element-property :format link) 'bracket)
                                                                 (equal (org-element-property :raw-link link)
                                                                        (concat "file:" before)))
                                                        (+ (org-element-property :begin link) 7))))))
                    (when positions
                      (dolist (position (reverse positions))
                        (goto-char position)
                        (delete-region position (+ position (length before)))
                        (insert after))
                      (let ((coding-system-for-write buffer-file-coding-system))
                        (write-region nil nil file nil 'silent))
                      (push name changed)))))))
          (let ((metadata (imoogi-project-notes--metadata-file stage)))
            (when (and (file-regular-p metadata) (not (file-symlink-p metadata)))
              ;; Preserve unknown keys, objects and array types.
              (let* ((json-object-type 'hash-table) (json-array-type 'vector)
                     (json-key-type 'string) (json-null :null)
                     (data (json-read-file metadata)))
                (when (equal (gethash "tasks" data) before)
                  (puthash "tasks" after data)
                  (imoogi-project-notes--migration-write-json metadata data)
                  (push (file-name-nondirectory metadata) changed))))))))
    changed))

(defun imoogi-project-notes--migrate-org-indexes (map-file)
  "Retarget Agenda and Org ID paths for which MAP-FILE returns a new value."
  (let ((targets (if (stringp org-agenda-files)
                     (imoogi-org--current-agenda-targets)
                   org-agenda-files)))
    (dolist (target targets)
      (let* ((path (expand-file-name target org-directory))
             (mapped (funcall map-file path)))
        (when mapped (imoogi-project-notes--replace-agenda-target path mapped)))))
  (when org-id-track-globally
    (unless org-id-locations (org-id-locations-load))
    (when (hash-table-p org-id-locations)
      (let (mapped)
        (maphash (lambda (id file)
                   (when-let* ((target (funcall map-file (expand-file-name file))))
                     (push (cons id target) mapped)))
                 org-id-locations)
        (dolist (item mapped) (puthash (car item) (cdr item) org-id-locations))
        (setq org-id-files (mapcar (lambda (file)
                                     (or (funcall map-file (expand-file-name file))
                                         file))
                                   org-id-files))
        (when (or mapped (file-exists-p org-id-locations-file))
          (org-id-locations-save))))))

(defun imoogi-project-notes--migration-treemacs (old new)
  "Retarget live projects and path records in lazily loaded Treemacs state."
  (let* ((file (if (boundp 'treemacs-persist-file) treemacs-persist-file
                 (locate-user-emacs-file ".cache/treemacs-persist")))
         (buffer (and file (find-buffer-visiting file))))
    (when (and buffer (buffer-modified-p buffer))
      (user-error "Save or close the modified Treemacs persistence file: %s" file))
    (when (imoogi-project-notes--replace-treemacs-root old new t)
      (user-error "Treemacs workspace update failed for %s" old))
    (when (and file (file-readable-p file))
      (with-temp-buffer
        (insert-file-contents file)
        (let ((inhibit-modification-hooks t) changed)
          (while (re-search-forward "^ - path :: \\(.*\\)$" nil t)
            (let* ((previous (match-string 1))
                   (target (save-match-data (imoogi-project-notes--migration-path previous old new))))
              (when target
                (replace-match (if (string-prefix-p "~/" previous)
                                   (abbreviate-file-name target) target) t t nil 1)
                (setq changed t))))
          (when changed
            (imoogi-project-notes--migration-write file (buffer-string) buffer-file-coding-system)
            (when buffer (with-current-buffer buffer (revert-buffer t t t)))))))))

(defun imoogi-project-notes--migrate-mappings (old new &optional rewritten)
  "Persist registry and session paths for a verified copy of OLD at NEW.
Every update can be replayed after a partial mapping update."
  (let ((entries (imoogi-project-notes--read-registry))
        changed)
    (dolist (entry entries)
      (dolist (key '(notes-dir project-file journal-file tasks-file source-root
                               effective-source-root))
        (when-let* ((target (imoogi-project-notes--migration-path
                             (alist-get key entry) old new)))
          (setf (alist-get key entry) target)
          (setq changed t))))
    (when changed
      (imoogi-project-notes--migration-write-registry entries))
    (dolist (b (buffer-list))
      (with-current-buffer b
        (when-let* ((target (imoogi-project-notes--migration-path buffer-file-name old new)))
          ;; A folder move carries assets along with the document.  Running
          ;; single-file rename hooks here would import those assets again.
          (imoogi-project-notes--retarget-buffer-file target)
          (when (member (file-relative-name target new) rewritten)
            (revert-buffer t t t)))
        (dolist (var '(default-directory imoogi-project-notes-source-root
                                         imoogi-project-notes-directory-local dired-directory))
          (when-let* (((boundp var))
                      (target (imoogi-project-notes--migration-path
                               (symbol-value var) old new)))
            (set (make-local-variable var) target)
            (when (and (eq var 'dired-directory) (derived-mode-p 'dired-mode))
              (revert-buffer nil t))))))
    (imoogi-project-notes--migrate-org-indexes
     (lambda (file) (imoogi-project-notes--migration-path file old new)))
    (when (boundp 'imoogi-project-perspective-alist)
      (dolist (pair imoogi-project-perspective-alist)
        (when-let* ((target (imoogi-project-notes--migration-path (car pair) old new)))
          (setcar pair target))))
    (imoogi-project-notes--migration-treemacs old new)
    (when (fboundp 'imoogi-perspective-state-save) (imoogi-perspective-state-save))
    (imoogi-project-notes--rebuild-context-directories)))

(defun imoogi-project-notes--migration-repair-missing-files (new)
  "Restore missing legacy file paths using validated metadata beneath NEW.
Apply index changes before committing registry paths so repair is replayable."
  (let* ((entries (imoogi-project-notes--read-registry))
         (metadata-file (imoogi-project-notes--metadata-file new))
         (entry (cl-find-if (lambda (row) (file-equal-p (alist-get 'notes-dir row) new))
                            entries))
         fixes)
    (when (and entry (file-regular-p metadata-file)
               (not (file-symlink-p metadata-file)))
      (let ((metadata (imoogi-project-notes--read-metadata-file metadata-file)))
        (when (equal (alist-get 'key entry) (alist-get 'key metadata))
          (pcase-dolist (`(,field . ,key) '((project-file . overview)
                                            (tasks-file . tasks)
                                            (journal-file . journal)))
            (let* ((previous (alist-get field entry))
                   (relative (alist-get key metadata))
                   (target (expand-file-name relative new)))
              (when (and (not (file-remote-p previous))
                         (not (file-exists-p previous))
                         (not (and (eq field 'tasks-file)
                                   (eq 'central (imoogi-project-notes--entry-todo-storage entry))))
                         (not (file-name-absolute-p relative))
                         (file-in-directory-p target new)
                         (file-regular-p target))
                (push (cons (expand-file-name previous) target) fixes)
                (setf (alist-get field entry) target)))))))
    (when fixes
      (imoogi-project-notes--migrate-org-indexes (lambda (file) (cdr (assoc file fixes))))
      (imoogi-project-notes--migration-write-registry entries)
      (imoogi-project-notes--rebuild-context-directories))))

(defun imoogi-project-notes--migration-check-buffers (old new)
  (dolist (b (buffer-list))
    (let ((file (buffer-file-name b)))
      (when (and file (buffer-modified-p b)
                 (or (imoogi-project-notes--migration-path file old new)
                     (imoogi-project-notes--migration-path file new old)))
        (user-error "Save or close the modified note first: %s" file))))
  (when (and (fboundp 'imoogi-org--agenda-storage-buffer-modified-p)
             (imoogi-org--agenda-storage-buffer-modified-p))
    (user-error "Save or close the modified Org agenda file list first")))

(defun imoogi-project-notes--migration-existing-p (file)
  (or (file-exists-p file) (file-symlink-p file)))

(defun imoogi-project-notes--migrate-one (old new record save)
  "Complete one verified migration and checkpoint RECORD with SAVE."
  (let* ((parent (file-name-directory new))
         (backup (imoogi-project-notes--migration-backup-path old))
         (phase (alist-get 'phase record)))
    (imoogi-project-notes--migration-check-buffers old new)
    (unless phase
      (when (or (imoogi-project-notes--migration-existing-p new)
                (imoogi-project-notes--migration-existing-p backup))
        (user-error "Existing migration destination or backup for %s" old))
      (unless (imoogi-project-notes--migration-id old)
        (user-error "Not a local note directory: %s" old))
      (make-directory parent t)
      (let ((digest (imoogi-project-notes--migration-digest old))
            (stage (make-temp-file (expand-file-name ".imoogi-copy-" parent) t))
            (copy-directory-create-symlink t)
            rewritten published)
        (unwind-protect
            (progn
              (copy-directory old (file-name-as-directory stage) t nil t)
              (unless (equal digest (imoogi-project-notes--migration-digest stage))
                (error "Note copy verification failed for %s" old))
              (setq rewritten (imoogi-project-notes--migration-central-links old new stage))
              (setq record (copy-tree `((source . ,old) (destination . ,new)
                                        (phase . "verified") (digest . ,digest)
                                        (destination_digest . ,(if rewritten
                                                                   (imoogi-project-notes--migration-digest stage)
                                                                 digest))
                                        (rewritten . ,(vconcat rewritten))
                                        (original_hashes . ,(vconcat
                                                             (mapcar (lambda (file)
                                                                       (vector file (imoogi-project-notes--migration-file-hash
                                                                                     (expand-file-name file old))))
                                                                     rewritten)))
                                        (original . ,(imoogi-project-notes--migration-id old))
                                        (stage . ,stage)
                                        (copy . ,(imoogi-project-notes--migration-id stage)))))
              (funcall save record)
              (setq published t phase "verified"))
          (unless published (delete-directory stage t)))))
    (when (equal phase "verified")
      (unless (imoogi-project-notes--migration-existing-p new)
        (let ((stage (alist-get 'stage record)))
          (unless (and (stringp stage) (equal parent (file-name-directory stage))
                       (string-prefix-p ".imoogi-copy-" (file-name-nondirectory stage))
                       (equal (alist-get 'copy record) (imoogi-project-notes--migration-id stage)))
            (user-error "Staged copy is unavailable for %s" new))
          (rename-file stage new)))
      (unless (and (imoogi-project-notes--migration-dest-matches-p record new)
                   (imoogi-project-notes--migration-source-matches-p record old))
        (user-error "Source or destination changed since verification: %s" old))
      (imoogi-project-notes--migrate-mappings old new (append (alist-get 'rewritten record) nil))
      (setf (alist-get 'phase record) "mapped")
      (funcall save record)
      (setq phase "mapped"))
    (when (equal phase "mapped")
      (unless (imoogi-project-notes--migration-dest-matches-p record new)
        (user-error "Destination changed before source retirement: %s" new))
      (when (imoogi-project-notes--migration-existing-p old)
        (unless (imoogi-project-notes--migration-source-matches-p record old)
          (user-error "Source changed before retirement: %s" old))
        (rename-file old backup))
      (unless (imoogi-project-notes--migration-source-matches-p record backup)
        (user-error "Retired source changed, preserving it: %s" backup))
      (setf (alist-get 'phase record) "cleanup")
      (funcall save record)
      (setq phase "cleanup"))
    (when (equal phase "cleanup")
      (unless (imoogi-project-notes--migration-dest-matches-p record new)
        (user-error "Destination changed before cleanup: %s" new))
      (when (imoogi-project-notes--migration-existing-p backup)
        (unless (equal (alist-get 'original record) (imoogi-project-notes--migration-id backup))
          (user-error "Retired source was replaced: %s" backup))
        (unless (equal (alist-get 'digest record) (imoogi-project-notes--migration-digest backup))
          ;; A previous cleanup may have removed only part of the retired
          ;; tree.  Delete surviving entries only if each still matches its
          ;; verified original, including the pre-rebase central links.
          (let ((expected (make-hash-table :test #'equal)))
            (dolist (item (imoogi-project-notes--migration-manifest new))
              (puthash (car item) item expected))
            (seq-doseq (item (alist-get 'original_hashes record))
              (puthash (elt item 0) (list (elt item 0) 'file (elt item 1)) expected))
            (dolist (item (imoogi-project-notes--migration-manifest backup))
              (unless (equal item (gethash (car item) expected))
                (user-error "Retired file changed; preserving %s" (expand-file-name (car item) backup))))))
        (delete-directory backup t))
      (setf (alist-get 'phase record) "done")
      (funcall save record))))

;;;###autoload
(defun imoogi-project-notes-migrate (&optional apply)
  "List legacy local note directories.  With APPLY, migrate and update mappings."
  (interactive "P")
  (let* ((old (file-name-as-directory (file-truename (expand-file-name "~/project-notes/"))))
         (new (file-name-as-directory (file-truename (imoogi-project-notes-root))))
         (journal (locate-user-emacs-file ".cache/project-notes-migration-v1.json"))
         (json-object-type 'alist) (json-array-type 'list) (json-key-type 'symbol)
         (run
          (lambda ()
            (let* ((data (when (file-exists-p journal) (json-read-file journal)))
                   (records (alist-get 'folders data))
                   (names (when (file-directory-p old)
                            (cl-loop for path in (directory-files old t directory-files-no-dot-files-regexp)
                                     when (and (file-directory-p path)
                                               (not (cl-find path records
                                                             :key (lambda (r)
                                                                    (imoogi-project-notes--migration-backup-path
                                                                     (alist-get 'source r)))
                                                             :test #'equal)))
                                     collect (file-name-nondirectory path))))
                   results)
              (when (and data (not (equal 1 (alist-get 'version data))))
                (user-error "Unsupported migration journal: %s" journal))
              (dolist (record records)
                (when (equal (file-name-directory (alist-get 'source record)) old)
                  (cl-pushnew (file-name-nondirectory (alist-get 'source record)) names :test #'equal)))
              (dolist (name (sort names #'string-lessp))
                (let* ((source (expand-file-name name old))
                       (dest (expand-file-name name new))
                       (record (cl-find source records :key (lambda (r) (alist-get 'source r)) :test #'equal))
                       (phase (alist-get 'phase record))
                       (status (cond
                                ((and record (not (equal dest (alist-get 'destination record)))) "conflict")
                                ((equal phase "done")
                                 (if (or (imoogi-project-notes--migration-existing-p source)
                                         (not (equal (alist-get 'copy record)
                                                     (imoogi-project-notes--migration-id dest))))
                                     "conflict" "done"))
                                ((and phase (member phase '("verified" "mapped" "cleanup"))) "resume")
                                ((or phase (file-symlink-p source)
                                     (imoogi-project-notes--migration-existing-p dest)) "conflict")
                                (t "ready"))))
                  (when (and apply (not (equal status "done")))
                    (when (equal status "conflict")
                      (user-error "Migration conflict: %s -> %s" source dest))
                    (imoogi-project-notes--migrate-one
                     source dest record
                     (lambda (updated)
                       (setq records (cons updated (delq record records)) record updated)
                       (imoogi-project-notes--migration-write-json
                        journal `((version . 1) (folders . ,(vconcat records))))))
                    (setq status "done"))
                  (when (and apply (equal status "done"))
                    (imoogi-project-notes--migration-repair-missing-files dest)
                    (when (equal phase "done")
                      (imoogi-project-notes--migration-treemacs source dest)))
                  (push `((source . ,source) (destination . ,dest) (status . ,status)) results)))
              (nreverse results)))))
    (when (or (string-prefix-p old new) (string-prefix-p new old))
      (user-error "Overlapping source and destination: %s, %s" old new))
    (if apply
        (imoogi-project-notes--with-file-lock
         journal "Migration is already running" run)
      (funcall run))))

(provide 'imoogi-project-notes-migration)
;;; project-notes-migration.el ends here
