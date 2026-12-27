//go:build integration

package taxonomy

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Creating, updating and deleting a term as a signed-in user stamps that user
// on the term history rows; a create with no user records none.
func TestHistoryActor_Term_Integration(t *testing.T) {
	f := newOrderFixture(t)
	pool := f.db.Pool()
	actor := uuid.New()
	ctx := database.WithUser(context.Background(), actor)

	term := &Term{Kind: f.kind, Slug: "actor-it", Name: "Actor IT"}
	if err := f.repo.CreateTerm(ctx, term); err != nil {
		t.Fatal(err)
	}
	job := &Term{Kind: f.kind, Slug: "job-it", Name: "Job IT"}
	if err := f.repo.CreateTerm(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_history WHERE kind = 'term' AND object_id = ANY($1)`,
			[]string{term.ID.String(), job.ID.String()})
	})

	changedBy := func(id uuid.UUID) *uuid.UUID {
		t.Helper()
		var got *uuid.UUID
		if err := pool.QueryRow(context.Background(), `SELECT changed_by FROM hatamoto_history
			WHERE kind = 'term' AND object_id = $1 AND valid_to IS NULL`, id.String()).Scan(&got); err != nil {
			t.Fatalf("open term history row: %v", err)
		}
		return got
	}
	if got := changedBy(term.ID); got == nil || *got != actor {
		t.Fatalf("create: changed_by = %v, want %s", got, actor)
	}
	if got := changedBy(job.ID); got != nil {
		t.Fatalf("background create: changed_by = %s, want NULL", got)
	}

	other := uuid.New()
	term.Name = "Actor IT renamed"
	if err := f.repo.UpdateTerm(database.WithUser(context.Background(), other), term); err != nil {
		t.Fatal(err)
	}
	if got := changedBy(term.ID); got == nil || *got != other {
		t.Fatalf("update: changed_by = %v, want %s", got, other)
	}

	if err := f.repo.DeleteTerm(ctx, term.ID); err != nil {
		t.Fatal(err)
	}
	var endedBy *uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT ended_by FROM hatamoto_history
		WHERE kind = 'term' AND object_id = $1 AND valid_to IS NOT NULL
		ORDER BY id DESC LIMIT 1`, term.ID.String()).Scan(&endedBy); err != nil {
		t.Fatalf("closed term history row: %v", err)
	}
	if endedBy == nil || *endedBy != actor {
		t.Fatalf("delete: ended_by = %v, want %s", endedBy, actor)
	}
}
