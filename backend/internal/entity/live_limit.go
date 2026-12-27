package entity

import (
	"context"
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
