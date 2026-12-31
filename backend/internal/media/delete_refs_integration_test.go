//go:build integration

package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"hatamoto.dev/core/internal/history"
)

// A file kept history still uses survives Purge; the item's own media_meta
// history does not keep it.
func TestDeleteRefsKeepFilesUsedByHistory(t *testing.T) {
	repo := scratchMediaRepo(t)
	svc := NewService(repo, Config{UploadDir: t.TempDir(), BaseURL: "/media", MaxSizeMB: 20}, quiet())
	svc.SetFileRefs(history.NewStore(repo.db).MediaReferenced)
	bg := context.Background()
	upload := func(name string, w, h int) *Media {
		b := pngBytes(t, w, h)
		m, err := svc.Upload(bg, nil, bytes.NewReader(b), name, "", int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	onDisk := func(m *Media) bool {
		_, err := os.Stat(filepath.Join(svc.uploadRoot(), m.StoragePath))
		return err == nil
	}
	a, b := upload("a.png", 640, 480), upload("b.png", 800, 600)
	if !onDisk(a) || !onDisk(b) {
		t.Fatal("uploads missing on disk")
	}
	if _, err := repo.db.Pool().Exec(bg, `INSERT INTO hatamoto_site_config (id, company_name, logo_url) VALUES (true, 'x', $1)
		ON CONFLICT (id) DO UPDATE SET logo_url = EXCLUDED.logo_url`, "/media/"+a.StoragePath); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(bg, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(bg, a.ID); err == nil {
		t.Fatal("row A still there")
	}
	if !onDisk(a) {
		t.Fatal("file referenced by history was removed")
	}
	for _, v := range a.Variants {
		if _, err := os.Stat(filepath.Join(svc.uploadRoot(), v.Path)); err != nil {
			t.Fatalf("variant %s removed: %v", v.Path, err)
		}
	}
	if err := svc.Delete(bg, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, b.ID); err != nil {
		t.Fatal(err)
	}
	if onDisk(b) {
		t.Fatal("unreferenced file kept")
	}

	svc.SetFileRefs(func(context.Context, string, []string) (bool, error) { return false, errors.New("boom") })
	c := upload("c.png", 640, 480)
	if err := svc.Delete(bg, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, c.ID); err != nil {
		t.Fatal(err)
	}
	if !onDisk(c) {
		t.Fatal("files removed despite check error")
	}
}
