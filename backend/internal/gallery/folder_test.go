package gallery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

var folderEpoch = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// commitVersion stages and commits a version with one file; day orders the versions in time.
func commitVersion(t *testing.T, f Folder, version string, st Status, day int) {
	t.Helper()
	staged, err := f.Stage("fixture-ok", version)
	if err != nil {
		t.Fatal(err)
	}
	if st == StatusBuilt {
		if err := os.WriteFile(filepath.Join(staged, "index.html"), []byte("<p>"+version+"</p>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := Result{Status: st, Files: 1, Bytes: 10, FinishedAt: folderEpoch.AddDate(0, 0, day)}
	if err := f.Commit(staged, "fixture-ok", version, r); err != nil {
		t.Fatalf("Commit %s: %v", version, err)
	}
}

func TestFolder_CommitAndExisting(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	if _, ok, err := f.Existing("fixture-ok", "1.0.0"); ok || err != nil {
		t.Fatalf("Existing before build: ok=%v err=%v", ok, err)
	}
	commitVersion(t, f, "1.0.0", StatusBuilt, 0)
	r, ok, err := f.Existing("fixture-ok", "1.0.0")
	if err != nil || !ok || r.Status != StatusBuilt || r.Theme != "fixture-ok" || r.Version != "1.0.0" {
		t.Fatalf("Existing = %+v ok=%v err=%v", r, ok, err)
	}
	staged, _ := f.Stage("fixture-ok", "1.0.0")
	err = f.Commit(staged, "fixture-ok", "1.0.0", Result{Status: StatusBuilt})
	if err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Errorf("recommit of a built version: %v", err)
	}
}

func TestFolder_FailedVersionIsReplaced(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	commitVersion(t, f, "1.0.0", StatusFailed, 0)
	commitVersion(t, f, "1.0.0", StatusBuilt, 1)
	r, _, _ := f.Existing("fixture-ok", "1.0.0")
	if r.Status != StatusBuilt {
		t.Errorf("status = %s, want built", r.Status)
	}
	entries, _ := os.ReadDir(f.ThemeDir("fixture-ok"))
	if len(entries) != 1 {
		t.Errorf("leftovers in theme folder: %v", entries)
	}
}

func TestFolder_PublishRefusesFailedAndRollsBack(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	commitVersion(t, f, "1.0.0", StatusBuilt, 0)
	commitVersion(t, f, "1.1.0", StatusBuilt, 1)
	commitVersion(t, f, "1.2.0", StatusFailed, 2)

	if err := f.Publish("fixture-ok", "1.2.0"); err == nil || !strings.Contains(err.Error(), "only a built version") {
		t.Errorf("publish of a failed version: %v", err)
	}
	if err := f.Publish("fixture-ok", "9.9.9"); err == nil {
		t.Error("publish of an unknown version succeeded")
	}
	if _, ok, _ := f.Current("fixture-ok"); ok {
		t.Fatal("a refused publish created current")
	}
	if err := f.Publish("fixture-ok", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	link, err := os.Readlink(filepath.Join(f.ThemeDir("fixture-ok"), "current"))
	if err != nil || link != "1.1.0" {
		t.Fatalf("symlink = %q, %v; want the relative target 1.1.0", link, err)
	}
	if err := f.Publish("fixture-ok", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if cur, ok, _ := f.Current("fixture-ok"); !ok || cur != "1.0.0" {
		t.Errorf("after rollback current = %q", cur)
	}
	body, err := os.ReadFile(filepath.Join(f.ThemeDir("fixture-ok"), "current", "index.html"))
	if err != nil || string(body) != "<p>1.0.0</p>" {
		t.Errorf("current/index.html = %q, %v", body, err)
	}
}

func TestFolder_GCKeepsCurrent(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	for i, v := range []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0"} {
		commitVersion(t, f, v, StatusBuilt, i)
	}
	commitVersion(t, f, "1.4.0", StatusFailed, 4)
	if err := f.Publish("fixture-ok", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	td := f.ThemeDir("fixture-ok")
	old := filepath.Join(td, ".1.5.0.tmp-abcd")
	fresh := filepath.Join(td, ".1.6.0.tmp-ef01")
	for _, d := range []string{old, fresh} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	removed, err := f.GC("fixture-ok", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(removed, ","); got != ".1.5.0.tmp-abcd,1.1.0,1.4.0" {
		t.Errorf("removed = %s", got)
	}
	for _, keep := range []string{"1.0.0", "1.2.0", "1.3.0", ".1.6.0.tmp-ef01", "current"} {
		if _, err := os.Lstat(filepath.Join(td, keep)); err != nil {
			t.Errorf("%s was removed: %v", keep, err)
		}
	}
	if _, err := f.GC("fixture-ok", 0); err == nil {
		t.Error("keep 0 accepted")
	}
}

func TestFolder_IndexRebuiltFromResults(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	commitVersion(t, f, "1.0.0", StatusBuilt, 0)
	commitVersion(t, f, "1.1.0", StatusFailed, 1)
	if err := f.Publish("fixture-ok", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.ThemeDir("fixture-ok"), "index.json")
	for range 2 {
		if err := f.WriteIndex("fixture-ok"); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var idx Index
		if err := jsonx.Unmarshal(raw, &idx, jsonx.Stored); err != nil {
			t.Fatal(err)
		}
		if idx.Current != "1.0.0" || len(idx.Versions) != 2 || idx.Versions[0].Version != "1.1.0" ||
			idx.Versions[0].Status != StatusFailed || idx.Versions[1].Status != StatusBuilt {
			t.Fatalf("index = %+v", idx)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFolder_TraversalNamesRefused(t *testing.T) {
	f := Folder{Root: t.TempDir()}
	for _, bad := range [][2]string{
		{"../x", "1.0.0"}, {"fixture-ok", "../1"}, {"fixture-ok", "a/b"}, {"Fixture", "1.0.0"},
		{"fixture-ok", ".."}, {"fixture-ok", "current"}, {"fixture-ok", "index.json"}, {"fixture-ok", "current.tmp-ab"}, {"", "1.0.0"}, {"fixture-ok", ""},
	} {
		if _, err := f.Stage(bad[0], bad[1]); err == nil {
			t.Errorf("Stage(%q, %q) accepted", bad[0], bad[1])
		}
		if _, _, err := f.Existing(bad[0], bad[1]); err == nil {
			t.Errorf("Existing(%q, %q) accepted", bad[0], bad[1])
		}
		if err := f.Publish(bad[0], bad[1]); err == nil {
			t.Errorf("Publish(%q, %q) accepted", bad[0], bad[1])
		}
	}
	if _, err := f.GC("../x", 1); err == nil {
		t.Error("GC accepted a traversal theme")
	}
}

func TestFolder_CopyScreenshot(t *testing.T) {
	dst := t.TempDir()
	ok, err := CopyScreenshot(fstest.MapFS{"theme.json": {}}, dst)
	if ok || err != nil {
		t.Fatalf("without screenshot: ok=%v err=%v", ok, err)
	}
	ok, err = CopyScreenshot(fstest.MapFS{"assets/screenshot.png": {Data: []byte("png")}}, dst)
	if !ok || err != nil {
		t.Fatalf("with screenshot: ok=%v err=%v", ok, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "screenshots", "screenshot.png")); string(b) != "png" {
		t.Errorf("copied = %q", b)
	}
}
