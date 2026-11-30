package database

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type blockingAcquirer struct{}

func (blockingAcquirer) Acquire(ctx context.Context) (*pgxpool.Conn, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAcquireBoundHitReturnsPoolBusy(t *testing.T) {
	ctx := WithAcquireBound(context.Background(), 50*time.Millisecond)
	start := time.Now()
	_, err := acquire(ctx, blockingAcquirer{})
	if !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestAcquireParentCancelIsNotPoolBusy(t *testing.T) {
	ctx, cancel := context.WithCancel(WithAcquireBound(context.Background(), time.Minute))
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	_, err := acquire(ctx, blockingAcquirer{})
	if err == nil || errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want non-ErrPoolBusy", err)
	}
}

func TestAcquireParentDeadlineIsNotPoolBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(WithAcquireBound(context.Background(), time.Minute), 30*time.Millisecond)
	defer cancel()
	_, err := acquire(ctx, blockingAcquirer{})
	if err == nil || errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want non-ErrPoolBusy", err)
	}
}

func TestAcquireWithoutBoundWaitsForParent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := acquire(ctx, blockingAcquirer{})
	if errors.Is(err, ErrPoolBusy) || err == nil {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) < 140*time.Millisecond {
		t.Fatal("returned before parent deadline")
	}
}

func TestWithoutAcquireBound(t *testing.T) {
	ctx := WithAcquireBound(context.Background(), time.Second)
	if AcquireBound(ctx) != time.Second || AcquireBound(WithoutAcquireBound(ctx)) != 0 {
		t.Fatal("bound marker not set/cleared")
	}
	if AcquireBound(WithAcquireBound(context.Background(), 0)) != 0 {
		t.Fatal("zero bound must be a no-op")
	}
}

func TestPoolBusyHitFlagsSwallowedBoundedAcquire(t *testing.T) {
	ctx := WithAcquireBound(context.Background(), 20*time.Millisecond)
	if PoolBusyHit(ctx) {
		t.Fatal("flag set before any acquire")
	}
	if _, err := acquire(ctx, blockingAcquirer{}); !errors.Is(err, ErrPoolBusy) {
		t.Fatal(err)
	}
	if !PoolBusyHit(ctx) {
		t.Fatal("flag not set after ErrPoolBusy")
	}
	if PoolBusyHit(context.Background()) || PoolBusyHit(WithoutAcquireBound(ctx)) {
		t.Fatal("flag leaked to an unbounded ctx")
	}
}

// Once a request gave up on the pool, its later acquires fail at once instead
// of waiting another full bound.
func TestAcquireAfterPoolBusyFailsFast(t *testing.T) {
	ctx := WithAcquireBound(context.Background(), time.Minute)
	NotePoolBusy(ctx)
	start := time.Now()
	_, err := acquire(ctx, blockingAcquirer{})
	if !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %s, want an immediate failure", d)
	}
}

// scriptedAcquirer blocks until ctx is done on every call before succeedOn,
// and returns (nil, nil) from call succeedOn on (0 = never succeeds).
type scriptedAcquirer struct {
	calls     atomic.Int32
	succeedOn int32
}

func (s *scriptedAcquirer) Acquire(ctx context.Context) (*pgxpool.Conn, error) {
	n := s.calls.Add(1)
	if s.succeedOn > 0 && n >= s.succeedOn {
		return nil, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAcquireGrowingPoolGetsOneGraceBound(t *testing.T) {
	a := &scriptedAcquirer{succeedOn: 2}
	ctx := WithAcquireBoundGrowth(context.Background(), 200*time.Millisecond, func() bool { return true })
	start := time.Now()
	if _, err := acquire(ctx, a); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if a.calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", a.calls.Load())
	}
	if PoolBusyHit(ctx) {
		t.Fatal("PoolBusyHit true after a successful grace acquire")
	}
	if d := time.Since(start); d < 200*time.Millisecond {
		t.Fatalf("returned after %s, before the first bound ran out", d)
	}
}

func TestAcquireGrowingPoolGivesUpAfterGrace(t *testing.T) {
	a := &scriptedAcquirer{}
	ctx := WithAcquireBoundGrowth(context.Background(), 200*time.Millisecond, func() bool { return true })
	start := time.Now()
	_, err := acquire(ctx, a)
	if !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if d := time.Since(start); d < 400*time.Millisecond || d > 2*time.Second {
		t.Fatalf("took %s, want two bounds", d)
	}
	if a.calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", a.calls.Load())
	}
	if got := PoolBusyCause(ctx); got != "pool acquire" {
		t.Fatalf("cause = %q", got)
	}
}

func TestAcquireExhaustedPoolGivesUpAfterOneBound(t *testing.T) {
	a := &scriptedAcquirer{}
	ctx := WithAcquireBoundGrowth(context.Background(), 200*time.Millisecond, func() bool { return false })
	if _, err := acquire(ctx, a); !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if a.calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", a.calls.Load())
	}
}

func TestPoolBusyScopeKeepsGrowthButNotCause(t *testing.T) {
	a := &scriptedAcquirer{}
	parent := WithAcquireBoundGrowth(context.Background(), 200*time.Millisecond, func() bool { return true })
	scoped := WithPoolBusyScope(parent)
	if _, err := acquire(scoped, a); !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if a.calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (growth probe lost in the scope)", a.calls.Load())
	}
	if PoolBusyHit(parent) {
		t.Fatal("scoped give-up flagged the parent")
	}
	if got := PoolBusyCause(parent); got != "" {
		t.Fatalf("parent cause = %q, want none after a harmless give-up", got)
	}
	notePoolBusy(parent, "shared load")
	if got := PoolBusyCause(parent); got != "shared load" {
		t.Fatalf("parent cause = %q, want the one that flagged it", got)
	}
}

func TestNotePoolBusyFromCarriesScopedCause(t *testing.T) {
	parent := WithAcquireBound(context.Background(), time.Second)
	scoped := WithPoolBusyScope(parent)
	notePoolBusy(scoped, "pool acquire")
	NotePoolBusyFrom(parent, scoped)
	if !PoolBusyHit(parent) || PoolBusyCause(parent) != "pool acquire" {
		t.Fatalf("hit=%v cause=%q", PoolBusyHit(parent), PoolBusyCause(parent))
	}
}
