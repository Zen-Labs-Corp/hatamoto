package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/a11y"
)

// fakeRestore is a BackupRestoreService with configurable refusals and a record of Start calls.
type fakeRestore struct {
	availReason string // set: Available refuses with it
	checkReason string // set: Check refuses with it
	startErr    error
	starts      [][2]string // id, actor
	status      *RestoreStatus
}

func (f *fakeRestore) Available(context.Context) (bool, string) {
	return f.availReason == "", f.availReason
}
func (f *fakeRestore) Check(_ context.Context, _ string) (bool, string) {
	if f.availReason != "" {
		return false, f.availReason
	}
	return f.checkReason == "", f.checkReason
}
func (f *fakeRestore) Start(_ context.Context, id, actor string) error {
	f.starts = append(f.starts, [2]string{id, actor})
	return f.startErr
}
func (f *fakeRestore) Status(context.Context) (RestoreStatus, bool) {
	if f.status == nil {
		return RestoreStatus{}, false
	}
	return *f.status, true
}

const (
	restoreOKID     = "20261018T141900Z-pre_update"
	restorePath     = backupsPath + "/" + restoreOKID + "/restore"
	restoreSiteName = "Example Co"
)

func newBackupRestoreRig(t *testing.T, fr *fakeRestore) *backupsRig {
	t.Helper()
	f := baseBackups()
	f.state.Rows = backupRows()
	g := newBackupsRig(t, f)
	g.a.deps.Site.(*fakeSite).cfg.CompanyName = restoreSiteName
	if fr != nil {
		g.a.SetBackupRestore(fr)
	}
	return g
}

func TestBackupRestoreRoutesAreOwnerOnlyAndNeedCSRF(t *testing.T) {
	t.Parallel()

	fr := &fakeRestore{}
	g := newBackupRestoreRig(t, fr)
	if rec := g.do("GET", restorePath, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d, want 403", rec.Code)
	}
	if rec := g.do("POST", restorePath, "editor-token", url.Values{}, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d, want 403", rec.Code)
	}
	if rec := g.do("POST", restorePath, "owner-token", url.Values{}, map[string]string{"X-CSRF-Token": ""}); rec.Code != 403 {
		t.Errorf("no CSRF POST = %d, want 403", rec.Code)
	}
	for _, m := range []string{"GET", "POST"} {
		if rec := g.do(m, restorePath, "", url.Values{}, nil); rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "login") {
			t.Errorf("anonymous %s = %d %s", m, rec.Code, rec.Header().Get("Location"))
		}
	}
	if len(fr.starts) != 0 || len(g.events) != 0 {
		t.Errorf("a refused request started a restore or was audited: %v %+v", fr.starts, g.events)
	}
}

func TestBackupRestorePostNeedsSudo(t *testing.T) {
	t.Parallel()

	fr := &fakeRestore{}
	g := newBackupRestoreRig(t, fr)
	rec := g.do("POST", restorePath, "owner-token", url.Values{"confirm_phrase": {restoreSiteName}}, nil)
	if rec.Code != 303 || !strings.HasPrefix(rec.Header().Get("Location"), g.a.sudoPath()) || len(fr.starts) != 0 || len(g.events) != 0 {
		t.Fatalf("without sudo = %d %s, starts %v, audit %+v", rec.Code, rec.Header().Get("Location"), fr.starts, g.events)
	}
}

func TestBackupRestoreConfirmPageAndSudoState(t *testing.T) {
	t.Parallel()

	g := newBackupRestoreRig(t, &fakeRestore{})
	rec := g.do("GET", restorePath, "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Confirm your password to continue") || strings.Contains(body, `name="confirm_phrase"`) {
		t.Fatalf("without sudo = %d, want the password step and no form", rec.Code)
	}
	if !strings.Contains(body, g.a.sudoPath()) {
		t.Error("the password step does not link to the sudo page")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}

	grantSudo(g.ownerRig.rig)
	rec = g.do("GET", restorePath, "owner-token", nil, nil)
	body = rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("confirm = %d", rec.Code)
	}
	for _, want := range []string{"Restore backup", "type the site name below", `action="/admin/settings/backups/` + restoreOKID + `/restore"`,
		"Takes a fresh backup first, then restores this one.", "Changes made after the fresh backup starts are not kept."} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm page lacks %q", want)
		}
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/settings-backups-restore-confirm.html", normalizePage(body))
}

func TestBackupRestoreRefusals(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, avail, check, want string }{
		{"no_supervisor", "Restore needs the supervisor: this site is not running under hatamoto supervise.", "", "Restore needs the supervisor"},
		{"version", "", "This backup is from v1.4, this site runs v1.5.", "This backup is from v1.4, this site runs v1.5."},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fr := &fakeRestore{availReason: c.avail, checkReason: c.check}
			g := newBackupRestoreRig(t, fr)
			grantSudo(g.ownerRig.rig)
			rec := g.do("GET", restorePath, "owner-token", nil, nil)
			body := rec.Body.String()
			if rec.Code != 409 || !strings.Contains(body, c.want) || strings.Contains(body, `name="confirm_phrase"`) || !strings.Contains(body, "Back to backups") {
				t.Fatalf("GET = %d, want 409 with the reason and no form", rec.Code)
			}
			if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
				t.Errorf("a11y: %v", issues)
			}
			if c.name == "no_supervisor" {
				compareGolden(t, "pages/settings-backups-restore-refused.html", normalizePage(body))
			}
			rec = g.do("POST", restorePath, "owner-token", url.Values{"confirm_phrase": {restoreSiteName}}, nil)
			if rec.Code != 409 || !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("POST = %d, want 409 with the reason", rec.Code)
			}
			if len(fr.starts) != 0 || len(g.events) != 0 {
				t.Errorf("a refused restore started or was audited: %v %+v", fr.starts, g.events)
			}
		})
	}
}

