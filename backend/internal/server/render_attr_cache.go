package server

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/entity"
)

const (
	attrValuesTTL  = time.Minute
	attrValuesSize = 256
)

// attrValuesCache holds the results of the attrValues template func: one
// distinct/count query per listing render is too hot to repeat. Entries live
// attrValuesTTL and the whole cache is dropped when content changes (reset,
// called from the rendered-page invalidation). It is bounded: a full cache is
// emptied before the next insert.
type attrValuesCache struct {
	mu  sync.Mutex
	gen uint64
	m   map[string]attrValuesEntry
	now func() time.Time // tests; nil is time.Now
}

type attrValuesEntry struct {
	rows    []entity.AttrValueCount
	expires time.Time
}

// attrValuesKey names one query: the visible locales scope the rows, so they
// are part of the key beside the schemas, attribute and limit.
func attrValuesKey(locales, schemas []string, attr string, limit int) string {
	return strings.Join(locales, ",") + "|" + strings.Join(schemas, ",") + "|" + attr + "|" + strconv.Itoa(limit)
}

func (c *attrValuesCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// get returns the cached rows of key and the generation a later put must pass.
func (c *attrValuesCache) get(key string) (rows []entity.AttrValueCount, gen uint64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.m[key]
	if found && c.clock().Before(e.expires) {
		return e.rows, c.gen, true
	}
	return nil, c.gen, false
}

// put stores rows read under generation gen; a reset since then means the rows
// may predate a write, so they are dropped.
func (c *attrValuesCache) put(key string, gen uint64, rows []entity.AttrValueCount) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if c.m == nil || len(c.m) >= attrValuesSize {
		c.m = map[string]attrValuesEntry{}
	}
	c.m[key] = attrValuesEntry{rows: rows, expires: c.clock().Add(attrValuesTTL)}
}

func (c *attrValuesCache) reset() {
	c.mu.Lock()
	c.gen++
	c.m = nil
	c.mu.Unlock()
}
