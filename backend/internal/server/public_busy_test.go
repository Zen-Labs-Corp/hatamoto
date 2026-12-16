package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/seo"
)

func TestBusyPoolAnswersThemed503(t *testing.T) {
	f := newRenderFixture(t)
	f.h.buildView = func(context.Context, *http.Request, *routeResult) (*render.PageView, error) {
		t.Error("the 503 page must not build a view (it would touch the pool)")
		return nil, errors.New("unexpected")
	}
	f.next = func() (*routeResult, pageOutcome, error) {
		return nil, pageOutcome{}, fmt.Errorf("load: %w", database.ErrPoolBusy)
	}
	w := f.get("/x")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After = %q", got)
	}
	if !strings.Contains(w.Body.String(), "<html") {
		t.Errorf("not the themed error page: %q", w.Body.String())
	}
	if len(f.cache.sets) != 0 {
		t.Error("503 cached")
	}
}

func TestBusyPoolFromLoaderFailureIs503(t *testing.T) {
	f := newRenderFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		return nil, pageOutcome{}, loadFailure(fmt.Errorf("get: %w", database.ErrPoolBusy), "failed to get page")
	}
	if w := f.get("/x"); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("status = %d, Retry-After = %q", w.Code, w.Header().Get("Retry-After"))
	}
	f.next = func() (*routeResult, pageOutcome, error) {
		return nil, pageOutcome{}, loadFailure(errors.New("db"), "failed to get page")
	}
	if w := f.get("/x"); w.Code != http.StatusInternalServerError {
		t.Fatalf("other failures stay 500, got %d", w.Code)
	}
}

func TestPublicAcquireBoundMarksPublicRoutesOnly(t *testing.T) {
	f := newRenderFixture(t)
	var seen = map[string]time.Duration{}
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			seen[name] = database.AcquireBound(r.Context())
		}
	}
	r, h := baseRouter()
	r.Group("/api/v1").HandleFunc("GET /bound", record("api"))
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: record("robots"), sitemap: record("sitemap"),
		subSitemap: record("sub"), llms: record("llms"), llmsFull: record("full"), xsl: stub("xsl"), formPost: stub("form"),
		acquireBound: 1500 * time.Millisecond, llmsAcquireBound: 20 * time.Second,
	})
	getPath(h, "/llms.txt")
	getPath(h, "/llms-full.txt")
	getPath(h, "/robots.txt")
	getPath(h, "/sitemap.xml")
	getPath(h, "/sitemap-posts.xml")
	getPath(h, "/api/v1/bound")
	for _, name := range []string{"robots", "sitemap"} {
		if seen[name] != 1500*time.Millisecond {
			t.Errorf("%s bound = %s, want 1.5s", name, seen[name])
		}
	}
	for _, name := range []string{"llms", "full"} {
		if seen[name] != 20*time.Second {
			t.Errorf("%s bound = %s, want 20s", name, seen[name])
		}
	}
	if seen["api"] != 0 {
		t.Errorf("api bound = %s, want none", seen["api"])
	}
}

// The llms files outlast the public page bound: a slow build still answers 200
// under its own bound, and the control proves the bound is what decides.
func TestLLMsOwnBoundOutlastsPublicBound(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bound time.Duration
		want  int
	}{
		{"own bound", 5 * time.Second, http.StatusOK},
		{"control", time.Millisecond, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRenderFixture(t)
			s := llmsTestServer(`{}`)
			build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
				time.Sleep(100 * time.Millisecond)
				return llmsResult{base: base, body: []byte("# Acme Studio\n")}, nil
			}
			r, h := baseRouter()
			mountRenderRoutes(r, renderRoutes{
				pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
				subSitemap: stub("sub"), xsl: stub("xsl"), formPost: stub("form"),
				llms:         func(w http.ResponseWriter, r *http.Request) { s.serveLLMsWith(w, r, false, build) },
				acquireBound: time.Millisecond, llmsAcquireBound: tc.bound,
			})
			w := getPath(h, "/llms.txt")
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
			if tc.want == http.StatusOK && w.Body.String() != "# Acme Studio\n" {
				t.Fatalf("body = %q", w.Body.String())
			}
		})
	}
}

func TestPublicAcquireBoundDisabled(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		var got time.Duration
		h := publicAcquireBound(d, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = database.AcquireBound(r.Context())
		}))
		h.ServeHTTP(nil, httptest.NewRequest(http.MethodGet, "/", nil))
		if got != 0 {
			t.Errorf("d=%s: bound = %s, want none", d, got)
		}
	}
}

