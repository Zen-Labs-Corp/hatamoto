package supervisor

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLoadRestoreJobMissing(t *testing.T) {
	j, err := LoadRestoreJob(NewLayout(t.TempDir()).RestorePath())
	if j != nil || err != nil {
		t.Fatalf("got %v, %v", j, err)
	}
}

func TestRestoreJobRoundTrip(t *testing.T) {
	l := NewLayout(t.TempDir())
	if err := os.MkdirAll(l.Releases, 0o755); err != nil {
		t.Fatal(err)
	}
	want := &RestoreJob{V: 1, ID: "r1", Backup: "b", Archive: "/a", Actor: "x", Phase: RestoreGating,
		RequestedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Recorded: true}
	if err := SaveRestoreJob(l.RestorePath(), want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRestoreJob(l.RestorePath())
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "r1" || got.Phase != RestoreGating || !got.Recorded || !got.RequestedAt.Equal(want.RequestedAt) || !got.Active() {
		t.Fatalf("got %+v", got)
	}
	fi, _ := os.Stat(l.RestorePath())
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if (&RestoreJob{Phase: RestoreDone}).Active() {
		t.Fatal("done is not active")
	}
}

func TestUpdateRestoreJobUnderLock(t *testing.T) {
	c := Config{Data: t.TempDir()}
	l := NewLayout(c.Data)
	_ = os.MkdirAll(l.Releases, 0o755)
	for _, ph := range []string{RestoreBackup, RestoreDone} {
		if err := UpdateRestoreJob(c, func(j *RestoreJob) error { j.Phase = ph; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	j, _ := LoadRestoreJob(l.RestorePath())
	if j == nil || j.Phase != RestoreDone || j.V != 1 {
		t.Fatalf("got %+v", j)
	}
	boom := errors.New("boom")
	if err := UpdateRestoreJob(c, func(j *RestoreJob) error { j.Phase = RestoreFailed; return boom }); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if j, _ := LoadRestoreJob(l.RestorePath()); j.Phase != RestoreDone {
		t.Fatal("a failed update must not save")
	}
}

func TestRequestRestore(t *testing.T) {
	c := Config{Data: t.TempDir()}
	l := NewLayout(c.Data)
	_ = os.MkdirAll(l.Releases, 0o755)
	if err := RequestRestore(c); !errors.Is(err, ErrNoSupervisor) {
		t.Fatalf("err %v", err)
	}
	holdPIDFile(t, l, "1")
	var got []int
	c.notify = func(pid int) error { got = append(got, pid); return nil }
	if err := RequestRestore(c); err != nil {
		t.Fatal(err)
	}
	j, _ := LoadRestoreJob(l.RestorePath())
	if len(got) != 1 || got[0] != 1 || j == nil || j.Phase != RestoreRequested {
		t.Fatalf("signals %v job %+v", got, j)
	}
}

func TestChildEnvStripsRestoreVars(t *testing.T) {
	base := []string{"PATH=/bin", EnvRestoreAdminURL + "=postgres://x", EnvRestoreReady + "=1", "KEEP=1"}
	got := strings.Join(ChildEnv(base, "/abs", "a", "t"), "\n")
	if strings.Contains(got, "HATAMOTO_RESTORE_ADMIN_URL") || strings.Contains(got, "HATAMOTO_SUPERVISOR_RESTORE") {
		t.Fatalf("env leaked: %s", got)
	}
}

// A fresh data dir has no releases dir: the boot-time orphan check must still work.
func TestUpdateRestoreJobFreshDataDir(t *testing.T) {
	c := Config{Data: t.TempDir()}
	if err := UpdateRestoreJob(c, func(j *RestoreJob) error { return nil }); err != nil {
		t.Fatalf("fresh data dir: %v", err)
	}
}
