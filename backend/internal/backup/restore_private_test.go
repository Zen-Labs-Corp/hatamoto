package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

func withPrivateMedia(s *archSpec) {
	noPlugins(s)
	s.Media["private-media/q/closed.pdf"] = "secret"
}

// A restore writes the private-media/ entries to the private dir (0700) and
// never into the public media dir.
func TestRestoreWritesPrivateMediaToPrivateDir(t *testing.T) {
	var log []string
	r := execRig(t, &log, nil)
	r.o.PrivateDir = filepath.Join(filepath.Dir(r.o.MediaDir), "private", "media")
	if _, err := realRun(t, r, buildArchive(t, withPrivateMedia)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.o.PrivateDir, "q", "closed.pdf"))
	if err != nil || string(b) != "secret" {
		t.Fatalf("private file = %q, %v", b, err)
	}
	if fi, err := os.Stat(r.o.PrivateDir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("private dir = %v, %v; want mode 0700", fi, err)
	}
	if _, err := os.Stat(filepath.Join(r.o.MediaDir, "q", "closed.pdf")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a private file reached the public media dir (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(r.o.MediaDir, "b.txt")); err != nil {
		t.Errorf("public media not restored: %v", err)
	}
}

func TestRestoreRefusesPrivateMediaWithoutPrivateStorage(t *testing.T) {
	var log []string
	r := execRig(t, &log, nil)
	_, err := realRun(t, r, buildArchive(t, withPrivateMedia))
	if err == nil || !strings.Contains(err.Error(), "private storage is not available") {
		t.Fatalf("err = %v", err)
	}
	if len(log) != 0 {
		t.Errorf("tools ran before the refusal: %v", log)
	}
}

func TestRestoreRefusesNonEmptyPrivateDir(t *testing.T) {
	var log []string
	r := execRig(t, &log, nil)
	r.o.PrivateDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(r.o.PrivateDir, "old"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := realRun(t, r, buildArchive(t, withPrivateMedia))
	if err == nil || !strings.Contains(err.Error(), "private media dir") {
		t.Fatalf("err = %v", err)
	}
}

// An archive without private-media/ entries restores as before, whatever the
// private options hold.
func TestRestoreWithoutPrivateEntriesLeavesPrivateDirAlone(t *testing.T) {
	var log []string
	r := execRig(t, &log, nil)
	r.o.PrivateDir = filepath.Join(t.TempDir(), "private")
	if _, err := realRun(t, r, buildArchive(t, noPlugins)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.o.PrivateDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("private dir created for nothing (%v)", err)
	}
}

// A rollback removes the private files and the private dir the run created.
func TestRollbackRemovesPrivateMedia(t *testing.T) {
	r := newRollbackRig(t)
	dir := filepath.Join(r.dir, "private", "media")
	store, err := media.NewLocalStore(dir, "/media")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(context.Background(), "q/closed.pdf", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	r.x.o.PrivateDir = dir
	r.x.led.privateStore, r.x.led.privateKeys, r.x.led.privateDirCreated = store, []string{"q/closed.pdf"}, true

	err = r.x.rollback(context.Background(), errors.New("boom"))
	if err == nil || !strings.Contains(err.Error(), "3 media objects removed") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("private dir still there (%v)", err)
	}
}
