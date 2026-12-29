package server

import (
	"context"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/sdk"
)

// formPurgeObserver turns removed form submissions into the form.submission.purged
// action. The payload holds ids only. A single delete fires inline; a purge or
// a form delete can name many rows, so those go through the queue (one
// goroutine, not one per event).
type formPurgeObserver struct{ hooks *hooks.Engine }

func (o formPurgeObserver) SubmissionsRemoved(ctx context.Context, formID uuid.UUID, slug string, ids []uuid.UUID, reason string) {
	if o.hooks == nil || len(ids) == 0 {
		return
	}
	ev := sdk.FormSubmissionPurgedEvent{FormID: formID.String(), FormSlug: slug, SubmissionIDs: make([]string, len(ids)), Reason: reason}
	for i, id := range ids {
		ev.SubmissionIDs[i] = id.String()
	}
	if reason == form.ReasonDeleted {
		o.hooks.Fire(ctx, sdk.FormSubmissionPurged.Name, ev)
		return
	}
	o.hooks.FireQueued(ctx, sdk.FormSubmissionPurged.Name, ev)
}
