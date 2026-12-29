//go:build integration

package redirect

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// Creating, updating and deleting a redirect as a signed-in user stamps that
// user on the redirect history rows; a create with no user records none.
func TestHistoryActor_Redirect_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	bg := context.Background()
	db, err := database.New(bg, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool()
	repo := NewRepository(db)
	actor := uuid.New()
	ctx := database.WithUser(bg, actor)
	tag := uuid.NewString()[:8]

	rd, err := repo.CreateRedirect(ctx, &CreateRedirectInput{SourcePath: "/actor-it-" + tag, TargetURL: "/to-" + tag, StatusCode: 301})
	if err != nil {
		t.Fatal(err)
	}
	job, err := repo.CreateRedirect(bg, &CreateRedirectInput{SourcePath: "/job-it-" + tag, TargetURL: "/to-" + tag, StatusCode: 301})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(bg, `DELETE FROM hatamoto_redirects WHERE id = ANY($1)`, []uuid.UUID{rd.ID, job.ID})
		_, _ = pool.Exec(bg, `DELETE FROM hatamoto_history WHERE kind = 'redirect' AND object_id = ANY($1)`,
			[]string{rd.ID.String(), job.ID.String()})
	})

	changedBy := func(id uuid.UUID) *uuid.UUID {
		t.Helper()
		var got *uuid.UUID
		if err := pool.QueryRow(bg, `SELECT changed_by FROM hatamoto_history
			WHERE kind = 'redirect' AND object_id = $1 AND valid_to IS NULL`, id.String()).Scan(&got); err != nil {
			t.Fatalf("open redirect history row: %v", err)
		}
		return got
	}
	if got := changedBy(rd.ID); got == nil || *got != actor {
		t.Fatalf("create: changed_by = %v, want %s", got, actor)
	}
	if got := changedBy(job.ID); got != nil {
		t.Fatalf("background create: changed_by = %s, want NULL", got)
	}

	other := uuid.New()
	target := "/moved-" + tag
	if _, err := repo.UpdateRedirect(database.WithUser(bg, other), rd.ID, &UpdateRedirectInput{TargetURL: &target}); err != nil {
		t.Fatal(err)
	}
	if got := changedBy(rd.ID); got == nil || *got != other {
		t.Fatalf("update: changed_by = %v, want %s", got, other)
	}

	if err := repo.DeleteRedirect(ctx, rd.ID); err != nil {
		t.Fatal(err)
	}
	var endedBy *uuid.UUID
	if err := pool.QueryRow(bg, `SELECT ended_by FROM hatamoto_history
		WHERE kind = 'redirect' AND object_id = $1 AND valid_to IS NOT NULL
		ORDER BY id DESC LIMIT 1`, rd.ID.String()).Scan(&endedBy); err != nil {
		t.Fatalf("closed redirect history row: %v", err)
	}
	if endedBy == nil || *endedBy != actor {
		t.Fatalf("delete: ended_by = %v, want %s", endedBy, actor)
	}
}
