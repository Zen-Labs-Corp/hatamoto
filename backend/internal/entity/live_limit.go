package entity

import (
	"context"
	"errors"
	"fmt"

	"hatamoto.dev/core/authz"
)

// liveLimitKey marks a caller that may not make content go live or come offline
// directly: an MCP sign-in connection of a person who may not decide reviews
// (ADR 0021 decision 1). The MCP server sets it; nothing else does.
type liveLimitKey struct{}

// WithLiveLimit marks ctx as limited.
func WithLiveLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, liveLimitKey{}, true)
}

func liveLimited(ctx context.Context) bool {
	v, _ := ctx.Value(liveLimitKey{}).(bool)
	return v
}

// LiveLimitError refuses a direct publish or unpublish the role allows but the
// connection does not. It unwraps to ErrNotAllowed so every caller stays fail-closed.
type LiveLimitError struct{ Action authz.Action }

func (e *LiveLimitError) Error() string {
	if e.Action == authz.ActionEntityUnpublish {
		return "you cannot unpublish this entry through this connection"
	}
	return "you cannot publish this entry through this connection"
}

func (e *LiveLimitError) Unwrap() error { return ErrNotAllowed }

// ErrNoReviewStep refuses a limited caller's change to live content that nothing holds.
var ErrNoReviewStep = fmt.Errorf("%w: no review step holds this change to live content", ErrNotAllowed)

// limitLive refuses act for a limited ctx when it is a publish or unpublish.
// Call it only after Authorize allowed act, so a role refusal keeps its own error.
func limitLive(ctx context.Context, act authz.Action) error {
	if liveLimited(ctx) && (act == authz.ActionEntityPublish || act == authz.ActionEntityUnpublish) {
		return &LiveLimitError{Action: act}
	}
	return nil
}

// liveTarget reports a row whose write shows on the public site: published or
// scheduled, or a block or theme part (pages show them by reference at once).
func liveTarget(e *Entity) bool { return live(e.Status) || IsReuseSchema(e.Schema) }

// draftOnly reports a limited caller's unheld write that was allowed because
// the row was not live when read. The repository checks the status again under
// its row lock (UpdateEntityInput.RefuseLive), so an entry published in between
// is refused, not changed live (ADR 0021 decision 2).
func draftOnly(ctx context.Context, e *Entity, plan ReviewPlan) bool {
	return liveLimited(ctx) && !plan.Held && !liveTarget(e)
}

// refuseUnheld refuses a limited caller's write to live content that nothing
// holds (ADR 0021 decision 1 point b). It runs after settleLockedPlan, for every
// row: blocks and theme parts never get a plan. A person who could not even
// propose the change gets the role refusal instead.
func refuseUnheld(ctx context.Context, e *Entity, plan ReviewPlan) error {
	if !liveLimited(ctx) || plan.Held || !liveTarget(e) {
		return nil
	}
	if err := Authorize(ctx, authz.ActionEntityReviewRequest, e.AuthzObject()); err != nil {
		return err
	}
	return ErrNoReviewStep
}

// noReviewInstead words a role refusal of a limited caller's unheld live write
// as ErrNoReviewStep when the person could have sent it for review (ADR 0021
// decision 2), e.g. a contributor's edit of their own live entry.
func noReviewInstead(ctx context.Context, e *Entity, plan ReviewPlan, err error) error {
	var na *NotAllowedError
	if !liveLimited(ctx) || plan.Held || !liveTarget(e) || !errors.As(err, &na) || na.Err != nil {
		return err
	}
	if Authorize(ctx, authz.ActionEntityReviewRequest, e.AuthzObject()) != nil {
		return err
	}
	return ErrNoReviewStep
}
