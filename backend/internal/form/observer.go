package form

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

// Why submissions were removed (Observer.SubmissionsRemoved). The values are
// the reasons of the SDK's form.submission.purged action.
const (
	ReasonDeleted     = "deleted"      // one submission deleted by hand or through the API
	ReasonPurged      = "purged"       // removed at the end of the form's retention period
	ReasonFormDeleted = "form_deleted" // removed together with their form
)

// removedBatchSize caps the ids handed to the observer in one call, so a form
// with a huge backlog never builds one huge event.
const removedBatchSize = 1000

// Observer is told about committed removals of stored submissions. It runs
// synchronously after the rows are gone; an observer must be fast and cannot
// fail or undo the removal. It sees ids only, never submitted data.
type Observer interface {
	SubmissionsRemoved(ctx context.Context, formID uuid.UUID, formSlug string, ids []uuid.UUID, reason string)
}

// SetObserver sets the Observer told about removed submissions; nil (the
// default) turns it off and the Service then does no extra lookups. Call it
// once at startup.
func (s *Service) SetObserver(o Observer) { s.obs = o }

// notifyRemoved hands ids to the observer in capped batches. Inside a
// RemovalBatch the ids are collected instead and sent by Flush.
func (s *Service) notifyRemoved(ctx context.Context, formID uuid.UUID, slug string, ids []uuid.UUID, reason string) {
	if s.obs == nil || len(ids) == 0 {
		return
	}
	if b := batchFrom(ctx); b != nil && reason == ReasonDeleted {
		b.add(s.obs, formID, slug, ids)
		return
	}
	for len(ids) > 0 {
		n := min(len(ids), removedBatchSize)
		s.obs.SubmissionsRemoved(ctx, formID, slug, ids[:n], reason)
		ids = ids[n:]
	}
}

// formSlug is the slug of a form, or "" when it cannot be read (the removal
// has happened either way, so the event still goes out).
func (s *Service) formSlug(ctx context.Context, formID uuid.UUID) string {
	f, err := s.repo.GetFormByID(ctx, formID)
	if err != nil || f == nil {
		return ""
	}
	return f.Slug
}

// RemovalBatch collects the deletions made through one context so a bulk
// action tells the observer once per form instead of once per submission.
type RemovalBatch struct {
	mu    sync.Mutex
	obs   Observer
	order []uuid.UUID
	by    map[uuid.UUID]*removedForm
}

type removedForm struct {
	slug string
	ids  []uuid.UUID
}

type batchKey struct{}

// WithRemovalBatch returns a context whose DeleteSubmission calls are
// collected; call Flush on the batch when the action is done.
func WithRemovalBatch(ctx context.Context) (context.Context, *RemovalBatch) {
	b := &RemovalBatch{by: map[uuid.UUID]*removedForm{}}
	return context.WithValue(ctx, batchKey{}, b), b
}

func batchFrom(ctx context.Context) *RemovalBatch {
	b, _ := ctx.Value(batchKey{}).(*RemovalBatch)
	return b
}

func (b *RemovalBatch) add(o Observer, formID uuid.UUID, slug string, ids []uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.obs = o
	f := b.by[formID]
	if f == nil {
		f = &removedForm{slug: slug}
		b.by[formID] = f
		b.order = append(b.order, formID)
	}
	f.ids = append(f.ids, ids...)
}

// Flush tells the observer about the collected deletions, one call per form
// (more only past the batch cap), and empties the batch.
func (b *RemovalBatch) Flush(ctx context.Context) {
	b.mu.Lock()
	obs, order, by := b.obs, b.order, b.by
	b.obs, b.order, b.by = nil, nil, map[uuid.UUID]*removedForm{}
	b.mu.Unlock()
	if obs == nil {
		return
	}
	for _, id := range order {
		f := by[id]
		for ids := f.ids; len(ids) > 0; {
			n := min(len(ids), removedBatchSize)
			obs.SubmissionsRemoved(ctx, id, f.slug, ids[:n], ReasonDeleted)
			ids = ids[n:]
		}
	}
}
