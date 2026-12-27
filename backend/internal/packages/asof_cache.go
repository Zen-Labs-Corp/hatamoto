package packages

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"io/fs"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

const (
	asOfEngines      = 4                // old-version engines kept; each holds a parsed template set
	asOfEntryTTL     = 10 * time.Minute // a revocation or trust change is seen within this
	asOfTransientTTL = 15 * time.Second // a failure that may pass (database error, timeout) is retried after this (same as the server as-of source cache)
)

// asOfResult is what building the engine of an old theme version came to.
type asOfResult struct {
	eng       *render.Engine // nil with fallback set
	fallback  string         // the reason when eng is nil
	err       error          // detail for logs
	layers    []fs.FS        // what eng was built from (nil for the built-in theme)
	settings  map[string]any // shared, read-only
	transient bool           // err may pass: cached for asOfTransientTTL only
}

type asOfEntry struct {
	key string
	res asOfResult
	at  time.Time
}

// asOfCache keeps the last few as-of engines: the validation (CheckTheme) result shared by
// every past date of one theme version, not the data-bound engine the server builds once per
// (time, theme) source. Keys are immutable (name, sha and
// the settings that were stored), so nothing is invalidated on install or
// uninstall; failures are cached too, so a broken old theme is not rebuilt per
// request. Engines are never changed after they are cached.
type asOfCache struct {
	mu      sync.Mutex
	entries []asOfEntry // most recent last; len <= asOfEngines
	flight  singleflight.Group
	now     func() time.Time
}

func (c *asOfCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// get returns the cached result for key, or builds it once (concurrent misses
// share one build). build runs outside the cache lock.
func (c *asOfCache) get(key string, build func() asOfResult) asOfResult {
	if r, ok := c.lookup(key); ok {
		return r
	}
	v, _, _ := c.flight.Do(key, func() (any, error) {
		if r, ok := c.lookup(key); ok { // a build that finished while this call queued
			return r, nil
		}
		r := build()
		c.put(key, r)
		return r, nil
	})
	return v.(asOfResult)
}

func (c *asOfCache) lookup(key string) (asOfResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key != key {
			continue
		}
		ttl := asOfEntryTTL
		if e.res.transient {
			ttl = asOfTransientTTL
		}
		if c.clock().Sub(e.at) >= ttl {
			return asOfResult{}, false
		}
		c.entries = append(append(c.entries[:i:i], c.entries[i+1:]...), e)
		return e.res, true
	}
	return asOfResult{}, false
}

func (c *asOfCache) put(key string, r asOfResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make([]asOfEntry, 0, asOfEngines)
	for _, e := range c.entries {
		if e.key != key {
			kept = append(kept, e)
		}
	}
	kept = append(kept, asOfEntry{key: key, res: r, at: c.clock()})
	if len(kept) > asOfEngines {
		kept = kept[len(kept)-asOfEngines:]
	}
	c.entries = kept
}

func (c *asOfCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// asOfKey is name@sha#hex(sha256(canonical stored settings)). Canonical is the
// stored settings object (nil or empty is {}) re-marshalled with sorted keys.
// The merged settings are a function of (sha, stored), so no archive is read to
// build the key.
func asOfKey(name, sha string, stored jsontext.Value) string {
	canon := map[string]any{}
	if len(stored) > 0 {
		_ = jsonx.Unmarshal(stored, &canon, jsonx.Stored)
	}
	if canon == nil {
		canon = map[string]any{}
	}
	b, _ := jsonx.Marshal(canon, jsonx.Output)
	sum := sha256.Sum256(b)
	return name + "@" + sha + "#" + hex.EncodeToString(sum[:])
}
