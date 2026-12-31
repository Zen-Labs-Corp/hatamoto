//go:build integration

package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

func TestRestoreMetaTx(t *testing.T) {
	repo := scratchMediaRepo(t)
	user := uuid.New()
	ctx := database.WithUser(context.Background(), user)
	pool := repo.db.Pool()

	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media
		(id, filename, original_filename, mime_type, file_size, storage_path, public_url, width, height, variants, alt_text, caption, credit, folder)
		VALUES ($1, 'f.png', 'f.png', 'image/png', 1234, 'f.png', '/media/f.png', 640, 480, '[]', 'old alt', 'old caption', 'old credit', '/old')`, id); err != nil {
		t.Fatal(err)
	}
	var base time.Time
	if err := pool.QueryRow(ctx, `SELECT updated_at FROM hatamoto_media WHERE id = $1`, id).Scan(&base); err != nil {
		t.Fatal(err)
	}
	files := func() string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT filename || '|' || public_url || '|' || width || '|' || height || '|' || variants::text || '|' || file_size FROM hatamoto_media WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	filesBefore := files()
	restore := func(m Meta, b time.Time) error {
		return database.InTx(ctx, pool, func(tx pgx.Tx) error { return RestoreMetaTx(ctx, tx, id, m, b) })
	}

	// A stale base writes nothing.
	want := Meta{AltText: "new alt", Caption: "new caption", Credit: "new credit"}
	if err := restore(want, base.Add(-time.Second)); !errors.Is(err, ErrMetaMoved) {
		t.Fatalf("stale base: %v, want ErrMetaMoved", err)
	}
	var alt string
	if err := pool.QueryRow(ctx, `SELECT alt_text FROM hatamoto_media WHERE id = $1`, id).Scan(&alt); err != nil || alt != "old alt" {
		t.Fatalf("alt after a refused restore = %q, %v", alt, err)
	}

	if err := restore(want, base); err != nil {
		t.Fatal(err)
	}
	var got Meta
	if err := pool.QueryRow(ctx, `SELECT alt_text, caption, credit FROM hatamoto_media WHERE id = $1`, id).Scan(&got.AltText, &got.Caption, &got.Credit); err != nil || got != want {
		t.Fatalf("meta = %+v, %v; want %+v", got, err, want)
	}
	var folder string
	if err := pool.QueryRow(ctx, `SELECT folder FROM hatamoto_media WHERE id = $1`, id).Scan(&folder); err != nil || folder != "/old" {
		t.Fatalf("folder = %q, %v; a restore must not write it", folder, err)
	}
	if after := files(); after != filesBefore {
		t.Fatalf("file columns changed: %q -> %q", filesBefore, after)
	}

	var actor *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT changed_by FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1 AND valid_to IS NULL`, id.String()).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor == nil || *actor != user {
		t.Fatalf("changed_by = %v, want %v", actor, user)
	}

	if err := restore(want, base); !errors.Is(err, ErrMetaMoved) {
		t.Fatalf("reused base: %v, want ErrMetaMoved", err)
	}
	if err := database.InTx(ctx, pool, func(tx pgx.Tx) error { return RestoreMetaTx(ctx, tx, uuid.New(), want, base) }); !errors.Is(err, ErrMediaNotFound) {
		t.Fatalf("missing id: %v, want ErrMediaNotFound", err)
	}
}
