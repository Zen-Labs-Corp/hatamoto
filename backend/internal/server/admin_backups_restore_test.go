package server

import (
	"archive/tar"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/backup"
	"hatamoto.dev/core/internal/supervisor"
)

const restoreTestVersion = "v1.5"

// restoreRig is the adapter over a temp data dir whose supervisor and
// restore-ready answers are set by the test.
type restoreRig struct {
	r      *adminBackupRestore
	data   string
	events []admin.AuditEvent
	ok     string // the id of a finished backup holding a v1.5 manifest
}

func newRestoreRig(t *testing.T) *restoreRig {
	t.Helper()
	data := t.TempDir()
	rig := &restoreRig{data: data}
	if err := os.MkdirAll(supervisor.NewLayout(data).Releases, 0o700); err != nil { // the supervisor owns it in production
		t.Fatal(err)
	}
	eng := backup.New(backup.Options{Data: data, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	rig.r = newAdminBackupRestore(eng, data, restoreTestVersion, false, func(_ context.Context, e admin.AuditEvent) { rig.events = append(rig.events, e) }, nil, nil)
	rig.r.running = func() bool { return true }
	rig.r.getenv = func(k string) string {
		if k == supervisor.EnvRestoreReady {
			return "1"
		}
		return ""
	}
	rig.ok = rig.seedBackup(t, restoreTestVersion)
	return rig
}

// seedBackup writes a finished manual backup whose archive records version.
func (g *restoreRig) seedBackup(t *testing.T, version string) string {
	t.Helper()
	st, err := backup.NewStore(g.data)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if version != restoreTestVersion {
		at = at.Add(-time.Hour)
	}
	id := backup.NewID(at, backup.KindManual)
	if err := st.Write(backup.Info{ID: id, Kind: backup.KindManual, State: backup.StateOK, Created: at, Size: 1}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(st.Dir(), id+".tar"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	body := `{"format":"hatamoto-backup","version":1,"hatamoto_version":"` + version + `"}`
	tw := tar.NewWriter(f)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBackupRestoreAvailableReasons(t *testing.T) {
	g := newRestoreRig(t)
	ctx := context.Background()
	if ok, why := g.r.Available(ctx); !ok || why != "" {
		t.Fatalf("Available = %v, %q", ok, why)
	}
	g.r.objectMedia = true
	if ok, why := g.r.Available(ctx); ok || !strings.Contains(why, "object storage") {
		t.Fatalf("object media: %v, %q", ok, why)
	}
	g.r.getenv = func(string) string { return "" }
	if ok, why := g.r.Available(ctx); ok || !strings.Contains(why, "HATAMOTO_RESTORE_ADMIN_URL") {
		t.Fatalf("not ready: %v, %q", ok, why)
	}
	g.r.running = func() bool { return false }
	if ok, why := g.r.Available(ctx); ok || !strings.Contains(why, "hatamoto supervise") {
		t.Fatalf("no supervisor: %v, %q", ok, why)
	}
	// The default seam reads the pid lock: nothing holds it in a temp dir.
	real := newAdminBackupRestore(g.r.eng, t.TempDir(), restoreTestVersion, false, nil, nil, nil)
	if real.running() {
		t.Fatal("running() = true with no supervisor")
	}
}

func TestBackupRestoreCheck(t *testing.T) {
	g := newRestoreRig(t)
	ctx := context.Background()
	if ok, why := g.r.Check(ctx, g.ok); !ok {
		t.Fatalf("Check = false, %q", why)
	}
	old := g.seedBackup(t, "v1.4")
	if ok, why := g.r.Check(ctx, old); ok || why != "This backup is from v1.4, this site runs v1.5." {
		t.Fatalf("mismatch: %v, %q", ok, why)
	}
	if ok, why := g.r.Check(ctx, "20200101T000000Z-manual"); ok || !strings.Contains(why, "finished backup") {
		t.Fatalf("unknown id: %v, %q", ok, why)
	}
	err := supervisor.UpdateRestoreJob(g.r.sup, func(j *supervisor.RestoreJob) error {
		j.Phase = supervisor.RestoreGating
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, why := g.r.Check(ctx, g.ok); ok || why != "A restore is already running." {
		t.Fatalf("active job: %v, %q", ok, why)
	}
}

func TestBackupRestoreRecordOutcomeOnce(t *testing.T) {
	g := newRestoreRig(t)
	ctx := context.Background()
	g.r.RecordOutcome(ctx) // no job: nothing to record
	err := supervisor.UpdateRestoreJob(g.r.sup, func(j *supervisor.RestoreJob) error {
		*j = supervisor.RestoreJob{V: 1, Backup: g.ok, Actor: "owner@example.com", Phase: supervisor.RestoreRolledBack}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	g.r.RecordOutcome(ctx)
	g.r.RecordOutcome(ctx)
	if len(g.events) != 1 || g.events[0].Action != "backups.restore.rolled_back" || g.events[0].Actor != "owner@example.com" || g.events[0].Target != g.ok {
		t.Fatalf("events = %+v, want one rolled_back by the owner", g.events)
	}
	j, err := supervisor.LoadRestoreJob(g.r.layout().RestorePath())
	if err != nil || j == nil || !j.Recorded {
		t.Fatalf("job = %+v, %v, want Recorded", j, err)
	}
}

func TestBackupRestoreRecordOutcomeSkipsActive(t *testing.T) {
	g := newRestoreRig(t)
	err := supervisor.UpdateRestoreJob(g.r.sup, func(j *supervisor.RestoreJob) error {
		j.Phase = supervisor.RestoreRestoring
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	g.r.RecordOutcome(context.Background())
	if len(g.events) != 0 {
		t.Fatalf("events = %+v, want none for a running restore", g.events)
	}
}

// The restored site boots while the job is still gating; its success must be audited when the job ends, not
// only at the next boot.
func TestBackupRestoreWatchRecordsOutcomeWhileRunning(t *testing.T) {
	g := newRestoreRig(t)
	g.r.poll = time.Millisecond
	set := func(phase string) {
		err := supervisor.UpdateRestoreJob(g.r.sup, func(j *supervisor.RestoreJob) error {
			*j = supervisor.RestoreJob{V: 1, Backup: g.ok, Actor: "owner@example.com", Phase: phase}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	set(supervisor.RestoreGating)
	done := make(chan struct{})
	go func() { g.r.watch(t.Context()); close(done) }()
	time.Sleep(20 * time.Millisecond)
	set(supervisor.RestoreDone)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not return after the job ended")
	}
	if len(g.events) != 1 || g.events[0].Action != "backups.restore.done" {
		t.Fatalf("events = %+v, want one done", g.events)
	}
}

func TestBackupRestoreFailOrphanedBackupJob(t *testing.T) {
	g := newRestoreRig(t)
	set := func(phase string) {
		err := supervisor.UpdateRestoreJob(g.r.sup, func(j *supervisor.RestoreJob) error {
			*j = supervisor.RestoreJob{V: 1, Backup: g.ok, Phase: phase}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	set(supervisor.RestoreRequested)
	g.r.failOrphaned()
	if st, _ := g.r.Status(t.Context()); st.Phase != supervisor.RestoreRequested {
		t.Fatalf("a requested job must be left to the supervisor, got %q", st.Phase)
	}
	set(supervisor.RestoreBackup)
	g.r.failOrphaned()
	if st, _ := g.r.Status(t.Context()); st.Phase != supervisor.RestoreFailed || st.Error == "" {
		t.Fatalf("Status = %+v, want a failed job", st)
	}
	if ok, why := g.r.Check(t.Context(), g.ok); !ok {
		t.Fatalf("Check after the orphan ended: %q", why)
	}
}

func TestBackupRestoreStageTightensRestoreDir(t *testing.T) {
	g := newRestoreRig(t)
	dir := g.r.layout().RestoreDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := g.r.stage(g.ok); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("restore dir mode = %v, %v, want 0700", fi.Mode().Perm(), err)
	}
}

func TestBackupRestoreStartFailedPreRestoreLeavesNoLink(t *testing.T) {
	g := newRestoreRig(t)
	ctx := context.Background()
	if err := g.r.Start(ctx, g.ok, "owner@example.com"); err != nil {
		t.Fatalf("Start = %v", err)
	}
	g.r.wg.Wait() // no database: the fresh backup fails
	st, ok := g.r.Status(ctx)
	if !ok || st.Phase != supervisor.RestoreFailed || st.Error == "" || st.FinishedAt.IsZero() {
		t.Fatalf("Status = %+v, %v, want a failed job with its error", st, ok)
	}
	if ents, _ := os.ReadDir(g.r.layout().RestoreDir()); len(ents) != 0 {
		t.Fatalf("restore dir holds %d entries after a failed start", len(ents))
	}
}
