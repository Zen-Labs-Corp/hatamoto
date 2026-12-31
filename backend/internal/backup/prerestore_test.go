package backup

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreRestoreValidIDAndRetention(t *testing.T) {
	if !ValidID("20261231T120000Z-pre_restore") {
		t.Error("pre_restore id refused")
	}
	if got := (Retention{PreUpdate: 2}).For(KindPreRestore); got != 2 {
		t.Errorf("For(pre_restore) = %d, want 2", got)
	}
}

func TestPreRestorePruneKeepsNewestTwo(t *testing.T) {
	s := newStore(t)
	base := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	var oks []Info
	for i := range 3 {
		oks = append(oks, put(t, s, base.Add(time.Duration(i)*time.Hour), KindPreRestore, StateOK))
	}
	if _, err := s.pruneKinds(Retention{Manual: 5, PreUpdate: 2, Scheduled: 5}); err != nil {
		t.Fatal(err)
	}
	for i, in := range oks {
		_, err := s.Get(in.ID)
		if want := i >= 1; (err == nil) != want {
			t.Errorf("backup %d kept = %v, want %v", i, err == nil, want)
		}
	}
}

func TestPreRestoreWaitsThenTimesOut(t *testing.T) {
	r := newRig(t)
	_, work, err := r.e.Begin(t.Context(), Request{Kind: KindManual})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = r.e.Create(t.Context(), Request{Kind: KindPreRestore, Wait: 400 * time.Millisecond})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Fatalf("did not wait: %v", time.Since(start))
	}
	_, _ = work(t.Context())
}

func TestArchiveVersion(t *testing.T) {
	s := newStore(t)
	mf := manifest{Format: manifestFormat, Version: manifestVersion, Created: time.Now().UTC(), HatamotoVersion: "v9.8.7"}
	if _, _, err := writeArchive(s, "a", t.TempDir(), nil, mf); err != nil {
		t.Fatal(err)
	}
	got, err := ArchiveVersion(s.archive("a"))
	if err != nil || got != "v9.8.7" {
		t.Fatalf("ArchiveVersion = %q, %v", got, err)
	}

	empty := filepath.Join(t.TempDir(), "x.tar")
	f, err := os.Create(empty)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	if err := tw.WriteHeader(&tar.Header{Name: "other", Mode: 0o600, Size: 1}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = f.Close()
	if _, err := ArchiveVersion(empty); err == nil {
		t.Error("tar without a manifest accepted")
	}
}
