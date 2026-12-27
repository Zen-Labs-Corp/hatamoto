package i18nstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

var testCat = i18n.MustCatalog(
	i18n.Entry{ID: "core.test.hello", Text: "Hello"},
	i18n.Entry{ID: "core.test.greet", Text: "Hi {name}"},
	i18n.Entry{ID: "core.test.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func seamStore(load func(context.Context) (i18n.Overrides, error)) *Store {
	s := New(nil, quiet(), testCat)
	s.loader = load
	return s
}

func TestGetCachesWithinTTL(t *testing.T) {
	calls := 0
	s := seamStore(func(context.Context) (i18n.Overrides, error) {
		calls++
		return i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}}, nil
	})
	ctx := context.Background()
	s.Get(ctx)
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("got %q", got)
	}
	if calls != 1 {
		t.Fatalf("loads = %d, want 1", calls)
	}
	s.Invalidate()
	s.Get(ctx)
	if calls != 2 {
		t.Fatalf("loads after Invalidate = %d, want 2", calls)
	}
}

func TestGetCachesEmptyTable(t *testing.T) {
	calls := 0
	s := seamStore(func(context.Context) (i18n.Overrides, error) { calls++; return nil, nil })
	for i := 0; i < 3; i++ {
		s.Get(context.Background())
	}
	if calls != 1 {
		t.Fatalf("loads = %d, want 1", calls)
	}
}

func TestGetServesStaleOnError(t *testing.T) {
	fail := false
	s := seamStore(func(context.Context) (i18n.Overrides, error) {
		if fail {
			return nil, errors.New("down")
		}
		return i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}}, nil
	})
	ctx := context.Background()
	s.Get(ctx)
	// Expire the snapshot without dropping it.
	s.mu.Lock()
	s.loadedAt = s.loadedAt.Add(-2 * cacheTTL)
	s.mu.Unlock()
	fail = true
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("stale snapshot not served: %q", got)
	}
}

func TestGetEnglishOnlyWithoutSnapshot(t *testing.T) {
	s := seamStore(func(context.Context) (i18n.Overrides, error) { return nil, errors.New("down") })
	sn := s.Get(context.Background())
	if sn == nil || sn.HasOverrides() {
		t.Fatalf("want an English-only snapshot, got %v", sn)
	}
	if got := sn.For("fr").T("core.test.hello"); got != "Hello" {
		t.Errorf("got %q", got)
	}
}

func TestSetValidatesBeforeSQL(t *testing.T) {
	s := New(nil, quiet(), testCat) // nil db: any SQL would panic
	ctx := context.Background()
	if err := s.Set(ctx, "x y", "core.test.hello", "Hi"); !errors.Is(err, ErrInvalidLocale) {
		t.Errorf("invalid locale: %v", err)
	}
	for _, tc := range []struct{ key, text string }{
		{"core.test.nope", "Hi"},
		{"core.test.hello:other", "Hi"},
		{"core.test.hello", "<b>"},
		{"core.test.greet", "Hi {other}"},
	} {
		if err := s.Set(ctx, "fr", tc.key, tc.text); err == nil {
			t.Errorf("Set(%q, %q) accepted", tc.key, tc.text)
		}
	}
}

func TestSetManyRefusesBeforeSQL(t *testing.T) {
	s := NewStatic(testCat, nil)
	ctx := context.Background()
	if err := s.SetMany(ctx, "x y", map[string]string{"core.test.hello": "[fr] Hello"}); !errors.Is(err, ErrInvalidLocale) {
		t.Errorf("invalid locale: %v", err)
	}
	for _, rows := range []map[string]string{
		{"core.test.nope": "[fr] x"},
		{"core.test.greet": "[fr] Hi {other}"},
		{"core.test.hello": "[fr] Hello", "core.test.greet": "[fr] Hi"},
	} {
		err := s.SetMany(ctx, "fr", rows)
		if err == nil || errors.Is(err, errReadOnly) {
			t.Errorf("SetMany(%v) = %v, want a validation error", rows, err)
		}
	}
	if err := s.SetMany(ctx, "fr", map[string]string{"core.test.hello": "[fr] Hello"}); !errors.Is(err, errReadOnly) {
		t.Errorf("valid rows on a static store: %v", err)
	}
	if err := s.SetMany(ctx, "fr", nil); err != nil {
		t.Errorf("empty rows: %v", err)
	}
}

