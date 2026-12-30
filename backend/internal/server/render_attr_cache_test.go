package server

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
)

func attrCacheFixture(t *testing.T) (*Server, *renderData, *int) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{logger: logger, entityService: entity.NewService(nil, nil, logger)}
	d := newRenderData(s)
	s.renderData = d
	calls := new(int)
	var mu sync.Mutex
	d.attrQuery = func(_ context.Context, _ []string, attr string, _ int) ([]entity.AttrValueCount, error) {
		mu.Lock()
		defer mu.Unlock()
		*calls++
		return []entity.AttrValueCount{{Value: attr, Count: *calls}}, nil
	}
	return s, d, calls
}

func TestAttrValues_CacheHitSkipsQuery(t *testing.T) {
	_, d, calls := attrCacheFixture(t)
	first := d.AttrValues("post", "city", 10)
	second := d.AttrValues("post", "city", 10)
	if *calls != 1 || len(first) != 1 || first[0] != second[0] {
		t.Fatalf("calls = %d, first %v second %v; want one query", *calls, first, second)
	}
	d.AttrValues("post", "city", 20) // a different limit is another key
	d.AttrValues("post", "region", 10)
	if *calls != 3 {
		t.Fatalf("calls = %d, want 3 for distinct keys", *calls)
	}
}

func TestAttrValues_ExpiresAfterTTL(t *testing.T) {
	_, d, calls := attrCacheFixture(t)
	now := time.Now()
	d.attrs.now = func() time.Time { return now }
	d.AttrValues("post", "city", 10)
	now = now.Add(attrValuesTTL + time.Second)
	d.AttrValues("post", "city", 10)
	if *calls != 2 {
		t.Fatalf("calls = %d, want 2 after the TTL", *calls)
	}
}

func TestAttrValues_WriteInvalidates(t *testing.T) {
	s, d, calls := attrCacheFixture(t)
	d.AttrValues("post", "city", 10)
	s.invalidateEntityRendered(context.Background(), [16]byte{1})
	d.AttrValues("post", "city", 10)
	if *calls != 2 {
		t.Fatalf("calls = %d, want a re-query after an entity write", *calls)
	}
	s.invalidateRendered(context.Background())
	d.AttrValues("post", "city", 10)
	if *calls != 3 {
		t.Fatalf("calls = %d, want a re-query after a global invalidation", *calls)
	}
}

// A read that started before a write must not store its (older) rows.
func TestAttrValues_InFlightReadDroppedByReset(t *testing.T) {
	var c attrValuesCache
	_, gen, _ := c.get("k")
	c.reset()
	c.put("k", gen, []entity.AttrValueCount{{Value: "old", Count: 1}})
	if _, _, ok := c.get("k"); ok {
		t.Fatal("rows read before a reset were stored")
	}
}

func TestAttrValues_BoundedAndLocaleScoped(t *testing.T) {
	var c attrValuesCache
	_, gen, _ := c.get("x")
	for i := range attrValuesSize + 10 {
		c.put(attrValuesKey(nil, []string{"s"}, "a", i+1), gen, nil)
	}
	if len(c.m) > attrValuesSize {
		t.Fatalf("cache holds %d entries, cap %d", len(c.m), attrValuesSize)
	}
	if attrValuesKey([]string{"en"}, []string{"s"}, "a", 1) == attrValuesKey([]string{"fr"}, []string{"s"}, "a", 1) {
		t.Fatal("locale scopes share a key")
	}
}

func TestAttrValues_ConcurrentUse(t *testing.T) {
	s, d, _ := attrCacheFixture(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				d.AttrValues("post", "city", 10+i%3)
				if i%4 == 0 {
					s.resetAttrValues()
				}
			}
		}()
	}
	wg.Wait()
}

// BenchmarkAttrValuesCached is the cost of a render's attrValues call once the
// result is cached (no query).
func BenchmarkAttrValuesCached(b *testing.B) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := newRenderData(&Server{logger: logger, entityService: entity.NewService(nil, nil, logger)})
	d.attrQuery = func(context.Context, []string, string, int) ([]entity.AttrValueCount, error) {
		return make([]entity.AttrValueCount, 100), nil
	}
	d.AttrValues("post", "city", 100)
	b.ResetTimer()
	for range b.N {
		d.AttrValues("post", "city", 100)
	}
}
