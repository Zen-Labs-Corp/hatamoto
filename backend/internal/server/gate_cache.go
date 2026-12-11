package server

import (
	"strings"
	"sync"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// gateCacheTTL is how long an anonymous gate answer, or its absence, is reused.
	gateCacheTTL = 15 * time.Second
	// gateCacheMax bounds the number of remembered answers.
	gateCacheMax = 512
)

type gateCacheEntry struct {
	answer  sdk.AccessGateValue
	ok      bool
	expires time.Time
}

// gateCache remembers the gate answer for visitors without provider cookies.
// Such an answer cannot depend on the visitor, so it is shared; a failed or
// absent answer is remembered too, so a failing provider is not called per
// request. The zero value is ready to use.
type gateCache struct {
	mu  sync.Mutex
	m   map[string]gateCacheEntry
	now func() time.Time // nil: time.Now
}

func (c *gateCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// gateCacheKey identifies one question: provider, every field of the entity
// the provider is shown (a shared-locale entity is shown per request locale),
// level and tiers.
func gateCacheKey(plugin string, ref sdk.EntityRef, req sdk.AccessRequirement) string {
	return strings.Join([]string{plugin, ref.ID, ref.Locale, ref.SchemaSlug, ref.Slug, ref.Name,
		req.Level, strings.Join(req.Tiers, "\x00")}, "\x1f")
}

func (c *gateCache) get(key string) (sdk.AccessGateValue, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.m[key]
	if !found || !c.clock().Before(e.expires) {
		return sdk.AccessGateValue{}, false, false
	}
	return e.answer, e.ok, true
}

func (c *gateCache) put(key string, answer sdk.AccessGateValue, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	if c.m == nil {
		c.m = map[string]gateCacheEntry{}
	}
	if _, found := c.m[key]; !found && len(c.m) >= gateCacheMax {
		for k, e := range c.m {
			if !now.Before(e.expires) {
				delete(c.m, k)
			}
		}
		for k := range c.m {
			if len(c.m) < gateCacheMax {
				break
			}
			delete(c.m, k)
		}
	}
	c.m[key] = gateCacheEntry{answer: answer, ok: ok, expires: now.Add(gateCacheTTL)}
}
