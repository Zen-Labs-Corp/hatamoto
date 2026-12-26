package server

import (
	"context"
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
)

// deletedSpan is a time range [from, to) during which a deleted item existed.
type deletedSpan struct{ from, to time.Time }

// covers reports whether at lies in [from, to).
func (sp deletedSpan) covers(at time.Time) bool { return !at.Before(sp.from) && at.Before(sp.to) }

type deletedSnap struct {
	at     time.Time
	byPath map[string][]deletedSpan
	byStem map[string][]deletedSpan // originals only

	livePath map[string]bool // paths of live items and their variants
	liveStem map[string]bool // stems of live originals
}

// deletedMediaIndex knows the /media paths of deleted items that history still
// has. A nil index knows none. It is an in-memory snapshot, so a request never
// queries the database.
type deletedMediaIndex struct {
	load func(ctx context.Context) ([]history.DeletedMediaPath, error)
	now  func() time.Time

	mu      sync.Mutex
	lastTry time.Time
	snap    atomic.Pointer[deletedSnap]
	dirty   atomic.Bool
}

func newDeletedMediaIndex(load func(context.Context) ([]history.DeletedMediaPath, error)) *deletedMediaIndex {
	return &deletedMediaIndex{load: load, now: time.Now}
}

// invalidate marks the snapshot stale: the next lookup reloads it.
func (x *deletedMediaIndex) invalidate() {
	if x != nil {
		x.dirty.Store(true)
	}
}

func buildDeletedSnap(rows []history.DeletedMediaPath, at time.Time) *deletedSnap {
	s := &deletedSnap{at: at, byPath: map[string][]deletedSpan{}, byStem: map[string][]deletedSpan{},
		livePath: map[string]bool{}, liveStem: map[string]bool{}}
	for _, r := range rows {
		if r.Live {
			s.livePath[r.Path] = true
			if r.Original {
				stem, _, _ := media.FileStems(r.Path)
				s.liveStem[stem] = true
			}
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

// snapshot returns the current snapshot, loading it when missing, dirty or
// past its TTL. A failed reload keeps the stale snapshot; without any snapshot
// it returns the load error.
func (x *deletedMediaIndex) snapshot(ctx context.Context) (*deletedSnap, error) {
	if s := x.snap.Load(); s != nil && !x.dirty.Load() && x.now().Sub(s.at) < deletedMediaTTL {
		return s, nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	s := x.snap.Load()
	now := x.now()
	if s != nil && !x.dirty.Load() {
		if now.Sub(s.at) < deletedMediaTTL || now.Sub(x.lastTry) < deletedMediaRetry {
			return s, nil
		}
	}
	x.lastTry = now
	x.dirty.Store(false) // an invalidate during the load sets it again
	rows, err := x.load(ctx)
	if err != nil {
		if s != nil {
			return s, nil // known deleted paths stay closed; retried after deletedMediaRetry
		}
		x.dirty.Store(true)
		return nil, err
	}
	ns := buildDeletedSnap(rows, x.now())
	x.snap.Store(ns)
	return ns, nil
}

// lookup finds the spans of the deleted item a /media/ path belongs to: the
// original, one of its variants, or a file with the stem of the original
// (regenerated variants are named <stem>_<size><ext>). A path of a live item,
// or sharing the stem of a live original, is never deleted. An error means no
// snapshot was ever loaded and the answer is unknown.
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
	if s.liveStem[stem] || (hasParent && s.liveStem[parent]) {
		return nil, false, nil // possibly a regenerated variant of a live item
	}
	if sp, ok := s.byStem[stem]; ok {
		return sp, true, nil
	}
	if hasParent {
		if sp, ok := s.byStem[parent]; ok {
			return sp, true, nil
		}
	}
	return nil, false, nil
}
