package server

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/media"
)

const (
	// deletedMediaTTL is how long a snapshot is trusted without a change
	// notification (a changeset delete, or a second process, does not notify).
	deletedMediaTTL = 30 * time.Second
	// deletedMediaRetry bounds the reload attempts of a snapshot past its TTL.
	deletedMediaRetry = 5 * time.Second
	// deletedMediaLoadTimeout bounds one load, which runs detached from the
	// request that started it.
	deletedMediaLoadTimeout = 10 * time.Second
)

var (
	// errDeletedIndexUnavailable: no snapshot was ever loaded and no change was
	// seen; live files keep serving.
	errDeletedIndexUnavailable = errors.New("deleted media index unavailable")
	// errDeletedIndexStale: a media change is pending and no reload succeeded
	// (or the wait for it ended); nothing may be served publicly.
	errDeletedIndexStale = errors.New("deleted media index stale")
)

// deletedSpan is a time range [from, to) during which a deleted item existed.
type deletedSpan struct{ from, to time.Time }

// covers reports whether at lies in [from, to).
func (sp deletedSpan) covers(at time.Time) bool { return !at.Before(sp.from) && at.Before(sp.to) }

type deletedSnap struct {
	gen    uint64 // x.gen read before the load of this snapshot started
	at     time.Time
	byPath map[string][]deletedSpan
	byStem map[string][]deletedSpan // originals only

	livePath map[string]bool // paths listed on live rows (originals and variants)
}

// deletedLoad is one run of the loader, shared by every waiter.
type deletedLoad struct {
	gen  uint64
	done chan struct{}
	snap *deletedSnap
	err  error
}

// deletedMediaIndex knows the /media paths of deleted items that history still
// has. A nil index knows none. It is an in-memory snapshot, so a request never
// queries the database.
type deletedMediaIndex struct {
	load func(ctx context.Context) ([]history.DeletedMediaPath, error)
	now  func() time.Time

	gen  atomic.Uint64 // bumped by invalidate; a snapshot is dirty when its gen is older
	snap atomic.Pointer[deletedSnap]

	mu       sync.Mutex // guards inflight and lastFail only; never held across load
	inflight *deletedLoad
	lastFail time.Time
}

func newDeletedMediaIndex(load func(context.Context) ([]history.DeletedMediaPath, error)) *deletedMediaIndex {
	return &deletedMediaIndex{load: load, now: time.Now}
}

// invalidate marks the snapshot stale: the next lookup reloads it.
func (x *deletedMediaIndex) invalidate() {
	if x != nil {
		x.gen.Add(1)
	}
}

func buildDeletedSnap(rows []history.DeletedMediaPath, at time.Time) *deletedSnap {
	s := &deletedSnap{at: at, byPath: map[string][]deletedSpan{}, byStem: map[string][]deletedSpan{},
		livePath: map[string]bool{}}
	for _, r := range rows {
		if r.Live {
			s.livePath[r.Path] = true
			continue
		}
		sp := deletedSpan{from: r.From, to: r.To}
		s.byPath[r.Path] = append(s.byPath[r.Path], sp)
		if r.Original {
			stem, _, _ := media.FileStems(r.Path)
			s.byStem[stem] = append(s.byStem[stem], sp)
		}
	}
	return s
}

// start returns the load in flight, or starts one, or returns nil while a
// failure is younger than deletedMediaRetry. The load runs detached from ctx
// (values kept) under its own timeout.
func (x *deletedMediaIndex) start(ctx context.Context) *deletedLoad {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.inflight != nil {
		return x.inflight
	}
	if !x.lastFail.IsZero() && x.now().Sub(x.lastFail) < deletedMediaRetry {
		return nil
	}
	ld := &deletedLoad{gen: x.gen.Load(), done: make(chan struct{})}
	x.inflight = ld
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deletedMediaLoadTimeout)
	go func() {
		defer cancel()
		rows, err := x.load(lctx)
		x.mu.Lock()
		if err != nil {
			ld.err = err
			x.lastFail = x.now()
		} else {
			ld.snap = buildDeletedSnap(rows, x.now())
			ld.snap.gen = ld.gen
			x.snap.Store(ld.snap)
			x.lastFail = time.Time{}
		}
		x.inflight = nil
		x.mu.Unlock()
		close(ld.done)
	}()
	return ld
}

// snapshot returns a snapshot at least as new as the last invalidate. A clean
// snapshot past its TTL is returned at once while one background load
// refreshes it. A dirty or missing one waits for a load (bounded by ctx); when
// that fails the error says whether the answer is merely unknown (never loaded,
// no change seen) or stale (a change is pending).
func (x *deletedMediaIndex) snapshot(ctx context.Context) (*deletedSnap, error) {
	g := x.gen.Load()
	for {
		s := x.snap.Load()
		if s != nil && s.gen >= g {
			if x.now().Sub(s.at) >= deletedMediaTTL {
				x.start(ctx)
			}
			return s, nil
		}
		ld := x.start(ctx)
		if ld == nil {
			return nil, x.failErr(s, g, nil)
		}
		select {
		case <-ld.done:
		case <-ctx.Done():
			return nil, errDeletedIndexStale
		}
		if ld.err != nil {
			return nil, x.failErr(s, g, ld.err)
		}
		// The joined load may predate g: the next pass then starts a fresh one.
	}
}

// failErr classifies a failed load: never loaded and never invalidated is
// unavailable (wrapping the load error), anything else is stale.
func (x *deletedMediaIndex) failErr(s *deletedSnap, g uint64, loadErr error) error {
	if s == nil && g == 0 {
		if loadErr != nil {
			return fmt.Errorf("%w: %w", errDeletedIndexUnavailable, loadErr)
		}
		return errDeletedIndexUnavailable
	}
	if loadErr != nil {
		return fmt.Errorf("%w: %w", errDeletedIndexStale, loadErr)
	}
	return errDeletedIndexStale
}

// lookup finds the spans of the deleted item a /media/ path belongs to: the
// original, one of its variants, or a file with the stem of the original
// (regenerated variants are named <stem>_<size><ext>). Only a path listed on a
// live row is never deleted. An unlisted file under a stem a deleted original
// owns is deleted even when a live original shares that stem (fail closed): a
// live item lists every file it owns. When the stem and the parent stem both
// belong to deleted originals, the spans are merged. An error means the answer
// is unknown: errDeletedIndexUnavailable when no snapshot was ever loaded and no
// change was seen (live files keep serving), errDeletedIndexStale when a media
// change is pending and no reload succeeded (nothing may be served publicly).
func (x *deletedMediaIndex) lookup(ctx context.Context, rel string) ([]deletedSpan, bool, error) {
	if x == nil {
		return nil, false, nil
	}
	s, err := x.snapshot(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(s.byPath) == 0 {
		return nil, false, nil
	}
	p := path.Clean(strings.TrimPrefix(rel, "/"))
	if s.livePath[p] {
		return nil, false, nil
	}
	if sp, ok := s.byPath[p]; ok {
		return sp, true, nil
	}
	stem, parent, hasParent := media.FileStems(p)
	spans := append([]deletedSpan(nil), s.byStem[stem]...)
	if hasParent {
		spans = append(spans, s.byStem[parent]...)
	}
	return spans, len(spans) > 0, nil
}