// A caller that swallows a pool-busy error (menus, fonts, settings) leaves a
// page without data: it must answer 503, never be cached or sent public.
func TestSwallowedPoolBusyIsNotCachedOrServed(t *testing.T) {
	f := newRenderFixture(t)
	f.next = okPage("About")
	inner := f.h.buildView
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		database.NotePoolBusy(ctx) // e.g. the menu lookup gave up and rendered empty
		return inner(ctx, r, rr)
	}
	w := f.get("/about", func(r *http.Request) {
		*r = *r.WithContext(database.WithAcquireBound(r.Context(), time.Second))
	})
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("status = %d, Retry-After = %q", w.Code, w.Header().Get("Retry-After"))
	}
	if strings.Contains(w.Header().Get("Cache-Control"), "public") {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	if len(f.cache.sets) != 0 {
		t.Errorf("degraded page cached: %v", f.cache.sets)
	}
}

func TestPoolBusyHitSkipsSitemapAndFeedCache(t *testing.T) {
	c := cache.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s := &Server{
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		infra:  &Infrastructure{Cache: c},
		cfg:    &config.Config{PublicSite: config.PublicSiteConfig{BaseURL: "https://x.io"}},
	}
	busy := database.WithAcquireBound(context.Background(), time.Second)
	database.NotePoolBusy(busy)
	r := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil).WithContext(busy)
	s.cacheSitemapXML(r, "index", []byte("<urlset/>"))
	s.cacheFeed(busy, "feed-key", []byte("<rss/>"))
	if b, _ := c.Get(busy, cache.SitemapKey("index")); len(b) > 0 {
		t.Error("degraded sitemap cached")
	}
	if b, _ := c.Get(busy, "feed-key"); len(b) > 0 {
		t.Error("degraded feed cached")
	}
	ok := database.WithAcquireBound(context.Background(), time.Second)
	s.cacheSitemapXML(r.WithContext(ok), "index", []byte("<urlset/>"))
	s.cacheFeed(ok, "feed-key", []byte("<rss/>"))
	if b, err := c.Get(ok, cache.SitemapKey("index")); err != nil || len(b) == 0 {
		t.Errorf("healthy sitemap not cached: %v", err)
	}
	if b, err := c.Get(ok, "feed-key"); err != nil || len(b) == 0 {
		t.Errorf("healthy feed not cached: %v", err)
	}
}

// Routes other than HTML pages (robots.txt, sitemaps, feeds, llms.txt, form
// pages) answer 503 + Retry-After, never cached, when a bounded acquire gave up
// -- whether they degraded to a 200 or failed with a 500.
func TestBusyPoolAnswers503OnNonPageRoutes(t *testing.T) {
	f := newRenderFixture(t)
	s := &Server{robotsPolicy: fakeRobotsStore{err: fmt.Errorf("denied: %w", database.ErrPoolBusy)}}
	busyThen := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			database.NotePoolBusy(r.Context())
			w.Header().Set("Cache-Control", "public, max-age=3600")
			w.WriteHeader(code)
			_, _ = w.Write([]byte("partial"))
		}
	}
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: s.handleRobots, sitemap: busyThen(http.StatusInternalServerError),
		subSitemap: busyThen(http.StatusInternalServerError), llms: busyThen(http.StatusOK), xsl: stub("xsl"),
		formPost: stub("form"), feed: busyThen(http.StatusInternalServerError),
		formPage: busyThen(http.StatusInternalServerError), acquireBound: time.Second, llmsAcquireBound: time.Second,
	})
	for _, p := range []string{"/robots.txt", "/sitemap.xml", "/sitemap-posts.xml", "/llms.txt", "/feed.xml", "/f/contact"} {
		w := getPath(h, p)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" {
			t.Errorf("%s: status = %d, Retry-After = %q", p, w.Code, w.Header().Get("Retry-After"))
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q", p, cc)
		}
		if strings.Contains(w.Body.String(), "partial") {
			t.Errorf("%s: degraded body leaked: %q", p, w.Body.String())
		}
	}
}

// Without a flagged acquire the converter is invisible.
func TestBusyConverterPassesHealthyAnswers(t *testing.T) {
	h := publicAcquireBound(time.Second, nil)(busyConverter(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("ok"))
	})))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusTeapot || w.Body.String() != "ok" || w.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("%d %q %v", w.Code, w.Body.String(), w.Header())
	}
}

