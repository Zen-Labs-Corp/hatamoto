package historyrestore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/history"
)

// conflictScope says which edits after the instant concern a plan.
type conflictScope struct {
	kind         history.Kind
	object       string
	withChildren bool           // a menu also answers for its items
	base         jsontext.Value // the snapshot at the instant, the "before" of the first edit
	// touches reports whether the edit from prev to cur changed the item key. nil: every edit of
	// the object (or of one of its items) changed every item.
	touches func(key string, prev, cur jsontext.Value) bool
}

// markConflicts fills Item.Conflict and Preview.newest from the edits made after the instant.
func (s *Service) markConflicts(ctx context.Context, p *Preview, user uuid.UUID) error {
	sc := p.scope
	edits, err := s.History.Since(ctx, sc.kind, sc.object, p.Target.At, sc.withChildren)
	if err != nil {
		return fmt.Errorf("failed to read the edits since: %w", err)
	}
	keys := make([]string, len(p.Items))
	for i, it := range p.Items {
		keys[i] = it.Key
	}
	found, newest := conflicts(keys, edits, sc, user)
	for i := range p.Items {
		p.Items[i].Conflict = found[p.Items[i].Key]
	}
	p.newest = newest
	return nil
}

// conflicts returns, per item key, the edits by anyone but user that changed it, and the newest
// history id among all edits. A nil actor counts as someone else.
func conflicts(keys []string, edits []history.Edit, sc conflictScope, user uuid.UUID) (map[string]*Conflict, int64) {
	out := map[string]*Conflict{}
	var newest int64
	prev := sc.base
	for _, e := range edits {
		newest = max(newest, e.ID)
		own := e.Kind == sc.kind && e.ObjectID == sc.object
		var before, after jsontext.Value
		if own {
			before = prev
			if !e.Removed {
				after = e.Snapshot
			}
			prev = after
		}
		if e.Actor != nil && *e.Actor == user {
			continue
		}
		for _, k := range keys {
			if own && sc.touches != nil && !e.Removed && !sc.touches(k, before, after) {
				continue
			}
			c := out[k]
			if c == nil {
				c = &Conflict{}
				out[k] = c
			}
			c.Count++
			c.Actor, c.At = e.Actor, e.At
		}
	}
	return out, newest
}

// basis is the hex sha256 over the sorted (item key, live token) pairs and the newest history id.
func basis(items []Item, newest int64) string {
	lines := make([]string, len(items))
	for i, it := range items {
		lines[i] = it.Key + "\x00" + it.Token
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + fmt.Sprintf("\x00%d", newest)))
	return hex.EncodeToString(sum[:])
}
