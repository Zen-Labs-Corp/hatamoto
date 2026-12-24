package media

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/s3/s3test"
)

func uploadInto(t *testing.T, svc *Service, folder string) *Media {
	t.Helper()
	data := pngBytes(t, 1400, 900)
	m, err := svc.UploadInFolder(context.Background(), nil, bytes.NewReader(data), "a.png", folder, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSetFolderPrivateMovesFilesAndBack(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	bg := context.Background()
	m := uploadInto(t, svc, "Gallery")
	if m.Private {
		t.Fatal("a folder that is not flagged is private")
	}
	oldKeys := allKeys([]*Media{m})
	if len(m.Variants) == 0 {
		t.Fatal("no variants")
	}
	changed := 0
	svc.SetChangeObserver(func(context.Context) { changed++ })

	res, err := svc.SetFolderPrivate(bg, "gallery", true, nil, time.Minute)
	if err != nil || res != (MoveResult{Moved: 1}) {
		t.Fatalf("on = %+v %v", res, err)
	}
	if changed != 1 {
		t.Errorf("observer ran %d times, want 1", changed)
	}
	got := repo.items[m.ID]
	if !got.Private || got.PublicURL != nil {
		t.Fatalf("row = private %v url %v", got.Private, got.PublicURL)
	}
	for _, k := range oldKeys {
		if _, err := os.Stat(filepath.Join(uploads, k)); err == nil {
			t.Errorf("old public copy %s still exists", k)
		}
		if got.StoragePath == k {
			t.Errorf("the new key reuses the old one %s", k)
		}
	}
	newKeys := allKeys([]*Media{got})
	if len(newKeys) != len(oldKeys) {
		t.Fatalf("keys %v vs %v", newKeys, oldKeys)
	}
	for _, k := range newKeys {
		if _, err := os.Stat(filepath.Join(priv, k)); err != nil {
			t.Errorf("new private copy %s: %v", k, err)
		}
	}
	for _, v := range got.Variants {
		if v.URL != "" {
			t.Errorf("variant %s keeps URL %q", v.Size, v.URL)
		}
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
	if ok, _ := repo.FolderPrivate(bg, "/Gallery"); !ok {
		t.Fatal("folder not flagged")
	}

	// Off: back to public, under new addresses.
	privKeys := newKeys
	res, err = svc.SetFolderPrivate(bg, "Gallery", false, nil, time.Minute)
	if err != nil || res != (MoveResult{Moved: 1}) {
		t.Fatalf("off = %+v %v", res, err)
	}
	back := repo.items[m.ID]
	if back.Private || back.PublicURL == nil || *back.PublicURL == "" {
		t.Fatalf("row = private %v url %v", back.Private, back.PublicURL)
	}
	if back.StoragePath == oldKeys[0] || back.StoragePath == privKeys[0] {
		t.Errorf("the original key was reused: %s", back.StoragePath)
	}
	for _, v := range back.Variants {
		if !strings.HasPrefix(v.URL, "/media/") {
			t.Errorf("variant %s URL %q", v.Size, v.URL)
		}
	}
	if left := filesUnder(t, priv); len(left) != 0 {
		t.Fatalf("private dir holds %v", left)
	}
}

func TestSetFolderPrivateBudgetZeroLeavesRemaining(t *testing.T) {
	svc, repo, _, _ := newPrivateService(t)
	uploadInto(t, svc, "Gallery")
	uploadInto(t, svc, "Gallery")
	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, 0)
	if err != nil || res.Remaining != 2 || res.Moved != 0 {
		t.Fatalf("res = %+v %v", res, err)
	}
	for _, m := range repo.items {
		if m.Private {
			t.Fatal("a file moved with no budget")
		}
	}
	// New uploads already go private, and a second call moves the rest.
	if m := uploadInto(t, svc, "Gallery"); !m.Private {
		t.Fatal("upload after the flag is public")
	}
	res, err = svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res != (MoveResult{Moved: 2}) {
		t.Fatalf("second call = %+v %v", res, err)
	}
}

func TestSetFolderPrivateRefusals(t *testing.T) {
	svc, _, _, _ := newPrivateService(t)
	if _, err := svc.SetFolderPrivate(context.Background(), "/", true, nil, time.Minute); !errors.Is(err, ErrInvalidFolder) {
		t.Errorf("root: %v", err)
	}
	plain := NewService(&privRepo{}, Config{UploadDir: t.TempDir(), BaseURL: "/media"}, slog.Default())
	if _, err := plain.SetFolderPrivate(context.Background(), "X", true, nil, time.Minute); !errors.Is(err, ErrPrivateUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	// Unavailable storage must not flag the folder.
	pr := plain.repo.(*privRepo)
	if ok, _ := pr.FolderPrivate(context.Background(), "X"); ok {
		t.Error("folder flagged although private storage is unavailable")
	}
}

func TestUpdateFolderMovesBetweenStores(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	bg := context.Background()
	if err := repo.SetFolderPrivate(bg, "/Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	m := uploadInto(t, svc, "/")
	to := "Secret"
	got, err := svc.Update(bg, m.ID, &UpdateMediaInput{Folder: &to})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Private || got.PublicURL != nil || got.Folder != "/Secret" {
		t.Fatalf("after move in = %+v", got)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
	if n := len(filesUnder(t, priv)); n != 1+len(got.Variants) {
		t.Fatalf("private dir holds %d files", n)
	}
	out := "/"
	got, err = svc.Update(bg, m.ID, &UpdateMediaInput{Folder: &out, MakePublic: true})
	if err != nil || got.Private || got.PublicURL == nil {
		t.Fatalf("after move out = %+v %v", got, err)
	}
	if left := filesUnder(t, priv); len(left) != 0 {
		t.Fatalf("private dir holds %v", left)
	}
	// A move into a private folder without private storage fails and changes nothing.
	plain := NewService(repo, Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 10}, slog.Default())
	if _, err := plain.Update(bg, m.ID, &UpdateMediaInput{Folder: &to}); !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if repo.items[m.ID].Private || repo.items[m.ID].Folder != "/" {
		t.Fatal("a failed move changed the row")
	}
}

// s3PrivateService is a service over one fake bucket with the public media
// prefix "media/" and the private sibling "media-private/".
func s3PrivateService(t *testing.T) (*Service, *privRepo, *s3test.Server) {
	t.Helper()
	fake := s3test.NewServer(t)
	mk := func(prefix string) *S3Store {
		st, err := NewS3Store(S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
			Prefix: prefix, AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	repo := &privRepo{}
	svc := NewService(repo, Config{UploadDir: t.TempDir(), BaseURL: "/media", MaxSizeMB: 20,
		Store: mk("media/"), PrivateStore: mk("media-private/")}, slog.Default())
	return svc, repo, fake
}

func countPrefix(fake *s3test.Server, prefix string) int {
	n := 0
	for k := range fake.Objects() {
		if strings.HasPrefix(k, prefix) {
			n++
		}
	}
	return n
}

func TestSetFolderPrivateOnObjectStorage(t *testing.T) {
	svc, repo, fake := s3PrivateService(t)
	m := uploadInto(t, svc, "Gallery")
	files := 1 + len(m.Variants)
	if countPrefix(fake, "media/") != files || countPrefix(fake, "media-private/") != 0 {
		t.Fatalf("objects = %v", fake.Objects())
	}
	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res.Moved != 1 {
		t.Fatalf("res = %+v %v", res, err)
	}
	if countPrefix(fake, "media/") != 0 || countPrefix(fake, "media-private/") != files {
		t.Fatalf("after move: public %d private %d", countPrefix(fake, "media/"), countPrefix(fake, "media-private/"))
	}
	got := repo.items[m.ID]
	if !got.Private || got.PublicURL != nil || got.StorageProvider != "s3" {
		t.Fatalf("row = %+v", got)
	}
	// A new upload into the folder goes straight to the private prefix.
	uploadInto(t, svc, "Gallery")
	if countPrefix(fake, "media/") != 0 {
		t.Fatal("a private upload reached the public prefix")
	}
}

func TestMoveFailureLeavesRowPublicAndNoOrphans(t *testing.T) {
	svc, repo, fake := s3PrivateService(t)
	m := uploadInto(t, svc, "Gallery")
	before := len(fake.Objects())
	// Every private write after the original fails.
	n := 0
	fake.FailPut(func(key string) bool {
		if strings.HasPrefix(key, "media-private/") {
			n++
			return n > 1
		}
		return false
	})
	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res.Failed != 1 || res.Moved != 0 {
		t.Fatalf("res = %+v %v", res, err)
	}
	if repo.items[m.ID].Private || repo.items[m.ID].PublicURL == nil {
		t.Fatal("the row changed after a failed move")
	}
	if len(fake.Objects()) != before || countPrefix(fake, "media-private/") != 0 {
		t.Fatalf("objects = %d (before %d), private %d", len(fake.Objects()), before, countPrefix(fake, "media-private/"))
	}
}

func TestMoveDropsAVariantWhoseBlobIsMissing(t *testing.T) {
	svc, repo, uploads, _ := newPrivateService(t)
	m := uploadInto(t, svc, "Gallery")
	if len(m.Variants) < 2 {
		t.Fatalf("need two variants, have %d", len(m.Variants))
	}
	lost := m.Variants[0]
	if err := os.Remove(filepath.Join(uploads, lost.Path)); err != nil {
		t.Fatal(err)
	}
	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res != (MoveResult{Moved: 1}) {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	got := repo.items[m.ID]
	if !got.Private || len(got.Variants) != len(m.Variants)-1 {
		t.Fatalf("private %v, variants %d, want %d", got.Private, len(got.Variants), len(m.Variants)-1)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
}

// failDeleteStore fails Delete of one key while fail is set.
type failDeleteStore struct {
	BlobStore
	key  string
	fail bool
}

func (f *failDeleteStore) Delete(ctx context.Context, key string) error {
	if f.fail && key == f.key {
		return errors.New("throttled")
	}
	return f.BlobStore.Delete(ctx, key)
}

func TestMoveCountsAndRetriesAnOldCopyThatCouldNotBeDeleted(t *testing.T) {
	svc, repo, uploads, _ := newPrivateService(t)
	m := uploadInto(t, svc, "Gallery")
	fs := &failDeleteStore{BlobStore: svc.store, key: m.StoragePath, fail: true}
	svc.store = fs

	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res.Failed != 1 {
		t.Fatalf("res = %+v, err = %v; want the undeleted old copy counted as failed", res, err)
	}
	if _, err := os.Stat(filepath.Join(uploads, m.StoragePath)); err != nil {
		t.Fatalf("the old copy should still be there: %v", err)
	}
	if !repo.items[m.ID].Private {
		t.Fatal("the row should be private")
	}

	fs.fail = false
	res, err = svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	if err != nil || res != (MoveResult{}) {
		t.Fatalf("second run = %+v, err = %v", res, err)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir still holds %v", left)
	}
}

// updateHookRepo runs onUpdate inside repo.Update, before the row is written.
type updateHookRepo struct {
	*privRepo
	onUpdate func()
}

func (r *updateHookRepo) Update(ctx context.Context, m *Media) error {
	r.onUpdate()
	return r.privRepo.Update(ctx, m)
}

// A rebuild that started before a folder turned private must not write its
// stale copy of the row (public, public variants) over the move.
func TestRebuildDuringFolderFlipDoesNotUndoTheMove(t *testing.T) {
	svc, repo, uploads, _ := newPrivateService(t)
	m := uploadInto(t, svc, "Gallery")

	moved, updating := make(chan struct{}), make(chan struct{})
	var once sync.Once
	svc.repo = &updateHookRepo{privRepo: repo, onUpdate: func() {
		once.Do(func() { close(updating) })
		select { // the flip gets this long to run while the rebuild is mid-way
		case <-moved:
		case <-time.After(300 * time.Millisecond):
		}
	}}

	done := make(chan error, 1)
	go func() { _, err := svc.RegenerateVariants(context.Background(), m.ID); done <- err }()
	<-updating
	res, err := svc.SetFolderPrivate(context.Background(), "Gallery", true, nil, time.Minute)
	close(moved)
	if err != nil || res.Failed != 0 {
		t.Fatalf("flip = %+v, %v", res, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	svc.RemoveStale(context.Background())

	got := repo.items[m.ID]
	if !got.Private || got.PublicURL != nil {
		t.Fatalf("row = private %v, public url %v", got.Private, got.PublicURL)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
}

// hookRepo runs hooks around repository calls of the in-memory repo.
type hookRepo struct {
	*privRepo
	beforeCreate func()
	afterMove    func()
}

func (r *hookRepo) Create(ctx context.Context, m *Media) error {
	if r.beforeCreate != nil {
		r.beforeCreate()
	}
	return r.privRepo.Create(ctx, m)
}

func (r *hookRepo) SetLocation(ctx context.Context, m *Media) error {
	err := r.privRepo.SetLocation(ctx, m)
	if err == nil && r.afterMove != nil {
		r.afterMove()
	}
	return err
}

// An upload that read the folder as public and finishes after the folder was
// flipped (and its files listed) must still end up private.
func TestUploadInFlightWhileFolderTurnsPrivateEndsUpPrivate(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	bg := context.Background()
	uploadInto(t, svc, "Gallery") // the folder exists and is public
	svc.repo = &hookRepo{privRepo: repo, beforeCreate: func() {
		// Runs after the upload decided "public", before its row exists.
		if _, err := svc.SetFolderPrivate(bg, "Gallery", true, nil, time.Minute); err != nil {
			t.Error(err)
		}
	}}

	m := uploadInto(t, svc, "Gallery")
	got := repo.items[m.ID]
	if !m.Private || !got.Private || got.PublicURL != nil {
		t.Fatalf("upload = private %v, row private %v url %v", m.Private, got.Private, got.PublicURL)
	}
	for _, f := range filesUnder(t, uploads) {
		t.Errorf("public dir holds %s", f)
	}
	if n := len(filesUnder(t, priv)); n < 1+len(m.Variants) {
		t.Errorf("private dir holds %d files", n)
	}
}

// A flip that was superseded by the opposite flip must stop moving files.
func TestSupersededFlipStopsMoving(t *testing.T) {
	svc, repo, _, _ := newPrivateService(t)
	bg := context.Background()
	uploadInto(t, svc, "Gallery")
	uploadInto(t, svc, "Gallery")
	svc.repo = &hookRepo{privRepo: repo, afterMove: func() {
		_ = repo.SetFolderPrivate(bg, "/Gallery", false, nil) // the owner flips back
	}}

	res, err := svc.SetFolderPrivate(bg, "Gallery", true, nil, time.Minute)
	if err != nil || res.Moved != 1 {
		t.Fatalf("res = %+v, err = %v; want the loop to stop after the flag changed", res, err)
	}
}

// publicStatus asks the public /media route (a file server over the public
// store) for a file's address.
func publicStatus(t *testing.T, uploads string, m *Media) int {
	t.Helper()
	if m.PublicURL == nil {
		return http.StatusNotFound // a private file has no public address at all
	}
	rec := httptest.NewRecorder()
	http.StripPrefix("/media/", http.FileServer(http.Dir(uploads))).ServeHTTP(rec, httptest.NewRequest("GET", *m.PublicURL, nil))
	return rec.Code
}

// A move out of a private folder keeps the file private until the owner
// confirms; a move into a private folder takes a public file private.
func TestUpdateMoveKeepsPrivateFilesPrivateUntilConfirmed(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	bg := context.Background()
	if err := repo.SetFolderPrivate(bg, "/Vault", true, nil); err != nil {
		t.Fatal(err)
	}
	a, b := uploadInto(t, svc, "Vault"), uploadInto(t, svc, "Vault")
	if !a.Private || !b.Private {
		t.Fatal("uploads into a private folder are public")
	}
	privFiles := len(filesUnder(t, priv))

	for _, dest := range []string{"Open", "/", ""} {
		for _, m := range []*Media{a, b} {
			if _, err := svc.Update(bg, m.ID, &UpdateMediaInput{Folder: &dest}); !errors.Is(err, ErrMakePublicRequired) {
				t.Fatalf("move to %q = %v, want ErrMakePublicRequired", dest, err)
			}
		}
	}
	for _, m := range []*Media{a, b} {
		got := repo.items[m.ID]
		if !got.Private || got.PublicURL != nil || got.Folder != "/Vault" {
			t.Fatalf("after a refused move: private %v url %v folder %s", got.Private, got.PublicURL, got.Folder)
		}
		if publicStatus(t, uploads, got) == http.StatusOK {
			t.Fatal("a private file answers on its public URL")
		}
	}
	if n := len(filesUnder(t, uploads)); n != 0 {
		t.Errorf("%d files leaked into the public store", n)
	}
	if n := len(filesUnder(t, priv)); n != privFiles {
		t.Errorf("private store holds %d files, want %d", n, privFiles)
	}

	// A move inside private folders keeps the file private without a confirm.
	if err := repo.SetFolderPrivate(bg, "/Vault2", true, nil); err != nil {
		t.Fatal(err)
	}
	vault2 := "Vault2"
	if m, err := svc.Update(bg, a.ID, &UpdateMediaInput{Folder: &vault2}); err != nil || !m.Private {
		t.Fatalf("private to private: %v %+v", err, m)
	}

	// Confirmed: the file goes public, and only then answers on its URL.
	open := "Open"
	m, err := svc.Update(bg, b.ID, &UpdateMediaInput{Folder: &open, MakePublic: true})
	if err != nil || m.Private || m.Folder != "/Open" {
		t.Fatalf("confirmed move: %v %+v", err, m)
	}
	if got := publicStatus(t, uploads, repo.items[b.ID]); got != http.StatusOK {
		t.Errorf("public URL after the confirmed move = %d, want 200", got)
	}

	// Public to private: the file leaves the public store, its URL is gone.
	old := *repo.items[b.ID].PublicURL
	m, err = svc.Update(bg, b.ID, &UpdateMediaInput{Folder: &vault2})
	if err != nil || !m.Private || m.PublicURL != nil {
		t.Fatalf("into a private folder: %v %+v", err, m)
	}
	rec := httptest.NewRecorder()
	http.StripPrefix("/media/", http.FileServer(http.Dir(uploads))).ServeHTTP(rec, httptest.NewRequest("GET", old, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("the old public URL answers %d, want 404", rec.Code)
	}
	if n := len(filesUnder(t, uploads)); n != 0 {
		t.Errorf("%d files stay in the public store", n)
	}
}