// getThroughBusyConverter serves path the way the router does for a public
// page: bounded request context, handler wrapped in busyConverter.
func getThroughBusyConverter(f *renderFixture, path string) *httptest.ResponseRecorder {
	h := busyConverter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path == "/" {
			f.h.handleRenderHome(w, r)
		} else {
			f.h.handleRenderCatchAll(w, r)
		}
	}))
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(database.WithAcquireBound(r.Context(), time.Second))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A page in the cache is served as a 200 even when the pool is starved and the
// URL snapshot gave up with a pool-busy flag.
func TestStarvedPoolStillServesCachedPage(t *testing.T) {
	for _, path := range []string{"/", "/about"} {
		t.Run(path, func(t *testing.T) {
			f := newRenderFixture(t)
			f.next = okPage("About")
			if w := f.get(path); w.Code != http.StatusOK {
				t.Fatalf("warm: status %d", w.Code)
			}
			f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
				database.NotePoolBusy(ctx)
				return nil, fmt.Errorf("waiting for shared load: %w", database.ErrPoolBusy)
			}
			w := getThroughBusyConverter(f, path)
			if w.Code != http.StatusOK {
				t.Fatalf("cached page under a starved pool: status %d, want 200", w.Code)
			}
		})
	}
}

// A page that has to be built while the snapshot is unavailable is still a 503.
func TestStarvedPoolUncachedPageIs503(t *testing.T) {
	f := newRenderFixture(t)
	f.next = okPage("About")
	f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
		database.NotePoolBusy(ctx)
		return nil, fmt.Errorf("waiting for shared load: %w", database.ErrPoolBusy)
	}
	w := getThroughBusyConverter(f, "/about")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", w.Code)
	}
}

// prefixAllSnapshot is a snapshot of a two-locale prefix-all site.
func prefixAllSnapshot(t *testing.T) *entity.URLSnapshot {
	t.Helper()
	set, err := entity.NewLocaleSet("en", []entity.LocaleEntry{{Tag: "en", Segment: "en"}, {Tag: "fr", Segment: "fr"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	return entity.DefaultURLSnapshot().WithLocaleSet(set)
}

// The pre-cache locale lookup gave up but the snapshot is readable by the time
// the page has to be built: the home must not be built from the missing set
// and cached. On a prefix-all site "/" stays a redirect.
func TestHomeMissAfterFailedLocaleLookupDoesNotCacheUnlocalized(t *testing.T) {
	f := newRenderFixture(t)
	snap := prefixAllSnapshot(t)
	calls := 0
	f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
		if calls++; calls == 1 {
			return nil, errors.New("db down")
		}
		return snap, nil
	}
	w := getThroughBusyConverter(f, "/")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/en" {
		t.Fatalf("status %d location %q, want 302 /en", w.Code, w.Header().Get("Location"))
	}
	if len(f.cache.sets) != 0 {
		t.Fatalf("cached %v", f.cache.sets)
	}
}

// If the lookup still fails on the miss, the home is a 503 and nothing is cached.
func TestHomeMissWithFailingLocaleLookupIs503(t *testing.T) {
	f := newRenderFixture(t)
	f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
		database.NotePoolBusy(ctx)
		return nil, fmt.Errorf("waiting for shared load: %w", database.ErrPoolBusy)
	}
	w := getThroughBusyConverter(f, "/")
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d %v", w.Code, w.Header())
	}
	if len(f.cache.sets) != 0 {
		t.Fatalf("cached %v", f.cache.sets)
	}
}

// A lookup that gave up on a busy pool is not repeated on the miss: the
// request is flagged at once (503) instead of waiting a second bound.
func TestMissAfterBusyLocaleLookupFailsFast(t *testing.T) {
	for _, path := range []string{"/", "/about"} {
		t.Run(path, func(t *testing.T) {
			f := newRenderFixture(t)
			f.next = okPage("About")
			calls := 0
			f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
				calls++
				database.NotePoolBusy(ctx)
				return nil, fmt.Errorf("waiting for shared load: %w", database.ErrPoolBusy)
			}
			w := getThroughBusyConverter(f, path)
			if w.Code != http.StatusServiceUnavailable {
				t.Fatalf("status %d, want 503", w.Code)
			}
			if calls != 1 {
				t.Fatalf("%d snapshot reads, want 1 (no second bound)", calls)
			}
		})
	}
}

