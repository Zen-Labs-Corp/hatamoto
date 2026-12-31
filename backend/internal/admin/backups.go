package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
)

// backupsRel is Settings > Backups & recovery > Backups, relative to the admin prefix.
const backupsRel = "/settings/backups"

// Backup states and kinds as the page sees them. They mirror the engine's
// values; the admin does not import the engine, so the server adapter maps.
const (
	BackupRunning = "running"
	BackupOK      = "ok"
	BackupFailed  = "failed"

	BackupManual    = "manual"
	BackupPreUpdate = "pre_update"
	BackupScheduled = "scheduled"
	// BackupPreRestore is the backup taken just before a restore.
	BackupPreRestore = "pre_restore"
)

var (
	// ErrBackupRunning is returned by Start when a backup is already running.
	ErrBackupRunning = errors.New("a backup is already running")
	// ErrRetentionPrune is wrapped by SaveRetention when the new counts were
	// saved but removing the surplus backups failed.
	ErrRetentionPrune = errors.New("backups beyond the new counts could not be removed")
	// ErrRetentionDeferred is returned by SaveRetention when the counts were
	// saved but a backup is running, so nothing was deleted yet.
	ErrRetentionDeferred = errors.New("a backup is running, older backups were not deleted yet")
	// ErrBackupNotFound is returned for an id that is not a backup.
	ErrBackupNotFound = errors.New("backup not found")
)

// BackupInfo is one backup as the page shows it.
type BackupInfo struct {
	ID           string
	Kind         string // BackupManual, BackupPreUpdate or BackupScheduled
	Target       string // the version a pre-update backup was taken for
	State        string // BackupRunning, BackupOK or BackupFailed
	Percent      int
	Error        string
	Created      time.Time
	Size         int64
	Parts        []string // archive members, e.g. core.dump, content.tar.gz
	Plugins      []string
	MediaMissing int    // referenced media files that were not on disk
	Offsite      string // OffsiteUploaded, OffsiteFailed or "" (not copied)
	OffsiteError string
	// OffsiteEncrypted is true when the off-site copy is an encrypted .tar.age.
	OffsiteEncrypted bool
}

// BackupsState is everything the page needs in one read.
type BackupsState struct {
	Rows          []BackupInfo // newest first
	Running       bool
	FreeBytes     uint64 // free space where backups are written; 0 when unknown
	KeepManual    int
	KeepPreUpdate int
	KeepScheduled int // 0 when the page should not mention scheduled backups
}

// BackupFile is a backup to download. Encrypt is nil for a plain download;
// otherwise the handler writes the archive through it and the client gets
// <id>.tar.age.
type BackupFile struct {
	Info    BackupInfo
	Body    io.ReadSeekCloser
	Encrypt func(w io.Writer) (io.WriteCloser, error)
}

// ErrBackupKeyUnreadable is returned by Open when backup encryption is on but
// its key cannot be read.
var ErrBackupKeyUnreadable = errors.New("backup encryption key unreadable")

// BackupsService is the backup engine as the admin uses it. The server
// adapter implements it; Start never runs the backup on the request context.
type BackupsService interface {
	List(ctx context.Context) (BackupsState, error)
	// Start begins a manual backup in the background and returns its id.
	// It returns ErrBackupRunning when one is already running.
	Start(ctx context.Context, actor string) (string, error)
	// Open returns the archive for download. The caller closes Body. It
	// returns ErrBackupKeyUnreadable when encryption is on but its key cannot
	// be read; a plain archive is never returned in that case.
	Open(ctx context.Context, id string) (BackupFile, error)
	// Delete removes a finished backup; ErrBackupNotFound for an unknown id.
	Delete(ctx context.Context, id string) error
}

// keepingLine says how many backups of each kind stay on disk.
func keepingLine(st BackupsState) string {
	if st.KeepScheduled < 1 {
		return fmt.Sprintf("Keeping the last %d manual and %d pre-update backups.", st.KeepManual, st.KeepPreUpdate)
	}
	return fmt.Sprintf("Keeping the last %d manual, %d pre-update and %d scheduled backups.", st.KeepManual, st.KeepPreUpdate, st.KeepScheduled)
}

