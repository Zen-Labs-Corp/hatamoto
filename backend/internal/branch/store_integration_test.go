//go:build integration

package branch

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	_ "github.com/jackc/pgx/v5/stdlib"

	"database/sql"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/migrations"
)

// scratchStore migrates an empty database next to DATABASE_URL and returns a
// store on it, a pool for SQL and an owner user.
func scratchStore(t *testing.T) (*Store, *pgxpool.Pool, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	name := "hm_br_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create scratch db: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	raw, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, raw, migrations.FS, goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := database.New(ctx, config.DatabaseConfig{URL: u.String(), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	owner := uuid.New()
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, 'ed@example.test', 'editor', 'Ed')`, owner); err != nil {
		t.Fatal(err)
	}
	eng := &changeset.Engine{DB: db, Writers: map[changeset.Kind]changeset.KindWriter{changeset.KindEntity: changeset.EntityWriter{}}}
	return &Store{DB: db, Engine: eng}, db.Pool(), owner
}

func TestBranchCap(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	var first *Branch
	for i := range MaxOpen {
		b, err := s.Create(ctx, "branch "+string(rune('a'+i)), owner, "ed@example.test")
		if err != nil {
			t.Fatalf("branch %d: %v", i, err)
		}
		if first == nil {
			first = b
		}
	}
	_, err := s.Create(ctx, "one too many", owner, "ed@example.test")
	if !errors.Is(err, ErrCapReached) || !strings.Contains(err.Error(), "20") {
		t.Fatalf("21st branch = %v, want ErrCapReached naming 20", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_branches SET status = 'merged', merged_at = now() WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "one too many", owner, "ed@example.test"); err != nil {
		t.Fatalf("create after a merge: %v", err)
	}
	open, err := s.List(ctx, false)
	if err != nil || len(open) != MaxOpen {
		t.Fatalf("open list = %d (%v), want %d", len(open), err, MaxOpen)
	}
	all, err := s.List(ctx, true)
	if err != nil || len(all) != MaxOpen+1 || all[len(all)-1].Status != StatusMerged {
		t.Fatalf("full list = %d (%v), want %d with the merged one last", len(all), err, MaxOpen+1)
	}
}

func TestBranchNameUniqueAmongOpen(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	a, err := s.Create(ctx, "  Spring Sale ", owner, "ed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Spring Sale" || a.OwnerName != "Ed" || a.Status != StatusOpen || a.ChangesetID == 0 {
		t.Fatalf("branch = %+v", a)
	}
	if _, err := s.Create(ctx, "spring sale", owner, "ed@example.test"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("same name in another case = %v, want ErrNameTaken", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", 81)} {
		if _, err := s.Create(ctx, bad, owner, "ed@example.test"); !errors.Is(err, ErrInvalidName) {
			t.Errorf("name %q = %v, want ErrInvalidName", bad, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_branches SET status = 'discarded', discarded_at = now() WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Spring Sale", owner, "ed@example.test"); err != nil {
		t.Fatalf("the name of a discarded branch is free again: %v", err)
	}
	if _, err := s.Get(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get of a missing branch = %v", err)
	}
}

func TestBranchCreateWritesAuditRow(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	b, err := s.Create(ctx, "audited", owner, "ed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var actor string
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(max(actor), '') FROM hatamoto_admin_audit WHERE action = 'branch.create' AND target = $1`, b.ID.String()).Scan(&n, &actor); err != nil {
		t.Fatal(err)
	}
	if n != 1 || actor != "ed@example.test" {
		t.Fatalf("audit rows = %d actor %q, want 1 by the owner", n, actor)
	}
}

func TestBranchSaveRefusesClosed(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	b, err := s.Create(ctx, "to close", owner, "ed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	item := changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: "n1", Payload: []byte(`{"name":"N"}`)}
	saved, err := s.Save(ctx, b.ID, changeset.BranchSave{Item: item, By: owner})
	if err != nil || saved.Rev != 1 {
		t.Fatalf("save on an open branch = %+v (%v)", saved, err)
	}
	if items, err := s.Items(ctx, b.ID); err != nil || len(items) != 1 {
		t.Fatalf("items = %d (%v)", len(items), err)
	}
	if got, err := s.Item(ctx, b.ID, changeset.KindEntity, "n1"); err != nil || got == nil || got.Rev != 1 {
		t.Fatalf("item = %+v (%v)", got, err)
	}
	if marks, err := s.Marks(ctx, b.ID, changeset.KindEntity); err != nil || marks["n1"] != "new" {
		t.Fatalf("marks = %v (%v)", marks, err)
	}
	if got, _ := s.Get(ctx, b.ID); got.Changes != 1 {
		t.Fatalf("Changes = %d, want 1", got.Changes)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_branches SET status = 'discarded', discarded_at = now() WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, b.ID, changeset.BranchSave{Item: item, Token: "1", By: owner}); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("save on a discarded branch = %v, want ErrNotOpen", err)
	}
}

