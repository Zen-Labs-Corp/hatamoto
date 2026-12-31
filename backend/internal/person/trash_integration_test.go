//go:build integration

package person

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
)

// A person in Trash is gone from People and from the profile link, and its
// user can get a fresh profile; a restore brings the person back without the login.
func TestTrashedPersonLeavesPeopleAndProfile(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: 30 * time.Minute, MaxConnIdleTime: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	s := NewPoolStore(db.Pool())
	schemaID, err := s.SchemaID(ctx)
	if err != nil {
		t.Skip(err)
	}
	slug := "trashp-" + uuid.NewString()[:8]
	var pid, uid uuid.UUID = uuid.Nil, uuid.New()
	if err := db.Pool().QueryRow(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes)
		VALUES ($1, 'Trashed Tess', $2, 'published', '{}'::jsonb) RETURNING id`, schemaID, slug).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, name) VALUES ($1, $2, 'u')`, uid, slug+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_entities WHERE id = $1`, pid)
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_users WHERE id = $1`, uid)
	})
	if err := s.Link(ctx, uid, pid); err != nil {
		t.Fatal(err)
	}
	repo := entity.NewPostgresEntityRepository(db)
	if err := repo.Trash(ctx, pid, nil); err != nil {
		t.Fatal(err)
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.ID == pid {
			t.Error("a trashed person is listed in People")
		}
	}
	if _, err := s.Get(ctx, pid); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get trashed = %v, want ErrNotFound", err)
	}
	if _, err := s.ForUser(ctx, uid); !errors.Is(err, ErrNotFound) {
		t.Errorf("ForUser after the person was trashed = %v, want ErrNotFound", err)
	}
	if err := s.Link(ctx, uid, pid); !errors.Is(err, ErrNotFound) {
		t.Errorf("Link to a trashed person = %v, want ErrNotFound", err)
	}

	if _, err := repo.Restore(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, pid); err != nil {
		t.Errorf("Get after restore = %v", err)
	}
	if _, err := s.ForUser(ctx, uid); !errors.Is(err, ErrNotFound) {
		t.Errorf("a restored person got its login back: %v", err)
	}
}
