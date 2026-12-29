package redirect

import (
	"bytes"
	"context"
	"log/slog"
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

// sourceStore serves other rules to a context carrying a content source.
type sourceStore struct {
	*fakeStore
	asOf []*Redirect
}

func (s *sourceStore) GetActiveRedirects(ctx context.Context) ([]*Redirect, error) {
	if contentsource.From(ctx) != nil {
		return s.asOf, nil
	}
	return s.fakeStore.GetActiveRedirects(ctx)
}

func TestCheckRedirectAsOfUsesOwnRulesAndCountsNoHit(t *testing.T) {
	old := &Redirect{SourcePath: "/old", TargetURL: "/live"}
	past := &Redirect{SourcePath: "/old", TargetURL: "/past"}
	past.ID = old.ID
	store := &sourceStore{fakeStore: newFakeStore(old), asOf: []*Redirect{past}}
	past.IsActive, past.StatusCode = true, 301
	s := NewServiceWithStore(store, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	defer s.Close()

	ctx := contentsource.With(context.Background(), &memoSource{memo: map[string]any{}})
	got := s.CheckRedirect(ctx, "/old")
	if got == nil || got.TargetURL != "/past" {
		t.Fatalf("as-of redirect = %+v, want the source's rule", got)
	}
	if s.cache != nil {
		t.Fatal("as-of rules reached the process cache")
	}
	if len(s.hitCh) != 0 {
		t.Fatal("as-of lookup queued a hit")
	}

	got = s.CheckRedirect(context.Background(), "/old")
	if got == nil || got.TargetURL != "/live" {
		t.Fatalf("live redirect = %+v, want the live rule", got)
	}
	if s.cache == nil {
		t.Fatal("live lookup did not fill its cache")
	}
}
