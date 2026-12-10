//go:build integration

package portability

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// A content export with one public and one private row carries the public
// files under media/ and the private ones, variants included, under
// private-media/; the folders table travels; the counters include both.
func TestExportCarriesPrivateMedia(t *testing.T) {
	ctx := context.Background()
	pool := scratchPool(t)
	pub, priv := t.TempDir(), t.TempDir()
	writeFile(t, pub, "p/open.png")
	writeFile(t, priv, "q/closed.pdf")
	writeFile(t, priv, "q/closed-thumb.webp")
	for _, r := range []struct {
		name, path, variant string
		private             bool
	}{
		{"open.png", "p/open.png", "", false},
		{"closed.pdf", "q/closed.pdf", "q/closed-thumb.webp", true},
	} {
		variants := `[]`
		if r.variant != "" {
			variants = `[{"path":"` + r.variant + `","size":"thumbnail"}]`
		}
		if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, variants, private)
			VALUES ($1, $1, 'application/octet-stream', 1, $2, $3::jsonb, $4)`, r.name, r.path, variants, r.private); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media_folders (name, private) VALUES ('/Clients', true)`); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	man, err := Export(ctx, pool, &buf, ExportOptions{MediaDir: pub, PrivateDir: priv})
	if err != nil {
		t.Fatal(err)
	}
	entries := archiveEntries(t, buf.Bytes())
	for _, name := range []string{"media/p/open.png", "private-media/q/closed.pdf", "private-media/q/closed-thumb.webp"} {
		if _, ok := entries[name]; !ok {
			t.Errorf("archive lacks %s", name)
		}
	}
	for name := range entries {
		if strings.HasPrefix(name, "media/q/") || strings.HasPrefix(name, "private-media/p/") {
			t.Errorf("file in the wrong tree: %s", name)
		}
	}
	if man.MediaFiles != 3 || man.MediaMissing != 0 {
		t.Errorf("manifest = %+v, want 3 files and none missing", man)
	}
	if !strings.Contains(string(entries[dataPrefix+"hatamoto_media_folders"+dataSuffix]), "/Clients") {
		t.Error("the folders table is not exported")
	}
}

// With no private store available, a private row's files count as missing.
func TestExportPrivateWithoutStoreIsMissing(t *testing.T) {
	ctx := context.Background()
	pool := scratchPool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, private)
		VALUES ('a.pdf', 'a.pdf', 'application/pdf', 1, 'q/a.pdf', true)`); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	man, err := Export(ctx, pool, &buf, ExportOptions{MediaDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if man.MediaFiles != 0 || man.MediaMissing != 1 {
		t.Errorf("manifest = %+v", man)
	}
}
