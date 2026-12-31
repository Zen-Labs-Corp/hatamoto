//go:build integration

package trash

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"encoding/json/jsontext"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/authzctx"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/siteconfig"
)

// TestTrashPurgeExpired_Integration covers A3: PurgeExpired removes what stayed in Trash past the
// retention, entries with their versions and media with their files, and leaves the rest; Empty is
// for an owner only.
func TestTrashPurgeExpired_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := database.New(ctx, config.DatabaseConfig{
		URL: dsn, MaxConnections: 6, MinConnections: 1,
		MaxConnLifetime: 30 * time.Minute, MaxConnIdleTime: 5 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	exec(`DELETE FROM hatamoto_media_trash`)
	exec(`DELETE FROM hatamoto_entities WHERE status = 'trashed'`)
	if count(`SELECT count(*) FROM hatamoto_site_config`) == 0 {
		exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Trash IT')`)
	}

	uploads := t.TempDir()
	schemaRepo := entity.NewPostgresSchemaRepository(db)
	ents := entity.NewService(schemaRepo, entity.NewPostgresEntityRepository(db), logger)
	meds := media.NewService(media.NewPostgresRepository(db), media.Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 20}, logger)
	sc := siteconfig.NewStore(db, logger)
	svc := New(ents, meds, sc, logger)

	schemaID := uuid.New()
	slug := "trashpurge-" + schemaID.String()[:8]
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}','{}')`, schemaID, slug)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_entities WHERE schema_id = $1`, schemaID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, schemaID)
	})
	mkEntry := func(name string) uuid.UUID {
		t.Helper()
		e, err := ents.CreateEntity(ctx, nil, &entity.CreateEntityInput{SchemaID: schemaID, Name: name, Slug: name + "-" + uuid.NewString()[:6], Attributes: jsontext.Value(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		attrs := jsontext.Value(`{"v":1}`)
		if _, err := ents.UpdateEntity(ctx, e.ID, nil, &entity.UpdateEntityInput{Attributes: &attrs}); err != nil {
			t.Fatal(err)
		}
		if err := ents.DeleteEntity(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	backdateEntry := func(id uuid.UUID, days int) {
		exec(`UPDATE hatamoto_entities SET trashed_at = now() - make_interval(days => $2) WHERE id = $1`, id, days)
	}
	files := func() (n int) {
		_ = filepath.WalkDir(uploads, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for x := range 40 {
		img.Set(x, 0, color.RGBA{uint8(x), 0, 0, 255})
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	mkMedia := func() uuid.UUID {
		t.Helper()
		m, err := meds.Upload(ctx, nil, bytes.NewReader(pngBuf.Bytes()), "p.png", "", int64(pngBuf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		if err := meds.Delete(ctx, m.ID); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}

	if err := sc.SetTrashRetentionDays(ctx, 30); err != nil {
		t.Fatal(err)
	}
	oldEntry, youngEntry, oldMedia := mkEntry("old"), mkEntry("young"), mkMedia()
	backdateEntry(oldEntry, 31)
	backdateEntry(youngEntry, 29)
	exec(`UPDATE hatamoto_media_trash SET trashed_at = now() - interval '31 days' WHERE id = $1`, oldMedia)
	oldVersions := count(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, oldEntry)
	if oldVersions == 0 || files() == 0 {
		t.Fatalf("setup: versions %d, files %d", oldVersions, files())
	}

	n, err := svc.PurgeExpired(authzctx.With(ctx, authzsubject.ForSession(uuid.NewString(), "editor")))
	if err != nil || n != 2 {
		t.Fatalf("PurgeExpired = %d, %v; want 2", n, err)
	}
	if count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, oldEntry) != 0 ||
		count(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, oldEntry) != 0 {
		t.Fatal("the old entry or its versions are still there")
	}
	if count(`SELECT count(*) FROM hatamoto_media_trash WHERE id = $1`, oldMedia) != 0 || files() != 0 {
		t.Fatalf("the old media is still there: files %d", files())
	}
	if count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND status = 'trashed'`, youngEntry) != 1 {
		t.Fatal("the young entry left Trash")
	}

	if err := sc.SetTrashRetentionDays(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PurgeExpired(ctx); err != nil || n != 1 {
		t.Fatalf("PurgeExpired after 7 days = %d, %v; want 1", n, err)
	}
	if count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, youngEntry) != 0 {
		t.Fatal("the young entry survived the shorter retention")
	}

	entry, med := mkEntry("empty"), mkMedia()
	editor := authzctx.With(ctx, authzsubject.ForSession(uuid.NewString(), "editor"))
	if n, err := svc.Empty(editor); !errors.Is(err, ErrOwnerOnly) || n != 0 {
		t.Fatalf("Empty as editor = %d, %v", n, err)
	}
	if count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, entry) != 1 ||
		count(`SELECT count(*) FROM hatamoto_media_trash WHERE id = $1`, med) != 1 {
		t.Fatal("a refused Empty removed something")
	}
	owner := authzctx.With(ctx, authzsubject.ForSession(uuid.NewString(), "owner"))
	if n, err := svc.Empty(owner); err != nil || n != 2 {
		t.Fatalf("Empty as owner = %d, %v; want 2", n, err)
	}
	if count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, entry) != 0 ||
		count(`SELECT count(*) FROM hatamoto_media_trash WHERE id = $1`, med) != 0 || files() != 0 {
		t.Fatal("Empty left something behind")
	}
}
