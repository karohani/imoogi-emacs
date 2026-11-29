;;; project-notes-doctor-test.el --- data upgrade contracts -*- lexical-binding: t; -*-
(require 'cl-lib)
(require 'ert)
(load (expand-file-name "modules/project/lib/project-notes-doctor.el" imoogi-emacs-dir) nil t)

(defmacro imoogi-doctor-test--home (&rest body)
  (declare (indent 0) (debug t))
  `(let* ((home (make-temp-file "imoogi-doctor-" t))
          (user-emacs-directory (expand-file-name ".emacs.d/" home))
          (state (expand-file-name "imoogi/data-version.json" user-emacs-directory)))
     (unwind-protect (progn ,@body) (delete-directory home t))))

(ert-deftest imoogi-doctor-dry-run-observes-without-writing ()
  (imoogi-doctor-test--home
    (cl-letf (((symbol-function 'imoogi-project-notes-migrate)
               (lambda (apply) (should-not apply) '(((status . "ready"))))))
      (let* ((report (imoogi-project-notes-doctor t))
             (step (aref (alist-get 'steps report) 0)))
        (should (equal "ready" (alist-get 'status step)))
        (should (= 0 (alist-get 'current_version report)))
        (should-not (file-exists-p user-emacs-directory))))))

(ert-deftest imoogi-doctor-upgrades-and-resumes-one-version-at-a-time ()
  (imoogi-doctor-test--home
    (let* ((a nil) (b nil) (c nil) (fail t) calls
           (classify (lambda (value) (if value "done" "ready")))
           (imoogi-doctor--steps
            (list (list 0 1 "one" (lambda () a) classify
                        (lambda () (push 1 calls) (setq a t)))
                  (list 1 2 "two" (lambda () b) classify
                        (lambda () (push 2 calls) (when fail (error "interrupted")) (setq b t)))
                  (list 2 3 "three" (lambda () c) classify
                        (lambda () (push 3 calls) (setq c t))))))
      (should-error (imoogi-project-notes-doctor nil))
      (should (= 1 (imoogi-doctor--read-version state)))
      (setq fail nil)
      (should (= 3 (alist-get 'current_version (imoogi-project-notes-doctor nil))))
      (should (equal '(1 2 2 3) (reverse calls)))
      (should (equal [] (alist-get 'steps (imoogi-project-notes-doctor nil))))
      (should (equal '(1 2 2 3) (reverse calls))))))

(ert-deftest imoogi-doctor-rejects-unverified-step-and-conflicts ()
  (imoogi-doctor-test--home
    (dolist (status '("ready" "conflict"))
      (let (applied)
        (cl-letf (((symbol-function 'imoogi-project-notes-migrate)
                   (lambda (apply) (when apply (setq applied t)) (list (list (cons 'status status))))))
          (should-error (imoogi-project-notes-doctor nil))
          (should (eq applied (equal status "ready")))
          (should-not (file-exists-p state)))))))

(ert-deftest imoogi-doctor-preexisting-complete-migration-needs-only-checkpoint ()
  (imoogi-doctor-test--home
    (cl-letf (((symbol-function 'imoogi-project-notes-migrate)
               (lambda (apply) (should-not apply) '(((status . "done"))))))
      (should (= 1 (alist-get 'current_version (imoogi-project-notes-doctor nil))))
      (should (= 1 (imoogi-doctor--read-version state))))))

(ert-deftest imoogi-doctor-rejects-bad-state-and-gaps ()
  (imoogi-doctor-test--home
    (make-directory (file-name-directory state) t)
    (dolist (invalid '("{" "{}" "null" "{\"data_version\":-1}" "{\"data_version\":2}" "{\"data_version\":\"0\"}"))
      (with-temp-file state (insert invalid))
      (should-error (imoogi-project-notes-doctor nil))
      (should (equal invalid (with-temp-buffer (insert-file-contents state) (buffer-string)))))
    (let ((imoogi-doctor--steps '((0 2 "gap" ignore ignore ignore))))
      (should-error (imoogi-doctor--plan 0 imoogi-doctor--steps)))))

(ert-deftest imoogi-doctor-lock-survives-reentrant-call ()
  (imoogi-doctor-test--home
    (let ((create-lockfiles nil) seen)
      (cl-letf (((symbol-function 'imoogi-project-notes-migrate)
                 (lambda (_)
                   (should (eq t (file-locked-p state)))
                   (should-error (imoogi-project-notes-doctor nil) :type 'user-error)
                   (setq seen t)
                   nil)))
        (imoogi-project-notes-doctor nil)
        (should seen)
        (should-not (file-locked-p state))))))

(ert-deftest imoogi-doctor-plans-dependent-steps-without-premature-observation ()
  (imoogi-doctor-test--home
    (let* ((imoogi-doctor--steps
            (list (list 0 1 "one" #'ignore (lambda (_) "ready") #'ignore)
                  (list 1 2 "two" (lambda () (ert-fail "too early")) #'ignore #'ignore)))
           (steps (alist-get 'steps (imoogi-project-notes-doctor t))))
      (should (equal '(1 2) (mapcar (lambda (step) (alist-get 'to_version step)) steps)))
      (should (equal '("ready" "pending") (mapcar (lambda (step) (alist-get 'status step)) steps)))
      (should-not (file-exists-p state)))))