type backupsData struct {
	Zone     string
	Keeping  string
	FreeDisk string
	Table    ui.Table
	Running  bool
	Progress ui.Progress // the running backup, shown while Running
	PollURL  string
	Offsite  *offsiteData   // nil when off-site backups are not wired
	Key      *backupKeyData // nil when backup encryption is not wired
	// Overflow is the header's more menu: the Backups to keep link, only when
	// the engine can change the counts.
	Overflow []ui.Action
	// RestoreNote is why this site cannot restore from the admin; empty when it can.
	RestoreNote string
	// Restore is the active restore or one that finished in the last day.
	Restore *restoreStatusData
}

// validBackupID is the shape of a backup id (a UTC time and the kind). Every
// id from a URL passes it before the service sees it.
var validBackupID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-(manual|pre_update|scheduled|pre_restore)$`).MatchString

// SetBackups hands the admin the backup service once the engine is known: the
// server mounts the admin before it exists. Call it before serving starts.
func (a *Admin) SetBackups(svc BackupsService) { a.deps.Backups = svc }

func (a *Admin) mountBackupsSettings(owner *httpx.Group) {
	owner.HandleFunc("GET /settings/backups", a.handleBackups)
	owner.HandleFunc("POST /settings/backups", a.handleBackupStart)
	owner.HandleFunc("GET /settings/backups/{id}/download", a.handleBackupDownload)
	owner.HandleFunc("GET /settings/backups/{id}/delete", a.handleBackupDeleteConfirm)
	owner.HandleFunc("POST /settings/backups/{id}/delete", a.handleBackupDelete)
	owner.HandleFunc("GET /settings/backups/{id}/restore", a.handleBackupRestorePage)
	owner.Group("", a.RequireSudo).HandleFunc("POST /settings/backups/{id}/restore", a.handleBackupRestore)
	owner.HandleFunc("GET /settings/backups/retention", a.handleRetentionPage)
	owner.HandleFunc("POST /settings/backups/retention", a.handleRetentionSave)
	a.mountOffsite(owner)
	a.mountBackupKey(owner)
}

func (a *Admin) handleBackupStart(w http.ResponseWriter, r *http.Request) {
	if a.deps.Backups == nil {
		a.unavailable(w, r, "Backups")
		return
	}
	actor := ""
	if u := userFrom(r.Context()); u != nil {
		actor = u.Email
	}
	id, err := a.deps.Backups.Start(r.Context(), actor)
	switch {
	case errors.Is(err, ErrBackupRunning):
		a.SetFlash(w, r, "warning", "A backup is already running.")
	case err != nil:
		a.logger().Error("backup start", "err", err)
		a.SetFlash(w, r, "error", "The backup could not be started: "+fullStop(err.Error()))
	default:
		a.audit(r, "backups.create", id, map[string]any{"id": id, "kind": BackupManual})
		a.SetFlash(w, r, "info", "Backup started. This page shows its progress.")
	}
	http.Redirect(w, r, a.adminPath+backupsRel, http.StatusSeeOther)
}

// handleBackupDownload streams the archive. It only reads, so a GET is safe;
// the id is validated before it reaches the service.
func (a *Admin) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.deps.Backups == nil {
		a.unavailable(w, r, "Backups")
		return
	}
	if !validBackupID(id) {
		a.backupNotFound(w, r)
		return
	}
	f, err := a.deps.Backups.Open(r.Context(), id)
	if errors.Is(err, ErrBackupNotFound) {
		a.backupNotFound(w, r)
		return
	}
	if errors.Is(err, ErrBackupKeyUnreadable) {
		a.Error(w, r, http.StatusInternalServerError, "Backup encryption key unreadable",
			"Backup encryption is on but its key cannot be read. Set the key again under Backup encryption. Nothing was downloaded.")
		return
	}
	if err != nil {
		a.logger().Error("backup open", "err", err, "id", id)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The backup could not be opened.")
		return
	}
	defer f.Body.Close()
	enc := f.Encrypt != nil
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if enc {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", `attachment; filename="`+id+`.tar.age"`)
		if r.Method == http.MethodHead {
			// A probe: no encryption pass and no download audit.
			return
		}
	}
	a.audit(r, "backups.download", id, map[string]any{"id": id, "kind": f.Info.Kind, "encrypted": enc})
	// A backup can take longer to send than the server's write timeout.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		a.logger().Warn("backup download: clear write deadline", "err", err, "id", id)
	}
	if !enc {
		h.Set("Content-Type", "application/x-tar")
		h.Set("Content-Disposition", `attachment; filename="`+id+`.tar"`)
		http.ServeContent(w, r, id+".tar", f.Info.Created, f.Body)
		return
	}
	// Encrypted on the fly: the ciphertext differs on every run, so Range and
	// resume cannot work and no Content-Length is sent. A cut stream must not
	// look finished, so an error after the first byte aborts the connection.
	wc, err := f.Encrypt(w)
	if err != nil {
		a.logger().Error("backup download: start encryption", "err", err, "id", id)
		h.Del("Content-Disposition") // nothing was written: the error page is not a download
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The backup could not be encrypted.")
		return
	}
	if _, err := io.Copy(wc, f.Body); err != nil {
		a.logger().Error("backup download: stream", "err", err, "id", id)
		panic(http.ErrAbortHandler)
	}
	if err := wc.Close(); err != nil {
		a.logger().Error("backup download: finish", "err", err, "id", id)
		panic(http.ErrAbortHandler)
	}
}

func (a *Admin) backupNotFound(w http.ResponseWriter, r *http.Request) {
	a.Error(w, r, http.StatusNotFound, "Not found", "That backup does not exist.")
}

// backupFor finds the listed backup behind the id in the URL, answering the
// request itself (404, or a flash for a running one) when there is none.
func (a *Admin) backupFor(w http.ResponseWriter, r *http.Request) (BackupInfo, bool) {
	id := r.PathValue("id")
	if a.deps.Backups == nil {
		a.unavailable(w, r, "Backups")
		return BackupInfo{}, false
	}
	if !validBackupID(id) {
		a.backupNotFound(w, r)
		return BackupInfo{}, false
	}
	st, err := a.deps.Backups.List(r.Context())
	if err != nil {
		a.logger().Error("backups list", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The backups could not be listed.")
		return BackupInfo{}, false
	}
	for _, b := range st.Rows {
		if b.ID != id {
			continue
		}
		if b.State == BackupRunning {
			a.SetFlash(w, r, "warning", "A running backup cannot be deleted. Delete it when it has finished.")
			http.Redirect(w, r, a.adminPath+backupsRel, http.StatusSeeOther)
			return BackupInfo{}, false
		}
		return b, true
	}
	a.backupNotFound(w, r)
	return BackupInfo{}, false
}

func (a *Admin) handleBackupDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	b, ok := a.backupFor(w, r)
	if !ok {
		return
	}
	a.renderConfirm(w, r, confirmData{
		Title: "Delete this backup?", Label: "Delete backup", Danger: true,
		Message: backupKind(b) + " from " + fmtDateTime(b.Created.In(a.siteLocation(r.Context()))) + " is removed from the server and cannot be recovered.",
		Post:    a.adminPath + backupsRel + "/" + b.ID + "/delete", Back: a.adminPath + backupsRel,
	})
}

func (a *Admin) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.deps.Backups == nil {
		a.unavailable(w, r, "Backups")
		return
	}
	if !validBackupID(id) {
		a.backupNotFound(w, r)
		return
	}
	err := a.deps.Backups.Delete(r.Context(), id)
	switch {
	case errors.Is(err, ErrBackupNotFound):
		a.backupNotFound(w, r)
		return
	case errors.Is(err, ErrBackupRunning):
		a.SetFlash(w, r, "warning", "A running backup cannot be deleted. Delete it when it has finished.")
	case err != nil:
		a.logger().Error("backup delete", "err", err, "id", id)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The backup could not be deleted.")
		return
	default:
		a.audit(r, "backups.delete", id, map[string]any{"id": id})
		a.SetFlash(w, r, "success", "Backup deleted.")
	}
	http.Redirect(w, r, a.adminPath+backupsRel, http.StatusSeeOther)
}

func (a *Admin) handleBackups(w http.ResponseWriter, r *http.Request) {
	if a.deps.Backups == nil {
		a.unavailable(w, r, "Backups")
		return
	}
	st, err := a.deps.Backups.List(r.Context())
	if err != nil {
		a.logger().Error("backups list", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The backups could not be listed.")
		return
	}
	// A poll that finds the page in another state moves the whole page on.
	if poll := r.URL.Query().Get("poll"); poll != "" && IsHTMX(r) && poll != backupPollState(st) {
		Redirect(w, r, a.adminPath+backupsRel)
		return
	}
	of, ok := a.offsiteCardOrError(w, r)
	if !ok {
		return
	}
	a.renderBackups(w, r, http.StatusOK, st, of)
}

func backupPollState(st BackupsState) string {
	if st.Running {
		return "running"
	}
	return "idle"
}

// offsiteCardOrError builds the off-site card from the stored settings, or
// answers the request itself when they cannot be read.
func (a *Admin) offsiteCardOrError(w http.ResponseWriter, r *http.Request) (*offsiteData, bool) {
	if a.deps.Offsite == nil {
		return nil, true
	}
	v, err := a.deps.Offsite.View(r.Context())
	if err != nil {
		a.logger().Error("offsite settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The off-site settings could not be loaded.")
		return nil, false
	}
	return a.offsiteCard(a.siteLocation(r.Context()), v, nil, nil, "", ""), true
}

func (a *Admin) renderBackups(w http.ResponseWriter, r *http.Request, status int, st BackupsState, of *offsiteData) {
	a.renderBackupsKey(w, r, status, st, of, a.backupKeyCard(r, st, nil))
}

// renderBackupsKey is renderBackups with the Backup encryption card as given,
// for the re-render of a refused key form.
func (a *Admin) renderBackupsKey(w http.ResponseWriter, r *http.Request, status int, st BackupsState, of *offsiteData, key *backupKeyData) {
	loc := a.siteLocation(r.Context())
	restoreOK, restoreNote := a.restoreAvailable(r.Context())
	d := backupsData{
		RestoreNote: restoreNote,
		Restore:     a.restoreStatus(r.Context(), loc),
		Zone:        loc.String(),
		Keeping:     keepingLine(st),
		Table:       a.backupsTable(st.Rows, loc, key != nil && key.Mode != BackupKeyOff, restoreOK),
		Offsite:     of,
		Key:         key,
	}
	if a.retentionService() != nil {
		d.Overflow = []ui.Action{{Label: "Backups to keep", Hint: "How many of each kind stay", Href: a.adminPath + backupsRel + "/retention"}}
	}
	if st.FreeBytes > 0 {
		d.FreeDisk = "Free disk: " + backupSize(int64(st.FreeBytes)) + "."
	}
	if st.Running {
		d.Running, d.PollURL = true, a.adminPath+backupsRel+"?poll=running"
		for _, b := range st.Rows {
			if b.State == BackupRunning {
				d.Progress = ui.Progress{Label: "Backup progress", Value: fmt.Sprintf("%d%%", b.Percent), Pct: float64(b.Percent)}
			}
		}
	}
	v := a.NewView(w, r, "Backups")
	if d.Running {
		v.Refresh = pollSeconds
	}
	v.Section, v.Tab = "backups-recovery", "backups"
	v.Width = "wide"
	v.Data = d
	a.Render(w, r, status, "settings/backups", v)
}

// backupSize is a byte count in the largest whole unit, one decimal under 10.
func backupSize(n int64) string {
	units := []string{"bytes", "KB", "MB", "GB", "TB"}
	f, i := float64(n), 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%d bytes", n)
	case f < 10:
		return fmt.Sprintf("%.1f %s", f, units[i])
	}
	return fmt.Sprintf("%.0f %s", f, units[i])
}

func backupKind(b BackupInfo) string {
	if b.Kind == BackupScheduled {
		return "Scheduled"
	}
	if b.Kind == BackupPreRestore {
		return "Before a restore"
	}
	if b.Kind == BackupPreUpdate {
		if b.Target != "" {
			return "Before update to " + b.Target
		}
		return "Before an update"
	}
	return "Manual"
}

// backupContains lists what the archive holds, in the owner's words.
func backupContains(b BackupInfo) string {
	var out []string
	has := map[string]bool{}
	for _, p := range b.Parts {
		has[p] = true
	}
	if has["core.dump"] {
		out = append(out, "Database")
	}
	if has["content.tar.gz"] {
		out = append(out, "Pages", "Media")
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ", ")
}

// backupPluginCount is the second line of the Contains cell: how many plugins
// the backup holds, "" for none. The names stay in the sidecar; listing them
// would make the unwrapped column wider than the page.
func backupPluginCount(b BackupInfo) string {
	switch len(b.Plugins) {
	case 0:
		return ""
	case 1:
		return "1 plugin"
	}
	return fmt.Sprintf("%d plugins", len(b.Plugins))
}

// backupSub is the note under the kind (the one wrapping column, so a long
// reason never widens the table): the error of a failed backup, a failed
// off-site copy, or the media gap of one that finished without every file.
func backupSub(b BackupInfo) string {
	switch {
	case b.State == BackupOK && b.Offsite == OffsiteFailed:
		note := "Off-site copy failed"
		if e := strings.TrimSpace(b.OffsiteError); e != "" {
			note += ": " + e
		}
		return note
	case b.State == BackupOK && b.MediaMissing > 0:
		return fmt.Sprintf("%d media files missing", b.MediaMissing)
	}
	return strings.TrimSpace(b.Error)
}

func backupBadge(b BackupInfo) ui.Badge {
	switch b.State {
	case BackupOK:
		return ui.Badge{Label: "OK", Kind: "success"}
	case BackupRunning:
		return ui.Badge{Label: fmt.Sprintf("Running %d%%", b.Percent), Kind: "info"}
	}
	return ui.Badge{Label: "Failed", Kind: "danger"}
}

// backupsTable is the list; encrypted says downloads come as .tar.age and
// restore says finished backups get a Restore action.
func (a *Admin) backupsTable(rows []BackupInfo, loc *time.Location, encrypted, restore bool) ui.Table {
	t := ui.Table{
		ID: "backups", Caption: "Backups", BaseURL: a.adminPath + backupsRel,
		Columns: []ui.Col{
			{Key: "date", Label: "Date"}, {Key: "kind", Label: "Kind", Role: "title"},
			{Key: "contains", Label: "Contains", WideOnly: true}, {Key: "size", Label: "Size", Role: "num"},
			{Key: "offsite", Label: "Off-site"}, {Key: "status", Label: "Status"},
		},
		Empty: ui.Empty{Icon: "database", Title: "No backups yet.", Body: "Back up now takes one."},
	}
	for _, b := range rows {
		badge := backupBadge(b)
		size := "-"
		if b.State == BackupOK {
			size = backupSize(b.Size)
		}
		row := ui.Row{ID: b.ID, Label: backupKind(b) + " " + fmtDateTime(b.Created.In(loc)), Cells: []ui.Cell{
			{Text: fmtDateTime(b.Created.In(loc)), Nowrap: true},
			{Text: backupKind(b), Sub: backupSub(b)},
			{Text: backupContains(b), Sub: backupPluginCount(b)},
			{Text: size, Nowrap: true},
			backupOffsiteCell(b),
			{Badge: &badge},
		}}
		if b.State == BackupOK {
			label := "Download"
			if encrypted {
				label = "Download .tar.age"
			}
			row.Actions = append(row.Actions, ui.Action{Label: label, Href: a.adminPath + backupsRel + "/" + b.ID + "/download"})
		}
		if b.State == BackupOK && restore {
			row.Actions = append(row.Actions, ui.Action{Label: "Restore...", Href: a.adminPath + backupsRel + "/" + b.ID + "/restore"})
		}
		if b.State != BackupRunning {
			row.Actions = append(row.Actions, ui.Action{Label: "Delete", Href: a.adminPath + backupsRel + "/" + b.ID + "/delete", Post: a.adminPath + backupsRel + "/" + b.ID + "/delete",
				ConfirmLabel: "Delete backup", Danger: true, Confirm: "Delete " + backupKind(b) + " backup? The archive is removed and cannot be recovered."})
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// backupOffsiteCell says whether the backup was copied off the server.
func backupOffsiteCell(b BackupInfo) ui.Cell {
	switch b.Offsite {
	case OffsiteUploaded:
		return ui.Cell{Badge: &ui.Badge{Label: "Uploaded", Kind: "success"}}
	case OffsiteFailed:
		return ui.Cell{Badge: &ui.Badge{Label: "Failed", Kind: "danger"}}
	}
	return ui.Cell{Text: "-"}
}
