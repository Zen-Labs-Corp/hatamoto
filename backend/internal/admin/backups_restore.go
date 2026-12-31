package admin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"hatamoto.dev/core/internal/admin/ui"
)

// Restore phases as the status callout sees them. They mirror the
// supervisor's job phases; the admin does not import the supervisor.
const (
	restoreBackingUp = "backup"
	restoreDone      = "done"
	restoreRolled    = "rolled_back"
	restoreFailed    = "failed"
)

// restoreRecent is how long a finished restore stays on the backups page.
const restoreRecent = 24 * time.Hour

// RestoreStatus is the current or last restore.
type RestoreStatus struct {
	// Backup is the id of the backup being restored; PreRestore the id of the
	// backup taken first, empty until it exists.
	Backup, PreRestore string
	// Phase is the job phase; Error is the reason of a failed or rolled back restore.
	Phase, Error string
	// RequestedAt is when the owner asked; FinishedAt is zero while it runs.
	RequestedAt, FinishedAt time.Time
}

// BackupRestoreService restores a backup over the running site.
type BackupRestoreService interface {
	// Available says whether this site can restore from the admin at all; reason is the sentence shown when not.
	Available(ctx context.Context) (ok bool, reason string)
	// Check says whether backup id can be restored now; reason is shown when not.
	Check(ctx context.Context, id string) (ok bool, reason string)
	// Start takes a pre_restore backup and hands the restore to the supervisor in the background.
	Start(ctx context.Context, id, actor string) error
	// Status is the current or last restore; ok false when there was none.
	Status(ctx context.Context) (RestoreStatus, bool)
}

// SetBackupRestore hands the admin the restore service once the engine is
// known. Call it before serving starts.
func (a *Admin) SetBackupRestore(svc BackupRestoreService) { a.deps.BackupRestore = svc }

// restoreStatusData is the status callout on the backups page.
type restoreStatusData struct {
	Kind, Text string
	Active     bool
}

// restoreAvailable says whether the Restore action shows, and the one-line
// reason when the service is wired but the site cannot restore.
func (a *Admin) restoreAvailable(ctx context.Context) (bool, string) {
	if a.deps.BackupRestore == nil {
		return false, ""
	}
	return a.deps.BackupRestore.Available(ctx)
}

// restoreStatus is the callout for an active restore or one that finished in
// the last day; nil otherwise.
func (a *Admin) restoreStatus(ctx context.Context, loc *time.Location) *restoreStatusData {
	if a.deps.BackupRestore == nil {
		return nil
	}
	st, ok := a.deps.BackupRestore.Status(ctx)
	if !ok {
		return nil
	}
	if !st.FinishedAt.IsZero() && time.Since(st.FinishedAt) > restoreRecent {
		return nil
	}
	when := "that backup"
	if t, err := time.Parse("20060102T150405Z", firstN(st.Backup, 16)); err == nil {
		when = "the backup from " + fmtDateTime(t.In(loc))
	}
	switch st.Phase {
	case restoreDone:
		return &restoreStatusData{Kind: "success", Text: "Restored " + when + ". Off-site copies are paused after a restore; switch them on again under Off-site."}
	case restoreRolled:
		return &restoreStatusData{Kind: "warning", Text: "The restore of " + when + " did not pass the health checks, so the site went back to how it was." + errorTail(st.Error)}
	case restoreFailed:
		return &restoreStatusData{Kind: "error", Text: "The restore of " + when + " failed. The site was not changed." + errorTail(st.Error)}
	case restoreBackingUp:
		return &restoreStatusData{Kind: "info", Active: true, Text: "Restoring " + when + ". A fresh backup is being taken first."}
	}
	return &restoreStatusData{Kind: "info", Active: true, Text: "Restoring " + when + ". The site is unavailable for a short time."}
}

// firstN is the first n bytes of s, or all of it when shorter.
func firstN(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[:n]
}

// errorTail is a sentence naming the reason, or "" when there is none.
func errorTail(e string) string {
	if e == "" {
		return ""
	}
	return " " + fullStop("Reason: "+e)
}

