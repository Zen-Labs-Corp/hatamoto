package server

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/packages"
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

func TestAsOfConcurrentMissesBuildOnce(t *testing.T) {
	owner := uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: owner, Role: "owner"}})
	g.sources = &asOfCache{now: time.Now}
	at := asOfTestNow.Add(-24 * time.Hour)

	var builds, engines atomic.Int32
	entered := make(chan struct{}, 2)
	g.build = func(context.Context, time.Time, asOfTheme) (*asOfSource, error) {
		builds.Add(1)
		select {
		case entered <- struct{}{}:
		default:
		}
		time.Sleep(200 * time.Millisecond)
		src := newAsOfSource(at, time.Time{})
		src.buildEngine = func(*asOfSource) (*render.Engine, error) {
			engines.Add(1)
			return render.New(render.Options{})
		}
		return src, nil
	}
	newReq := func() *http.Request {
		return asOfRequest("/about",
			&http.Cookie{Name: asOfCookie, Value: g.sign(at, owner, asOfTestNow.Add(time.Hour))},
			&http.Cookie{Name: auth.SessionCookieName, Value: "owner"})
	}

	var wg sync.WaitGroup
	got := make([]*asOfSource, 2)
	call := func(i int) {
		defer wg.Done()
		src, ok := g.requestSource(newReq())
		if !ok {
			t.Errorf("caller %d: no source", i)
			return
		}
		if _, err := src.engineFor(); err != nil {
			t.Errorf("caller %d: engine: %v", i, err)
		}
		got[i] = src
	}
	wg.Add(2)
	go call(0)
	<-entered
	go call(1)
	wg.Wait()

	if n := builds.Load(); n != 1 {
		t.Errorf("source builds = %d, want 1", n)
	}
	if n := engines.Load(); n != 1 {
		t.Errorf("engine builds = %d, want 1", n)
	}
	if got[0] == nil || got[0] != got[1] {
		t.Errorf("callers got different sources: %p %p", got[0], got[1])
	}
}

func TestAsOfBuildErrorNotCached(t *testing.T) {
	owner := uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: owner, Role: "owner"}})
	g.sources = &asOfCache{now: time.Now}
	at := asOfTestNow.Add(-24 * time.Hour)
	var builds int
	g.build = func(context.Context, time.Time, asOfTheme) (*asOfSource, error) {
		builds++
		return nil, errors.New("boom")
	}
	r := func() *http.Request {
		return asOfRequest("/about",
			&http.Cookie{Name: asOfCookie, Value: g.sign(at, owner, asOfTestNow.Add(time.Hour))},
			&http.Cookie{Name: auth.SessionCookieName, Value: "owner"})
	}
	for range 2 {
		if _, ok := g.requestSource(r()); ok {
			t.Fatal("failed build returned a source")
		}
	}
	if builds != 2 {
		t.Errorf("builds = %d, want 2 (errors are not cached)", builds)
	}
}

func TestAsOfCacheDegradedSourceRebuiltWithin15s(t *testing.T) {
	const maxTransient = 15 * time.Second // a failure that may pass is retried within 15 s
	now := asOfTestNow
	c := &asOfCache{now: func() time.Time { return now }}
	bad, good := newAsOfSource(asOfTestNow, time.Time{}), newAsOfSource(asOfTestNow, time.Time{})
	bad.transient.Store(true) // a history read failed while building it
	c.put("bad", bad)
	c.put("good", good)
	now = asOfTestNow.Add(maxTransient + time.Second)
	if c.get("bad") != nil {
		t.Errorf("degraded source served %v after it was built", maxTransient+time.Second)
	}
	if c.get("good") != good {
		t.Error("healthy source expired early")
	}
}

func TestAsOfSourceEngineFallbackIsShortLived(t *testing.T) {
	const maxTransient = 15 * time.Second // a failed theme engine is retried within 15 s
	s := &Server{logger: slog.New(slog.DiscardHandler)}
	broken := fstest.MapFS{"partials/scripts.html": {Data: []byte(`{{define "scripts"}}{{broken`)}}
	a, err := s.asOfSourceFor(context.Background(), asOfTestNow, asOfTheme{Key: "k", Layers: []fs.FS{broken}})
	if err != nil {
		t.Fatal(err)
	}
	if eng, err := a.engineFor(); err != nil || eng == nil {
		t.Fatalf("fallback engine: %v", err)
	}
	if !a.degraded() {
		t.Fatal("a failed theme engine must not pin the built-in fallback for the full TTL")
	}
	now := asOfTestNow
	c := &asOfCache{now: func() time.Time { return now }}
	c.put("k", a)
	now = now.Add(maxTransient + time.Second)
	if c.get("k") != nil {
		t.Errorf("fallback source served %v after it was built", maxTransient+time.Second)
	}
}

func TestAsOfSourceOldThemeInvalidFallsBackToToday(t *testing.T) {
	s := &Server{logger: slog.New(slog.DiscardHandler)}
	// parses, but fails when the smoke render executes it
	broken := fstest.MapFS{"partials/footer.html": {Data: []byte(`{{define "footer"}}{{len 3}}{{end}}`)}}
	info := &asOfThemeInfo{Name: "kiri", Version: "1.0.0"}
	reported := 0
	th := asOfTheme{Key: "v|k", Old: true, Layers: []fs.FS{broken}, Info: info, invalid: func(error) { reported++ }}
	a, err := s.asOfSourceFor(context.Background(), asOfTestNow, th)
	if err != nil {
		t.Fatal(err)
	}
	if eng, err := a.engineFor(); err != nil || eng == nil {
		t.Fatalf("today's engine: %v", err)
	}
	if a.old || a.themeInfo == nil || a.themeInfo.Fallback != packages.FallbackInvalid {
		t.Fatalf("old = %v, info = %+v", a.old, a.themeInfo)
	}
	if !strings.Contains(a.themeNote, "could not be loaded") || !strings.Contains(a.themeNote, "kiri 1.0.0") {
		t.Errorf("note = %q", a.themeNote)
	}
	if reported != 1 {
		t.Errorf("invalid reported %d times, want 1", reported)
	}
	if !a.degraded() {
		t.Error("the fallback source must be rebuilt soon, from the cached invalid result")
	}
	if info.Fallback != "" {
		t.Errorf("the shared theme info was changed: %+v", info)
	}
}

func TestAsOfSourceOldThemeBuildsOnce(t *testing.T) {
	s := &Server{logger: slog.New(slog.DiscardHandler)}
	good := fstest.MapFS{"partials/footer.html": {Data: []byte(`{{define "footer"}}<footer>old</footer>{{end}}`)}}
	reported := 0
	th := asOfTheme{Key: "v|k", Old: true, Layers: []fs.FS{good}, Info: &asOfThemeInfo{Name: "kiri", Version: "1.0.0"}, invalid: func(error) { reported++ }}
	a, err := s.asOfSourceFor(context.Background(), asOfTestNow, th)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.engineFor()
	if err != nil || first == nil {
		t.Fatalf("engine: %v", err)
	}
	if second, _ := a.engineFor(); second != first {
		t.Error("a second engineFor built another engine")
	}
	if !a.old || reported != 0 || a.degraded() {
		t.Errorf("old = %v, reported = %d, degraded = %v", a.old, reported, a.degraded())
	}
}
