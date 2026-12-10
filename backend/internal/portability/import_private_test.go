//go:build integration

package portability

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedPrivateArchive(t *testing.T) []byte {
	t.Helper()
	ctx := context.Background()
	src := scratchPool(t)
	pub, priv := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(pub, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pub, "p", "open.png"), []byte(pngMagic+"body"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(priv, "q"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(priv, "q", "closed.pdf"), []byte("%PDF-1.4 secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		name, path string
		private    bool
	}{{"open.png", "p/open.png", false}, {"closed.pdf", "q/closed.pdf", true}} {
		if _, err := src.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, private)
			VALUES ($1, $1, 'application/octet-stream', 1, $2, $3)`, r.name, r.path, r.private); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := src.Exec(ctx, `INSERT INTO hatamoto_media_folders (name, private) VALUES ('/Clients', true)`); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := Export(ctx, src, &buf, ExportOptions{MediaDir: pub, PrivateDir: priv}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Export then import: private bytes land in the private root, public ones in
// the media dir, and the private row and folder come back.
func TestImportPutsPrivateMediaInPrivateRoot(t *testing.T) {
	ctx := context.Background()
	archive := seedPrivateArchive(t)
	dst := scratchPool(t)
	pub, priv := t.TempDir(), filepath.Join(t.TempDir(), "private", "media")
	res, err := Import(ctx, dst, bytes.NewReader(archive), ImportOptions{MediaDir: pub, PrivateDir: priv})
	if err != nil {
		t.Fatal(err)
	}
	if res.MediaFiles != 2 {
		t.Errorf("media files = %d, want 2", res.MediaFiles)
	}
	b, err := os.ReadFile(filepath.Join(priv, "q", "closed.pdf"))
	if err != nil || !strings.Contains(string(b), "secret") {
		t.Fatalf("private file = %q, %v", b, err)
	}
	if fi, _ := os.Stat(priv); fi == nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("private root = %v, want mode 0700", fi)
	}
	if _, err := os.Stat(filepath.Join(pub, "q", "closed.pdf")); err == nil {
		t.Error("a private file reached the public media dir")
	}
	if _, err := os.Stat(filepath.Join(pub, "p", "open.png")); err != nil {
		t.Errorf("public file missing: %v", err)
	}
	var private bool
	if err := dst.QueryRow(ctx, `SELECT private FROM hatamoto_media WHERE filename = 'closed.pdf'`).Scan(&private); err != nil || !private {
		t.Errorf("private flag = %v, %v", private, err)
	}
	var folders int
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM hatamoto_media_folders WHERE private`).Scan(&folders); err != nil || folders != 1 {
		t.Errorf("private folders = %d, %v", folders, err)
	}
}

// With no private storage the import refuses, and writes no file anywhere.
func TestImportRefusesPrivateMediaWithoutPrivateStorage(t *testing.T) {
	archive := seedPrivateArchive(t)
	pub := t.TempDir()
	_, err := Import(context.Background(), scratchPool(t), bytes.NewReader(archive), ImportOptions{MediaDir: pub})
	if err == nil || !strings.Contains(err.Error(), "private storage is not available") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(pub); len(entries) != 0 {
		t.Errorf("files left in the media dir: %v", entries)
	}
}