func TestBackupRestorePhraseAndStart(t *testing.T) {
	t.Parallel()

	fr := &fakeRestore{}
	g := newBackupRestoreRig(t, fr)
	grantSudo(g.ownerRig.rig)
	rec := g.do("POST", restorePath, "owner-token", url.Values{"confirm_phrase": {"wrong"}}, nil)
	if rec.Code != 422 || len(fr.starts) != 0 || len(g.events) != 0 {
		t.Fatalf("wrong phrase = %d, starts %v, audit %+v", rec.Code, fr.starts, g.events)
	}
	rec = g.do("POST", restorePath, "owner-token", url.Values{"confirm_phrase": {restoreSiteName}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != backupsPath {
		t.Fatalf("restore = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(fr.starts) != 1 || fr.starts[0][0] != restoreOKID || fr.starts[0][1] == "" {
		t.Fatalf("starts = %v, want the id and the actor", fr.starts)
	}
	if len(g.events) != 1 || g.events[0].Action != "backups.restore" || g.events[0].Target != restoreOKID || g.events[0].Detail["pre_restore"] != true {
		t.Fatalf("audit = %+v", g.events)
	}
	if body := followFlashTo(g.ownerRig, backupsPath, rec); !strings.Contains(body, "Restore started.") {
		t.Error("no start notice after the redirect")
	}
}

func TestBackupRestoreInvalidAndMissingService(t *testing.T) {
	t.Parallel()

	g := newBackupRestoreRig(t, &fakeRestore{})
	grantSudo(g.ownerRig.rig)
	if rec := g.do("GET", backupsPath+"/not-an-id/restore", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("invalid id GET = %d, want 404", rec.Code)
	}
	if rec := g.do("POST", backupsPath+"/not-an-id/restore", "owner-token", url.Values{"confirm_phrase": {restoreSiteName}}, nil); rec.Code != 404 {
		t.Errorf("invalid id POST = %d, want 404", rec.Code)
	}
	none := newBackupRestoreRig(t, nil)
	if rec := none.do("GET", restorePath, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("no service GET = %d, want 503", rec.Code)
	}
}

func TestBackupsListRestoreAction(t *testing.T) {
	t.Parallel()

	g := newBackupRestoreRig(t, &fakeRestore{})
	g.svc.state.Rows = append(backupRows(), BackupInfo{ID: "20261016T080000Z-pre_restore", Kind: BackupPreRestore, State: BackupOK, Size: 1 << 20,
		Created: time.Date(2026, 10, 16, 8, 0, 0, 0, time.UTC)})
	body := g.get(t)
	if !strings.Contains(body, `href="/admin/settings/backups/`+restoreOKID+`/restore"`) || !strings.Contains(body, "Restore...") {
		t.Error("an OK backup has no Restore action")
	}
	if !strings.Contains(body, "Before a restore") || !strings.Contains(body, "20261016T080000Z-pre_restore/restore") {
		t.Error("a pre-restore backup is not listed or cannot be restored")
	}
	for _, id := range []string{"20261019T091200Z-manual", "20261017T080000Z-manual"} {
		if strings.Contains(body, id+"/restore") {
			t.Errorf("running or failed backup %s has a Restore action", id)
		}
	}
}

func TestBackupsListWithoutRestoreShowsReason(t *testing.T) {
	t.Parallel()

	reason := "Restore needs the supervisor: this site is not running under hatamoto supervise."
	g := newBackupRestoreRig(t, &fakeRestore{availReason: reason})
	body := g.get(t)
	if strings.Contains(body, "Restore...") || !strings.Contains(body, reason) {
		t.Errorf("list: Restore action present or reason missing")
	}
}

func TestBackupsListRestoreStatus(t *testing.T) {
	t.Parallel()

	now := time.Now()
	for _, c := range []struct {
		name string
		st   RestoreStatus
		want string
		none bool
	}{
		{"active", RestoreStatus{Backup: restoreOKID, Phase: "restoring", RequestedAt: now}, "The site is unavailable for a short time.", false},
		{"done", RestoreStatus{Backup: restoreOKID, Phase: "done", FinishedAt: now}, "Off-site copies are paused after a restore; switch them on again under Off-site.", false},
		{"rolled_back", RestoreStatus{Backup: restoreOKID, Phase: "rolled_back", FinishedAt: now, Error: "health check failed"}, "went back to how it was", false},
		{"old", RestoreStatus{Backup: restoreOKID, Phase: "done", FinishedAt: now.Add(-48 * time.Hour)}, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g := newBackupRestoreRig(t, &fakeRestore{status: &c.st})
			body := g.get(t)
			if has := strings.Contains(body, `id="restore-status"`); has == c.none {
				t.Errorf("status callout present = %v, want %v", has, !c.none)
			}
			if c.want != "" && !strings.Contains(body, c.want) {
				t.Errorf("page lacks %q", c.want)
			}
		})
	}
}