func TestSnapshotForMemoAllocs(t *testing.T) {
	s := NewStatic(testCat, i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}})
	sn := s.Get(context.Background())
	sn.For("en")
	sn.For("fr")
	if n := testing.AllocsPerRun(100, func() { _ = sn.For("en").T("core.test.hello") }); n != 0 {
		t.Errorf("warm For(en).T allocs = %v, want 0", n)
	}
	if got := sn.For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("fr = %q", got)
	}
	if got := sn.For("en").T("core.test.hello"); got != "Hello" {
		t.Errorf("en = %q", got)
	}
}

func TestSnapshotMemoCap(t *testing.T) {
	s := NewStatic(testCat, i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}})
	sn := s.Get(context.Background())
	for i := 0; i < 100; i++ {
		loc := fmt.Sprintf("fr-x-t%d", i)
		if got := sn.For(loc).T("core.test.hello"); got != "[fr] Hello" {
			t.Fatalf("%s = %q", loc, got)
		}
	}
	count := 0
	sn.memo.Range(func(any, any) bool { count++; return true })
	if count > maxMemo {
		t.Errorf("memo holds %d entries, cap %d", count, maxMemo)
	}
}

func TestStaticWritesRefused(t *testing.T) {
	s := NewStatic(testCat, nil)
	ctx := context.Background()
	if s.Set(ctx, "fr", "core.test.hello", "Hi") == nil || s.Delete(ctx, "fr", "core.test.hello") == nil {
		t.Error("static store accepted a write")
	}
	if _, err := s.List(ctx, "fr"); err == nil {
		t.Error("static store listed")
	}
	s.Invalidate() // no-op, must not drop the fixed snapshot
	if s.Get(ctx) == nil {
		t.Error("nil snapshot")
	}
}

func TestInvalidateKeepsStaleFallback(t *testing.T) {
	fail := false
	s := seamStore(func(context.Context) (i18n.Overrides, error) {
		if fail {
			return nil, errors.New("down")
		}
		return i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}}, nil
	})
	ctx := context.Background()
	s.Get(ctx)
	s.Invalidate()
	fail = true
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("after Invalidate and a failed reload got %q, want the old override", got)
	}
}

func TestFailedFirstLoadIsNotRetriedWithinWindow(t *testing.T) {
	calls := 0
	s := seamStore(func(context.Context) (i18n.Overrides, error) { calls++; return nil, errors.New("down") })
	for i := 0; i < 5; i++ {
		s.Get(context.Background())
	}
	if calls != 1 {
		t.Fatalf("loads = %d, want 1 within the error window", calls)
	}
}

func TestSnapshotMemoCountMatchesEntries(t *testing.T) {
	s := NewStatic(testCat, i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}})
	sn := s.Get(context.Background())
	var wg sync.WaitGroup
	start := make(chan struct{})
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 32; i++ {
				sn.For(fmt.Sprintf("fr-x-t%d", i))
			}
		}()
	}
	close(start)
	wg.Wait()
	count := 0
	sn.memo.Range(func(any, any) bool { count++; return true })
	if got := int(sn.n.Load()); got != count {
		t.Errorf("counter %d != %d memo entries", got, count)
	}
}

func TestApplyRefusesBeforeSQL(t *testing.T) {
	s := NewStatic(testCat, nil)
	ctx := context.Background()
	hello := map[string]string{"core.test.hello": "[fr] Hello"}
	for name, c := range map[string]struct {
		set   map[string]string
		clear []string
	}{
		"bad row":   {map[string]string{"core.test.greet": "[fr] Hi {other}"}, nil},
		"both":      {hello, []string{"core.test.hello"}},
		"empty key": {nil, []string{""}},
		"long key":  {nil, []string{strings.Repeat("a", 141)}},
	} {
		err := s.Apply(ctx, "fr", c.set, c.clear)
		if err == nil || errors.Is(err, errReadOnly) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	if err := s.Apply(ctx, "fr", nil, nil); err != nil {
		t.Errorf("nothing to do: %v", err)
	}
	if err := s.Apply(ctx, "fr", nil, []string{"core.test.gone"}); !errors.Is(err, errReadOnly) {
		t.Errorf("valid clear on a static store: %v", err)
	}
}
