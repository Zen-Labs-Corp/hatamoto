//go:build integration

package comment

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/contentsource"
)

// emptyComments is a content source in which comments and their counters have no rows.
type emptyComments struct{}

func (emptyComments) At() (time.Time, bool) { return time.Time{}, true }
func (emptyComments) ReadOnly() bool        { return true }
func (emptyComments) Relation(table string) string {
	return "SELECT * FROM public." + table + " WHERE false"
}
func (emptyComments) Tables() []string {
	return []string{"hatamoto_comments", "hatamoto_comment_entities"}
}
func (emptyComments) Memo(_ string, build func() (any, error)) (any, error) {
	return build()
}

func TestReadsShadowed(t *testing.T) {
	f := newFixture(t)
	f.seedComment(nil, time.Now().Add(-time.Minute), StatusApproved)
	f.exec(`INSERT INTO hatamoto_comment_entities (entity_id, comment_count, pending_count) VALUES ($1, 1, 0)`, f.entity)

	page, err := f.svc.Thread(f.ctx, f.entity, 1)
	if err != nil || len(page.Comments) != 1 {
		t.Fatalf("live Thread = %d comments, %v; want 1", len(page.Comments), err)
	}
	counts, err := f.svc.Counts(f.ctx, []uuid.UUID{f.entity})
	if err != nil || counts[f.entity].Approved != 1 {
		t.Fatalf("live Counts = %+v, %v; want 1 approved", counts[f.entity], err)
	}

	sctx := contentsource.With(f.ctx, emptyComments{})
	page, err = f.svc.Thread(sctx, f.entity, 1)
	if err != nil || len(page.Comments) != 0 {
		t.Fatalf("as-of Thread = %d comments, %v; want none", len(page.Comments), err)
	}
	counts, err = f.svc.Counts(sctx, []uuid.UUID{f.entity})
	if err != nil || counts[f.entity] != (EntityCounts{}) {
		t.Fatalf("as-of Counts = %+v, %v; want zero", counts[f.entity], err)
	}
}
