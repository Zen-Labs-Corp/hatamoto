package media

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// privRepo is fakeRepo plus the PrivateRepository capability, in memory.
type privRepo struct {
	fakeRepo
	private map[string]bool // lower(folder without slash) -> flag
}

func fkey(folder string) string { return strings.ToLower(strings.TrimPrefix(folder, "/")) }

func (r *privRepo) FolderPrivate(_ context.Context, folder string) (bool, error) {
	return r.private[fkey(folder)], nil
}

func (r *privRepo) SetFolderPrivate(_ context.Context, folder string, private bool, _ *uuid.UUID) error {
	if r.private == nil {
		r.private = map[string]bool{}
	}
	r.private[fkey(folder)] = private
	return nil
}

func (r *privRepo) FolderIDs(_ context.Context, folder string, private bool) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for id, m := range r.items {
		if fkey(m.Folder) == fkey(folder) && m.Private == private {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (r *privRepo) SetLocation(_ context.Context, m *Media) error {
	old, ok := r.items[m.ID]
	if !ok {
		return ErrMediaNotFound
	}
	old.Private, old.StoragePath, old.Filename, old.PublicURL, old.Variants = m.Private, m.StoragePath, m.Filename, m.PublicURL, m.Variants
	return nil
}

func (r *privRepo) ReferencedPrivateKeys(context.Context) (map[string]struct{}, error) {
	keys := map[string]struct{}{}
	for _, m := range r.items {
		if m.Private {
			for _, k := range MediaKeys([]*Media{m}) {
				keys[k] = struct{}{}
			}
		}
	}
	return keys, nil
}

// newPrivateService returns a local service whose private root is a sibling
// of the upload dir.
func newPrivateService(t *testing.T) (*Service, *privRepo, string, string) {
	t.Helper()
	base := t.TempDir()
	repo := &privRepo{}
	uploads, priv := filepath.Join(base, "uploads"), filepath.Join(base, "private", "media")
	svc := NewService(repo, Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 10, PrivateDir: priv}, slog.Default())
	return svc, repo, uploads, priv
}

func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUploadInFolderPrivateWritesOnlyPrivately(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	bg := context.Background()
	if err := repo.SetFolderPrivate(bg, "/Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	data := pngBytes(t, 1400, 900)
	m, err := svc.UploadInFolder(bg, nil, bytes.NewReader(data), "a.png", "Secret", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private || m.PublicURL != nil || m.Folder != "/Secret" {
		t.Fatalf("row = private %v url %v folder %q", m.Private, m.PublicURL, m.Folder)
	}
	if len(m.Variants) == 0 {
		t.Fatal("no variants were made")
	}
	got := filesUnder(t, priv)
	if len(got) != 1+len(m.Variants) {
		t.Fatalf("private root holds %v, want the original and %d variants", got, len(m.Variants))
	}
	for _, v := range m.Variants {
		if v.URL != "" {
			t.Errorf("variant %s has URL %q", v.Size, v.URL)
		}
		if _, err := os.Stat(filepath.Join(priv, v.Path)); err != nil {
			t.Errorf("variant %s is not in the private root: %v", v.Size, err)
		}
	}
	for _, name := range []string{"_thumbnail", "_medium", "_large"} {
		if !anyContains(got, name) {
			t.Errorf("no %s copy in %v", name, got)
		}
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public upload dir holds %v", left)
	}
	if repo.items[m.ID] == nil || !repo.items[m.ID].Private {
		t.Fatal("stored row is not private")
	}
}

func anyContains(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestUploadInFolderPublicFolderStaysPublic(t *testing.T) {
	svc, _, uploads, priv := newPrivateService(t)
	data := pngBytes(t, 40, 40)
	for _, folder := range []string{"", "/", "Photos"} {
		m, err := svc.UploadInFolder(context.Background(), nil, bytes.NewReader(data), "a.png", folder, int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if m.Private || m.PublicURL == nil || !strings.HasPrefix(*m.PublicURL, "/media/") {
			t.Fatalf("folder %q: private %v url %v", folder, m.Private, m.PublicURL)
		}
	}
	if len(filesUnder(t, uploads)) == 0 || len(filesUnder(t, priv)) != 0 {
		t.Fatalf("public %v private %v", filesUnder(t, uploads), filesUnder(t, priv))
	}
}

func TestUploadInFolderPrivateUnavailableWritesNothing(t *testing.T) {
	base := t.TempDir()
	repo := &privRepo{}
	uploads := filepath.Join(base, "uploads")
	// A private root inside the upload dir is refused.
	svc := NewService(repo, Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 10,
		PrivateDir: filepath.Join(uploads, "nested")}, slog.Default())
	_ = repo.SetFolderPrivate(context.Background(), "/Secret", true, nil)
	data := pngBytes(t, 40, 40)
	_, err := svc.UploadInFolder(context.Background(), nil, bytes.NewReader(data), "a.png", "Secret", int64(len(data)))
	if !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("upload dir holds %v", left)
	}
	if len(repo.items) != 0 {
		t.Fatal("a row was created")
	}
	// No private storage configured at all behaves the same.
	svc = NewService(repo, Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 10}, slog.Default())
	if _, err := svc.UploadInFolder(context.Background(), nil, bytes.NewReader(data), "a.png", "Secret", int64(len(data))); !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("unconfigured err = %v", err)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("upload dir holds %v", left)
	}
}
