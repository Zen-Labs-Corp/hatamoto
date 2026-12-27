package oauthhttp

import (
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"hatamoto.dev/core/internal/mcpoauth"
)

// graceMax bounds the map; a full map skips the put (a replay then gets invalid_grant, never a revoke).
const graceMax = 10000

type graceKey [sha256.Size]byte

// graceKeyOf binds a refresh token to the client and resource that presented it.
func graceKeyOf(refresh string, client uuid.UUID, resource string) graceKey {
	return sha256.Sum256([]byte(refresh + "\x00" + client.String() + "\x00" + resource))
}

type graceEntry struct {
	pair  mcpoauth.Pair
	until time.Time
}

// graceCache keeps the pair a refresh token was rotated into for RefreshGrace, in memory
// only (ADR 0020 Decision 6), and joins concurrent rotations of one token.
type graceCache struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[graceKey]graceEntry
	// gone holds a tombstone per revoked grant for RefreshGrace, so a rotation that committed
	// before the revoke cannot put its pair back after it. Tombstones live in this process
	// only: with several replicas a revoke on one does not reach the others, so the cache must
	// never answer without the DB-gated Rotate in front of it (Rotate returns ErrInvalidToken
	// for a revoked grant before any lookup).
	gone map[uuid.UUID]time.Time
	sf   singleflight.Group
}

// newGraceCache returns an empty cache; a nil now means time.Now.
func newGraceCache(now func() time.Time) *graceCache {
	if now == nil {
		now = time.Now
	}
	return &graceCache{now: now, m: map[graceKey]graceEntry{}, gone: map[uuid.UUID]time.Time{}}
}

// get returns the cached pair, false when absent or expired (an expired entry is dropped).
func (c *graceCache) get(k graceKey) (mcpoauth.Pair, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return mcpoauth.Pair{}, false
	}
	if !c.now().Before(e.until) || c.tombstoned(e.pair.GrantID) {
		delete(c.m, k)
		return mcpoauth.Pair{}, false
	}
	return e.pair, true
}

// put stores p for RefreshGrace. It sweeps expired entries once the map is half full and
// skips the put when it is still full.
func (c *graceCache) put(k graceKey, p mcpoauth.Pair) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.tombstoned(p.GrantID) {
		return
	}
	if len(c.m) >= graceMax/2 {
		for key, e := range c.m {
			if !now.Before(e.until) {
				delete(c.m, key)
			}
		}
	}
	if len(c.m) >= graceMax {
		return
	}
	c.m[k] = graceEntry{pair: p, until: now.Add(mcpoauth.RefreshGrace)}
}

// tombstoned reports whether grant was revoked within RefreshGrace. The caller holds c.mu.
func (c *graceCache) tombstoned(grant uuid.UUID) bool {
	until, ok := c.gone[grant]
	return ok && c.now().Before(until)
}

// forget drops the cached pairs of the revoked grants and tombstones the grants for
// RefreshGrace; expired tombstones are swept.
func (c *graceCache) forget(ids []uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, until := range c.gone {
		if !now.Before(until) {
			delete(c.gone, id)
		}
	}
	for _, id := range ids {
		c.gone[id] = now.Add(mcpoauth.RefreshGrace)
	}
	for k, e := range c.m {
		if _, ok := c.gone[e.pair.GrantID]; ok {
			delete(c.m, k)
		}
	}
}

// evict drops the cached pairs of grants whose tokens a re-consent replaced. It leaves no
// tombstone: the grant is live and its new pairs must be cacheable.
func (c *graceCache) evict(ids []uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.m {
		if slices.Contains(ids, e.pair.GrantID) {
			delete(c.m, k)
		}
	}
}

// EvictGrants drops the cached pairs of grants a re-consent replaced in place, without a
// tombstone (wired to mcpoauth.Store.OnReplace).
func (h *Handler) EvictGrants(ids []uuid.UUID) { h.grace.evict(ids) }

// do runs fn once per key at a time; concurrent callers share its result. A success is put.
func (c *graceCache) do(k graceKey, fn func() (mcpoauth.Pair, error)) (mcpoauth.Pair, error) {
	v, err, _ := c.sf.Do(string(k[:]), func() (any, error) {
		p, err := fn()
		if err != nil {
			return mcpoauth.Pair{}, err
		}
		c.put(k, p)
		return p, nil
	})
	p, _ := v.(mcpoauth.Pair)
	return p, err
}
