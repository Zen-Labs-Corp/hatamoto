//go:build integration

package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
)

// TestMediaTrash_Integration covers A4 for media: Delete moves an item to Trash with its files,
// access row and avatar links; Restore brings all of it back unchanged; Purge removes the files.
func TestMediaTrash_Integration(t *testing.T) {
	repo := scratchMediaRepo(t)
	svc := NewService(repo, Config{UploadDir: t.TempDir(), BaseURL: "/media", MaxSizeMB: 20}, quiet())
	pool := repo.db.Pool()
	bg := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(bg, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	upload := func(name string, w, h int) *Media {
		t.Helper()
		b := pngBytes(t, w, h)
		m, err := svc.Upload(bg, nil, bytes.NewReader(b), name, "", int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	onDisk := func(rel string) bool {
		_, err := os.Stat(filepath.Join(svc.uploadRoot(), rel))
		return err == nil
	}
	allOnDisk := func(m *Media) bool {
		for _, p := range MediaKeys([]*Media{m}) {
			if !onDisk(p) {
				return false
			}
		}
		return true
	}
	snapshot := func(id uuid.UUID) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(bg, `SELECT to_jsonb(m)::text FROM hatamoto_media m WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	editor := uuid.New()
	exec(`INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, $2, 'editor', 'Trash Editor')`, editor, editor.String()+"@example.test")
	m := upload("trash.png", 1600, 1200)
	if len(m.Variants) == 0 {
		t.Fatal("the upload has no variants")
	}
	alt, credit, folder := "an alt", "a credit", "photos"
	if _, err := svc.Update(bg, m.ID, &UpdateMediaInput{AltText: &alt, Credit: &credit, Folder: &folder}); err != nil {
		t.Fatal(err)
	}
	acc := NewAccessIndex(repo.db, false)
	if err := acc.Set(bg, m.ID, entity.Access{Level: entity.LevelMembers}); err != nil {
		t.Fatal(err)
	}
	author := uuid.New()
	exec(`INSERT INTO hatamoto_authors (id, slug, name, avatar_media_id) VALUES ($1, $2, 'Author', $3)`, author, "a-"+author.String(), m.ID)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_authors WHERE id = $1`, author) })
	before := snapshot(m.ID)
	full, err := svc.Get(bg, m.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Delete: the item is gone for every reader, its files stay and the Trash list shows it.
	if err := svc.Delete(database.WithUser(bg, editor), m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(bg, m.ID); !errors.Is(err, ErrMediaNotFound) {
		t.Fatalf("Get after Delete = %v, want ErrMediaNotFound", err)
	}
	if !allOnDisk(full) {
		t.Fatal("Delete removed files")
	}
	if n := count(`SELECT count(*) FROM hatamoto_media_access WHERE media_id = $1`, m.ID); n != 0 {
		t.Fatalf("access rows after Delete = %d", n)
	}
	list, err := svc.ListTrashed(bg, nil, 10)
	if err != nil || len(list) != 1 || list[0].ID != m.ID || list[0].Name != "trash.png" ||
		list[0].TrashedBy == nil || *list[0].TrashedBy != editor || list[0].TrashedByName != "Trash Editor" {
		t.Fatalf("ListTrashed = %+v, %v", list, err)
	}
	keys, err := repo.ReferencedKeys(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range MediaKeys([]*Media{full}) {
		if _, ok := keys[k]; !ok {
			t.Fatalf("ReferencedKeys lacks %s", k)
		}
	}

	// Restore: every column, the access row and the avatar come back.
	back, err := svc.Restore(bg, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != m.ID || len(back.Variants) != len(m.Variants) {
		t.Fatalf("Restore = %+v", back)
	}
	if got := snapshot(m.ID); got != before {
		t.Fatalf("row after Restore differs:\n%s\n%s", got, before)
	}
	if n := count(`SELECT count(*) FROM hatamoto_media_access WHERE media_id = $1 AND access->>'level' = 'members'`, m.ID); n != 1 {
		t.Fatalf("access rows after Restore = %d", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_authors WHERE id = $1 AND avatar_media_id = $2`, author, m.ID); n != 1 {
		t.Fatal("avatar link did not come back")
	}
	if n := count(`SELECT count(*) FROM hatamoto_media_trash`); n != 0 {
		t.Fatalf("trash rows after Restore = %d", n)
	}

	// Delete again, then Purge: the files go and the trash row too.
	if err := svc.Delete(bg, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, m.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range MediaKeys([]*Media{full}) {
		if onDisk(p) {
			t.Fatalf("%s survived Purge", p)
		}
	}
	if n := count(`SELECT count(*) FROM hatamoto_media_trash`); n != 0 {
		t.Fatalf("trash rows after Purge = %d", n)
	}
	if err := svc.Purge(bg, m.ID); !errors.Is(err, ErrMediaNotFound) {
		t.Fatalf("second Purge = %v, want ErrMediaNotFound", err)
	}

	// A file kept history still refers to survives Purge.
	svc.SetFileRefs(history.NewStore(repo.db).MediaReferenced)
	kept := upload("kept.png", 640, 480)
	exec(`INSERT INTO hatamoto_site_config (id, company_name, logo_url) VALUES (true, 'x', $1)
		ON CONFLICT (id) DO UPDATE SET logo_url = EXCLUDED.logo_url`, "/media/"+kept.StoragePath)
	if err := svc.Delete(bg, kept.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, kept.ID); err != nil {
		t.Fatal(err)
	}
	if !allOnDisk(kept) {
		t.Fatal("Purge removed files kept history uses")
	}
}