func TestStoreConflictsOnlyOpen(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	b, err := s.Create(ctx, "conflicts", owner, "ed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	var schemaID, entityID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_entity_schemas (name, slug, schema) VALUES ('T', 't', '{"type":"object"}') RETURNING id`).Scan(&schemaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug) VALUES ($1, 'N', 'n') RETURNING id`, schemaID).Scan(&entityID); err != nil {
		t.Fatal(err)
	}
	item := changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: entityID.String(), Payload: []byte(`{"schema":"t","name":"N2","slug":"n"}`)}
	saved, err := s.Save(ctx, b.ID, changeset.BranchSave{Item: item, By: owner})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := s.Conflicts(ctx, b.ID); err != nil || len(list) != 0 {
		t.Fatalf("conflicts before live moved = %v (%v)", list, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, entityID); err != nil {
		t.Fatal(err)
	}
	list, err := s.Conflicts(ctx, b.ID)
	if err != nil || len(list) != 1 || list[0].Reasons[0] != changeset.ConflictLiveChanged {
		t.Fatalf("conflicts = %+v (%v), want one live_changed", list, err)
	}
	kept, err := s.Rebase(ctx, b.ID, changeset.KindEntity, entityID.String(), saved.Token(), list[0].LiveToken, owner)
	if err != nil || kept.Rev != saved.Rev+1 {
		t.Fatalf("rebase = %+v (%v)", kept, err)
	}
	if list, err := s.Conflicts(ctx, b.ID); err != nil || len(list) != 0 {
		t.Fatalf("conflicts after keep = %v (%v)", list, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_branches SET status = 'merged', merged_at = now() WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Conflicts(ctx, b.ID); err != nil || list != nil {
		t.Fatalf("conflicts of a merged branch = %v (%v), want nil", list, err)
	}
	if _, err := s.Rebase(ctx, b.ID, changeset.KindEntity, entityID.String(), kept.Token(), "", owner); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("rebase on a merged branch = %v, want ErrNotOpen", err)
	}
}

// TestStoreInReviewCountsAsActive checks that a branch in review holds its name and a cap slot, takes no saves and still reports conflicts.
func TestStoreInReviewCountsAsActive(t *testing.T) {
	ctx := context.Background()
	s, pool, owner := scratchStore(t)
	b, err := s.Create(ctx, "Review", owner, "ed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	var schemaID, entityID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_entity_schemas (name, slug, schema) VALUES ('T', 't', '{"type":"object"}') RETURNING id`).Scan(&schemaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug) VALUES ($1, 'N', 'n') RETURNING id`, schemaID).Scan(&entityID); err != nil {
		t.Fatal(err)
	}
	item := changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: entityID.String(), Payload: []byte(`{"schema":"t","name":"N2","slug":"n"}`)}
	saved, err := s.Save(ctx, b.ID, changeset.BranchSave{Item: item, By: owner})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, entityID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_branches SET status = 'in_review' WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(ctx, false); err != nil || len(list) != 1 || list[0].Status != StatusInReview {
		t.Fatalf("List(false) = %+v (%v), want the branch in review", list, err)
	}
	if _, err := s.Create(ctx, "REVIEW", owner, "ed@example.test"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("same name in another case = %v, want ErrNameTaken", err)
	}
	for i := 0; i < MaxOpen-1; i++ {
		if _, err := s.Create(ctx, "fill "+strings.Repeat("x", i+1), owner, "ed@example.test"); err != nil {
			t.Fatalf("fill %d: %v", i, err)
		}
	}
	if _, err := s.Create(ctx, "one too many", owner, "ed@example.test"); !errors.Is(err, ErrCapReached) {
		t.Fatalf("create past the cap = %v, want ErrCapReached", err)
	}
	if _, err := s.Save(ctx, b.ID, changeset.BranchSave{Item: item, Token: saved.Token(), By: owner}); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("save on a branch in review = %v, want ErrNotOpen", err)
	}
	if _, err := s.Rebase(ctx, b.ID, changeset.KindEntity, entityID.String(), saved.Token(), "", owner); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("rebase on a branch in review = %v, want ErrNotOpen", err)
	}
	if list, err := s.Conflicts(ctx, b.ID); err != nil || len(list) != 1 {
		t.Fatalf("conflicts of a branch in review = %v (%v), want one", list, err)
	}
}
