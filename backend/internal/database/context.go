package database

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Context keys for user information.
type contextKey string

const (
	userContextKey       contextKey = "user_id"
	superadminContextKey contextKey = "is_superadmin"
)

// WithUser adds a user ID to the context.
func WithUser(ctx context.Context, userID uuid.UUID) context.Context {
	return context.WithValue(ctx, userContextKey, userID)
}

// GetUserID retrieves the user ID from the context.
func GetUserID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(userContextKey).(uuid.UUID)
	return id, ok
}

// WithSuperadmin marks the context as having superadmin privileges.
func WithSuperadmin(ctx context.Context) context.Context {
	return context.WithValue(ctx, superadminContextKey, true)
}

// IsSuperadmin checks if the context has superadmin privileges.
func IsSuperadmin(ctx context.Context) bool {
	val, ok := ctx.Value(superadminContextKey).(bool)
	return ok && val
}

// ErrPoolBusy is returned when a bounded acquire (see WithAcquireBound) could
// not get a connection in time while the caller's own context was still alive.
var ErrPoolBusy = errors.New("database pool busy")

type acquireBoundKey struct{}

// acquireBound is the per-request state behind WithAcquireBound: the bound and
// a flag set whenever a bounded acquire or shared-load wait gave up with
// ErrPoolBusy, even if the caller swallowed the error and rendered without
// the data.
type acquireBound struct {
	d     time.Duration
	hit   atomic.Bool
	cause *atomic.Pointer[string] // first give-up only; a WithPoolBusyScope child has its own
	// growing reports whether the pool is still opening connections; nil means never.
	growing func() bool
}

// WithAcquireBound marks ctx so that connection acquires made with it give up
// after d with ErrPoolBusy. d <= 0 returns ctx unchanged.
func WithAcquireBound(ctx context.Context, d time.Duration) context.Context {
	return WithAcquireBoundGrowth(ctx, d, nil)
}

// WithAcquireBoundGrowth is WithAcquireBound plus a probe: when the bound runs
// out while growing() is true the pool is still opening connections (a
// warm-up, not exhaustion) and the wait gets ONE more bound before it gives up.
func WithAcquireBoundGrowth(ctx context.Context, d time.Duration, growing func() bool) context.Context {
	if d <= 0 {
		return ctx
	}
	return context.WithValue(ctx, acquireBoundKey{}, &acquireBound{d: d, cause: new(atomic.Pointer[string]), growing: growing})
}

// WithPoolBusyScope returns ctx with the same bound but its own busy flag: a
// give-up under the returned ctx does not flag the request. It is for reads
// whose failure is harmless to the answer being built (a page-cache lookup).
// The growth probe is shared with the parent; the cause is not, so a harmless
// give-up never names the parent's later 503 (see NotePoolBusyFrom).
// ctx unchanged when it carries no bound.
func WithPoolBusyScope(ctx context.Context) context.Context {
	if b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound); b != nil && b.d > 0 {
		return context.WithValue(ctx, acquireBoundKey{}, &acquireBound{d: b.d, cause: new(atomic.Pointer[string]), growing: b.growing})
	}
	return ctx
}

// AcquireBound returns the bound set by WithAcquireBound, or 0.
func AcquireBound(ctx context.Context) time.Duration {
	if b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound); b != nil {
		return b.d
	}
	return 0
}

// NotePoolBusy records that a bounded acquire on ctx's request gave up. It is a
// no-op without a bound.
func NotePoolBusy(ctx context.Context) { notePoolBusy(ctx, "noted") }

// NotePoolBusyFrom flags parent's request as NotePoolBusy does, with the cause
// recorded under scoped (a WithPoolBusyScope child of parent) that gave up.
func NotePoolBusyFrom(parent, scoped context.Context) {
	if c := PoolBusyCause(scoped); c != "" {
		notePoolBusy(parent, c)
		return
	}
	NotePoolBusy(parent)
}

// notePoolBusy flags the request and records cause unless an earlier give-up
// already did.
func notePoolBusy(ctx context.Context, cause string) {
	if b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound); b != nil {
		b.hit.Store(true)
		if b.cause != nil {
			b.cause.CompareAndSwap(nil, &cause)
		}
	}
}

// PoolBusyCause returns what gave up first ("pool acquire", "shared load",
// "noted" for an external NotePoolBusy), or "" when nothing did.
func PoolBusyCause(ctx context.Context) string {
	if b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound); b != nil && b.cause != nil {
		if c := b.cause.Load(); c != nil {
			return *c
		}
	}
	return ""
}

// poolGrowing reports whether ctx's growth probe says the pool is still growing.
func poolGrowing(ctx context.Context) bool {
	b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound)
	return b != nil && b.growing != nil && b.growing()
}

// PoolBusyHit reports whether any bounded acquire or shared-load wait of the
// request owning ctx gave up with ErrPoolBusy, so the output built from it may
// be missing data and must not be cached or shared.
func PoolBusyHit(ctx context.Context) bool {
	b, _ := ctx.Value(acquireBoundKey{}).(*acquireBound)
	return b != nil && b.hit.Load()
}

// WithoutAcquireBound returns ctx with any acquire bound removed.
func WithoutAcquireBound(ctx context.Context) context.Context {
	if AcquireBound(ctx) == 0 {
		return ctx
	}
	return context.WithValue(ctx, acquireBoundKey{}, (*acquireBound)(nil))
}
