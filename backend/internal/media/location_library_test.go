package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"sort"
	"testing"

	"github.com/google/uuid"
)

type locationRepo struct {
	rows     []*Media
	sizeCall []int64
	refuse   map[uuid.UUID]bool
	// beforeSize runs at the start of SetFileSize, to play a concurrent edit.
	beforeSize func()
}

func (r *locationRepo) ListAllAfter(_ context.Context, after uuid.UUID, limit int) ([]*Media, error) {
	sort.Slice(r.rows, func(i, j int) bool { return r.rows[i].ID.String() < r.rows[j].ID.String() })
	var out []*Media
	for _, m := range r.rows {
		if m.ID.String() > after.String() && len(out) < limit {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *locationRepo) SetFileSize(_ context.Context, id uuid.UUID, old, size int64) (bool, error) {
	r.sizeCall = append(r.sizeCall, size)
	if r.beforeSize != nil {
		r.beforeSize()
	}
	if r.refuse[id] {
		return false, nil
	}
	for _, m := range r.rows {
		if m.ID == id {
			if m.FileSize != old {
				return false, nil
			}
			m.FileSize = size
		}
	}
	return true, nil
}

// libraryFixture puts a GPS jpeg, a clean png, a gif and a heic row in store.
type libraryFixture struct {
	repo           *locationRepo
	store          BlobStore
	gps            *Media
	gpsBytes, lat  []byte
	clean, gif, he *Media
}

func newLibraryFixture(t *testing.T, store BlobStore) *libraryFixture {
	t.Helper()
	ctx := context.Background()
	f := &libraryFixture{repo: &locationRepo{refuse: map[uuid.UUID]bool{}}, store: store}
	f.gpsBytes, f.lat = withJPEGMeta(t, jpegPhoto(t, 32, 24))
	add := func(key, mime string, data []byte) *Media {
		if _, err := store.Put(ctx, key, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		m := &Media{ID: uuid.New(), StoragePath: key, OriginalFilename: key, MimeType: mime, FileSize: int64(len(data))}
		f.repo.rows = append(f.repo.rows, m)
		return m
	}
	f.gps = add("a/gps.jpg", "image/jpeg", f.gpsBytes)
	f.clean = add("a/clean.png", "image/png", pngBytes(t, 8, 8))
	f.gif = add("a/anim.gif", "image/gif", []byte("GIF89a"))
	f.he = add("a/photo.heic", "application/octet-stream", []byte("heic"))
	return f
}

func (f *libraryFixture) read(t *testing.T, key string) []byte {
	t.Helper()
	rc, err := f.store.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return b
}

func localStoreT(t *testing.T) BlobStore {
	t.Helper()
	s, err := NewLocalStore(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStripLocationLibraryDryRun(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Checked != 2 || res.Carrying != 1 || res.Rewritten != 0 || len(res.Failed) != 0 {
		t.Errorf("result %+v", res)
	}
	if len(res.Skipped) != 2 {
		t.Errorf("skipped %+v, want the gif and the heic", res.Skipped)
	}
	if !bytes.Equal(f.read(t, f.gps.StoragePath), f.gpsBytes) || len(f.repo.sizeCall) != 0 {
		t.Error("a dry run wrote something")
	}
}

func testStripLocationLibraryRewrite(t *testing.T, store BlobStore) {
	f := newLibraryFixture(t, store)
	ctx := context.Background()
	res, err := StripLocationLibrary(ctx, f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Checked != 2 || res.Carrying != 1 || res.Rewritten != 1 || len(res.Failed) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := f.read(t, f.gps.StoragePath)
	if bytes.Contains(got, f.lat) || !bytes.Equal(fromSOS(got), fromSOS(f.gpsBytes)) {
		t.Error("original not rewritten as expected")
	}
	if len(f.repo.sizeCall) != 1 || f.repo.sizeCall[0] != int64(len(got)) || f.gps.FileSize != int64(len(got)) {
		t.Errorf("size calls %v, stored %d", f.repo.sizeCall, len(got))
	}
	res, err = StripLocationLibrary(ctx, f.repo, f.store, StripLocationOptions{})
	if err != nil || res.Carrying != 0 || res.Rewritten != 0 {
		t.Errorf("second run: %+v %v", res, err)
	}
}

func TestStripLocationLibraryRewriteLocal(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLocalStore(dir, "/media")
	if err != nil {
		t.Fatal(err)
	}
	testStripLocationLibraryRewrite(t, store)
	if left, _ := filepathGlob(dir); len(left) != 0 {
		t.Errorf("temporary keys left behind: %v", left)
	}
}

func TestStripLocationLibraryRewriteS3(t *testing.T) {
	store, _ := newTestS3Store(t, "site/")
	testStripLocationLibraryRewrite(t, store)
}

func TestStripLocationLibrarySetFileSizeRefused(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	f.repo.refuse[f.gps.ID] = true
	other, lat := withJPEGMeta(t, jpegPhoto(t, 16, 16))
	if _, err := f.store.Put(context.Background(), "b/other.jpg", bytes.NewReader(other)); err != nil {
		t.Fatal(err)
	}
	f.repo.rows = append(f.repo.rows, &Media{ID: uuid.New(), StoragePath: "b/other.jpg", MimeType: "image/jpeg", FileSize: int64(len(other))})
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 1 || res.Rewritten != 1 {
		t.Errorf("result %+v", res)
	}
	if bytes.Contains(f.read(t, "b/other.jpg"), lat) {
		t.Error("the walk did not go on")
	}
}

func TestStripLocationLibraryMissingBlob(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	if err := f.store.Delete(context.Background(), f.clean.StoragePath); err != nil {
		t.Fatal(err)
	}
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 1 || res.Rewritten != 1 {
		t.Errorf("result %+v", res)
	}
}

func TestStripLocationLibraryCancelled(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := StripLocationLibrary(ctx, f.repo, f.store, StripLocationOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func filepathGlob(dir string) ([]string, error) {
	return filepath.Glob(filepath.Join(dir, "*", "*.strip"))
}

// A Replace that already moved its file in, but has not updated the row, must
// win: the library pass does not write the old picture back.
func TestStripLocationLibraryKeepsConcurrentReplaceBlob(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	replacement := jpegPhoto(t, 20, 20)
	f.repo.beforeSize = func() {
		if _, err := f.store.Put(context.Background(), f.gps.StoragePath, bytes.NewReader(replacement)); err != nil {
			t.Error(err)
		}
	}
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewritten != 0 || len(res.Failed) != 1 {
		t.Errorf("result %+v", res)
	}
	if !bytes.Equal(f.read(t, f.gps.StoragePath), replacement) {
		t.Error("the replacement was overwritten")
	}
}

// A Replace that updated the row first refuses the guarded update, and the
// blob is never touched, even when the size is unchanged.
func TestStripLocationLibraryKeepsBlobWhenRowChanged(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	f.repo.beforeSize = func() { f.gps.FileSize++ }
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewritten != 0 || len(res.Failed) != 1 {
		t.Errorf("result %+v", res)
	}
	if !bytes.Equal(f.read(t, f.gps.StoragePath), f.gpsBytes) {
		t.Error("the blob was written although the row changed")
	}
}

func TestStripLocationLibrarySkipsPrivateRows(t *testing.T) {
	f := newLibraryFixture(t, localStoreT(t))
	f.gps.Private = true
	res, err := StripLocationLibrary(context.Background(), f.repo, f.store, StripLocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Private != 1 || res.Rewritten != 0 || res.Checked != 1 {
		t.Errorf("result %+v", res)
	}
	if !bytes.Equal(f.read(t, f.gps.StoragePath), f.gpsBytes) {
		t.Error("a private original was rewritten")
	}
}