// A prefixed search stays rate limited while the locale lookup fails.
func TestPrefixedSearchIsLimitedWhileLocaleLookupFails(t *testing.T) {
	f := newRenderFixture(t)
	f.next = okPage("Search")
	f.h.snapshot = failingSnapshot
	limited := 0
	f.h.searchLimit = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limited++
			next.ServeHTTP(w, r)
		})
	}
	for _, path := range []string{"/search?q=x", "/xx/search?q=x"} {
		limited = 0
		f.get(path)
		if limited != 1 {
			t.Fatalf("%s: limiter ran %d times, want 1", path, limited)
		}
	}
}

// coldBurst sends n concurrent GETs of /about through the public bound
// (d, growing) and busyConverter, over a page whose shared snapshot load takes
// loadTime the first time it runs. It returns the recorders.
func coldBurst(t *testing.T, n int, d, loadTime time.Duration, growing func() bool) []*httptest.ResponseRecorder {
	t.Helper()
	f := newRenderFixture(t)
	f.next = okPage("About")
	var fl database.Flight[*entity.URLSnapshot]
	var loads atomic.Int32
	f.h.snapshot = func(ctx context.Context) (*entity.URLSnapshot, error) {
		return fl.Do(ctx, func(ctx context.Context) (*entity.URLSnapshot, error) {
			if loads.Add(1) == 1 {
				select {
				case <-time.After(loadTime):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return entity.DefaultURLSnapshot(), nil
		})
	}
	h := publicAcquireBound(d, growing)(busyConverter(http.HandlerFunc(f.h.handleRenderCatchAll)))
	out := make([]*httptest.ResponseRecorder, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range out {
		out[i] = httptest.NewRecorder()
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			h.ServeHTTP(out[i], httptest.NewRequest(http.MethodGet, "/about", nil))
		}()
	}
	close(start)
	wg.Wait()
	return out
}

// A burst while the pool is still growing waits for the shared load instead of
// answering 503.
func TestColdBurstWhilePoolGrowsIsNot503(t *testing.T) {
	const d = time.Second
	for i, w := range coldBurst(t, 30, d, d*3/2, func() bool { return true }) {
		if w.Code != http.StatusOK {
			t.Errorf("request %d: status %d, want 200", i, w.Code)
		}
	}
}

// With nothing growing the guard is intact: the same burst is shed with 503.
func TestColdBurstExhaustedPoolStill503(t *testing.T) {
	const d = time.Second
	for i, w := range coldBurst(t, 30, d, d*3/2, func() bool { return false }) {
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" {
			t.Errorf("request %d: status %d, Retry-After %q, want 503/2", i, w.Code, w.Header().Get("Retry-After"))
		}
	}
}

func TestBusyLogOncePerWindow(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	bl := &busyLog{
		log:   slog.New(slog.NewTextHandler(&buf, nil)),
		stats: func() []any { return []any{"total", 3} },
		now:   func() time.Time { return now },
	}
	serveAs := func(busy bool, status int) {
		h := bl.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if busy {
				database.NotePoolBusy(r.Context())
			}
			w.WriteHeader(status)
		}))
		r := httptest.NewRequest(http.MethodGet, "/x?secret=1", nil)
		r = r.WithContext(database.WithAcquireBound(r.Context(), time.Second))
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	serve := func(busy bool) { serveAs(busy, http.StatusServiceUnavailable) }
	count := func() int { return strings.Count(buf.String(), "public: busy") }

	serve(false)
	if buf.Len() != 0 {
		t.Fatalf("healthy request logged: %q", buf.String())
	}
	serveAs(true, http.StatusOK)
	if buf.Len() != 0 {
		t.Fatalf("flagged request answered 200 logged as 503: %q", buf.String())
	}
	for i := 0; i < 3; i++ {
		serve(true)
	}
	if count() != 1 {
		t.Fatalf("lines in window = %d, want 1: %q", count(), buf.String())
	}
	for _, want := range []string{"level=WARN", "cause=noted", "path=/x", "suppressed=0", "total=3"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("line lacks %q: %q", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "secret") {
		t.Errorf("query string logged: %q", buf.String())
	}
	now = now.Add(11 * time.Second)
	serve(true)
	if count() != 2 || !strings.Contains(buf.String(), "suppressed=2") {
		t.Fatalf("second window: %q", buf.String())
	}
}
