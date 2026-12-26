package oauthhttp

import (
	"crypto/sha256"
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
	sf  singleflight.Group
}

// newGraceCache returns an empty cache; a nil now means time.Now.
func newGraceCache(now func() time.Time) *graceCache {
	if now == nil {
		now = time.Now
	}
	return &graceCache{now: now, m: map[graceKey]graceEntry{}}
}

// get returns the cached pair, false when absent or expired (an expired entry is dropped).
func (c *graceCache) get(k graceKey) (mcpoauth.Pair, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return mcpoauth.Pair{}, false
	}
	if !c.now().Before(e.until) {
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
