package siteconfig

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
)

// memoSource is a content source that only memoises.
type memoSource struct{ memo map[string]any }

func (*memoSource) At() (time.Time, bool)  { return time.Time{}, true }
func (*memoSource) ReadOnly() bool         { return true }
func (*memoSource) Relation(string) string { return "" }
func (*memoSource) Tables() []string       { return nil }
func (s *memoSource) Memo(key string, build func() (any, error)) (any, error) {
	if v, ok := s.memo[key]; ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	s.memo[key] = v
	return v, nil
}

func TestGetAsOfBypassesProcessCache(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := seamStore(func(context.Context) (*Config, error) {
		calls.Add(1)
		return &Config{CompanyName: "c"}, nil
	})
	ctx := contentsource.With(context.Background(), &memoSource{memo: map[string]any{}})

	a, err := s.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a != b || calls.Load() != 1 {
		t.Fatalf("as-of loads = %d, same pointer %v; want one load", calls.Load(), a == b)
	}
	if s.Cached() != nil {
		t.Fatal("as-of config reached the process cache")
	}

	live, err := s.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || s.Cached() == nil {
		t.Fatalf("live loads = %d, cached = %v", calls.Load(), s.Cached() != nil)
	}
	if live == a {
		t.Fatal("live and as-of configs share a pointer")
	}
}