// restoreDanger is the typed confirm of the restore page; the owner types the site name.
func (a *Admin) restoreDanger(r *http.Request, id string) ui.DangerConfirm {
	return ui.DangerConfirm{
		ID:     "dc-restore-backup",
		Title:  "Restore backup",
		Phrase: a.siteName(r.Context()),
		Prompt: "To restore this backup, type the site name below.",
		Action: a.adminPath + backupsRel + "/" + id + "/restore",
		Back:   a.adminPath + backupsRel,
		Label:  "Restore",
		CSRF:   csrfToken(r.Context()),
		Body: []ui.DangerText{
			{Parts: []ui.DangerPart{{Text: "Takes a fresh backup first, then restores this one."}}},
			{Parts: []ui.DangerPart{{Text: "The site is unavailable for a short time and comes back only when health checks pass; otherwise it returns to the state before."}}},
			{Parts: []ui.DangerPart{{Text: "Changes made after the fresh backup starts are not kept."}}},
		},
	}
}

// backupRestorePageData is the restore page: the typed confirm, or the reason there is none.
type backupRestorePageData struct {
	Danger  *ui.DangerConfirm
	Reason  string // why the backup cannot be restored
	SudoURL string // set when the password must be confirmed first
	Back    string
}

func (a *Admin) renderBackupRestore(w http.ResponseWriter, r *http.Request, status int, d backupRestorePageData) {
	v := a.NewView(w, r, "Restore backup")
	v.Section, v.Tab = "backups-recovery", "backups"
	v.Width = "compact"
	d.Back = a.adminPath + backupsRel
	v.Data = d
	a.Render(w, r, status, "settings/backups-restore", v)
}

// backupRestoreGate answers the request itself when the id is bad or the backup
// cannot be restored now (409 with the reason). It reports whether to go on.
func (a *Admin) backupRestoreGate(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if a.deps.BackupRestore == nil {
		a.unavailable(w, r, "Backups")
		return "", false
	}
	if !validBackupID(id) {
		a.backupNotFound(w, r)
		return "", false
	}
	if ok, reason := a.deps.BackupRestore.Check(r.Context(), id); !ok {
		a.renderBackupRestore(w, r, http.StatusConflict, backupRestorePageData{Reason: reason})
		return "", false
	}
	return id, true
}

func (a *Admin) handleBackupRestorePage(w http.ResponseWriter, r *http.Request) {
	id, ok := a.backupRestoreGate(w, r)
	if !ok {
		return
	}
	if sess := sessionFrom(r.Context()); sess == nil || !a.sudo.store.Active(sess.ID) {
		a.renderBackupRestore(w, r, http.StatusOK, backupRestorePageData{SudoURL: a.sudoURL(a.adminPath+backupsRel+"/"+id+"/restore", false)})
		return
	}
	dc := a.restoreDanger(r, id)
	a.renderBackupRestore(w, r, http.StatusOK, backupRestorePageData{Danger: &dc})
}

func (a *Admin) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := a.backupRestoreGate(w, r)
	if !ok {
		return
	}
	if dc, ok := CheckDangerPhrase(r, a.restoreDanger(r, id)); !ok {
		a.renderBackupRestore(w, r, http.StatusUnprocessableEntity, backupRestorePageData{Danger: &dc})
		return
	}
	actor := ""
	if u := userFrom(r.Context()); u != nil {
		actor = u.Email
	}
	switch err := a.deps.BackupRestore.Start(r.Context(), id, actor); {
	case errors.Is(err, ErrBackupRunning):
		a.SetFlash(w, r, "warning", "A backup is already running. Try again when it has finished.")
	case err != nil:
		a.logger().Error("backup restore start", "err", err, "id", id)
		a.SetFlash(w, r, "error", "The restore could not be started: "+fullStop(err.Error()))
	default:
		a.audit(r, "backups.restore", id, map[string]any{"id": id, "pre_restore": true})
		a.SetFlash(w, r, "info", "Restore started. A fresh backup is taken first; the site restarts when the restore is ready.")
	}
	http.Redirect(w, r, a.adminPath+backupsRel, http.StatusSeeOther)
}
