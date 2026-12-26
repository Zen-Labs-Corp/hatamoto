package server

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/render"
)

var _ contentsource.Source = (*asOfSource)(nil)

func TestAsOfSourceRelations(t *testing.T) {
	a := newAsOfSource(asOfTestNow, time.Time{})
	want := append(history.Tables(), asOfCommentsTable, asOfCommentEntitiesTable)
	if got := a.Tables(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Tables = %v, want %v", got, want)
	}
	for _, tbl := range want {
		if a.Relation(tbl) == "" {
			t.Errorf("no relation for %s", tbl)
		}
	}
	if a.Relation("hatamoto_users") != "" {
		t.Error("relation for a table that is not content")
	}
	if rel := a.Relation(asOfCommentsTable); !strings.Contains(rel, "2026-03-01T12:00:00Z") || !strings.Contains(rel, "approved_at") {
		t.Errorf("comments relation = %s", rel)
	}
	if !a.ReadOnly() {
		t.Error("as-of source is writable")
	}
}

func TestAsOfSourceClampsToStart(t *testing.T) {
	start := asOfTestNow.Add(-24 * time.Hour)
	early := newAsOfSource(start.Add(-time.Hour), start)
	if at, ok := early.At(); !ok || !at.Equal(start) {
		t.Errorf("At = %v %v, want the history start %v", at, ok, start)
	}
	if !early.requested.Equal(start.Add(-time.Hour)) {
		t.Errorf("requested = %v", early.requested)
	}
	late := newAsOfSource(start.Add(time.Hour), start)
	if at, _ := late.At(); !at.Equal(start.Add(time.Hour)) {
		t.Errorf("At = %v, want the requested time", at)
	}
	if at, _ := newAsOfSource(start.Add(-time.Hour), time.Time{}).At(); !at.Equal(start.Add(-time.Hour)) {
		t.Errorf("unknown start clamped: %v", at)
	}
}

func TestAsOfSourceMemo(t *testing.T) {
	a := newAsOfSource(asOfTestNow, time.Time{})
	builds := 0
	for i := 0; i < 3; i++ {
		v, err := a.Memo("k", func() (any, error) { builds++; return 42, nil })
		if err != nil || v != 42 {
			t.Fatalf("Memo = %v %v", v, err)
		}
	}
	if builds != 1 {
		t.Errorf("built %d times, want 1", builds)
	}
	boom := errors.New("boom")
	if _, err := a.Memo("e", func() (any, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	v, err := a.Memo("e", func() (any, error) { return "ok", nil })
	if err != nil || v != "ok" {
		t.Errorf("error was kept: %v %v", v, err)
	}
}

func TestAsOfCacheLRU(t *testing.T) {
	now := asOfTestNow
	c := &asOfCache{now: func() time.Time { return now }}
	srcs := map[string]*asOfSource{}
	for _, k := range []string{"a", "b", "c", "d"} {
		srcs[k] = newAsOfSource(asOfTestNow, time.Time{})
		c.put(k, srcs[k])
	}
	if c.get("a") != srcs["a"] { // a becomes most recently used
		t.Fatal("a missing")
	}
	c.put("e", newAsOfSource(asOfTestNow, time.Time{})) // evicts b, the least recently used
	if c.get("b") != nil {
		t.Error("b should be evicted")
	}
	for _, k := range []string{"a", "c", "d", "e"} {
		if c.get(k) == nil {
			t.Errorf("%s evicted", k)
		}
	}
	if len(c.entries) != asOfCacheSize {
		t.Errorf("size = %d", len(c.entries))
	}
	now = now.Add(asOfCacheTTL + time.Second)
	if c.get("a") != nil {
		t.Error("expired entry returned")
	}
}

func TestAsOfRequestSource(t *testing.T) {
	g := newTestAsOfGate(nil)
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Cookie", "a=b; theme=dark")
	if src, ok := g.requestSource(r); ok || src != nil {
		t.Fatal("source without a cookie")
	}
	if n := testing.AllocsPerRun(100, func() { g.requestSource(r) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
	var nilGate *asOfGate
	if _, ok := nilGate.requestSource(r); ok {
		t.Error("nil gate returned a source")
	}
}

func TestClampPrev(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	before, after := start.Add(-time.Hour), start.Add(time.Hour)
	if got := clampPrev(&before, start); got != nil {
		t.Errorf("prev before start kept: %v", got)
	}
	if got := clampPrev(&after, start); got != &after {
		t.Errorf("prev after start dropped: %v", got)
	}
	if got := clampPrev(&before, time.Time{}); got != &before {
		t.Errorf("prev with unknown start dropped: %v", got)
	}
	if got := clampPrev(nil, start); got != nil {
		t.Errorf("nil prev: %v", got)
	}
}

func TestAsOfCacheExpiresDegradedSourceSoon(t *testing.T) {
	now := asOfTestNow
	c := &asOfCache{now: func() time.Time { return now }}
	bad := newAsOfSource(asOfTestNow, time.Time{})
	bad.buildEngine = func(*asOfSource) (*render.Engine, error) { return nil, errors.New("db down") }
	good := newAsOfSource(asOfTestNow, time.Time{})
	c.put("bad", bad)
	c.put("good", good)
	if _, err := bad.engineFor(); err == nil || !bad.degraded() {
		t.Fatalf("engine failure: err=%v degraded=%v", err, bad.degraded())
	}
	now = asOfTestNow.Add(asOfTransientTTL - time.Second)
	if c.get("bad") != bad || c.get("good") != good {
		t.Fatal("both sources must be served before the short TTL")
	}
	now = asOfTestNow.Add(asOfTransientTTL + time.Second)
	if c.get("bad") != nil {
		t.Error("degraded source served past the short TTL")
	}
	if c.get("good") != good {
		t.Error("healthy source expired early")
	}
	now = asOfTestNow.Add(asOfCacheTTL + time.Second)
	if c.get("good") != nil {
		t.Error("healthy source served past the TTL")
	}
}

func TestAsOfSourceTodayFailureDegrades(t *testing.T) {
	a := newAsOfSource(asOfTestNow, time.Time{})
	a.buildToday = func(*asOfSource) (*render.Engine, error) { return nil, errors.New("boom") }
	if _, err := a.todayEngine(); err == nil || !a.degraded() {
		t.Fatalf("today failure: err=%v degraded=%v", err, a.degraded())
	}
}

func TestAsOfSourceForPropagatesTransientTheme(t *testing.T) {
	s := &Server{}
	for _, transient := range []bool{false, true} {
		a, err := s.asOfSourceFor(context.Background(), asOfTestNow, asOfTheme{Key: "k", Transient: transient})
		if err != nil {
			t.Fatal(err)
		}
		if a.degraded() != transient {
			t.Errorf("theme Transient=%v: source degraded=%v", transient, a.degraded())
		}
	}
}

func TestAsOfGateThemeErrorIsTransient(t *testing.T) {
	g := &asOfGate{themeAt: func(context.Context, time.Time) (asOfTheme, error) { return asOfTheme{}, errors.New("db down") }}
	th := g.theme(context.Background(), asOfTestNow)
	if !th.Transient || th.Key != defaultThemeKey || !strings.Contains(th.Note, "db down") {
		t.Errorf("theme after a read error = %+v", th)
	}
}
