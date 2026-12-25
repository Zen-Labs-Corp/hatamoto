package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/cache"
)

// crawlerCacheFixture has a switched post at /p and a plain page at /q.
func crawlerCacheFixture(t *testing.T) *renderFixture {
	t.Helper()
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)
	post, plain := switchedPostPage("Facts"), crawlerEntityPage("Plain", "post", false)
	f.next = func() (*routeResult, pageOutcome, error) { return post() }
	f.h.resolve = func(_ context.Context, path string, _ *http.Request) (*routeResult, pageOutcome, error) {
		f.mu.Lock()
		f.resolves++
		f.mu.Unlock()
		if path == "/q" {
			return plain()
		}
		return f.next()
	}
	return f
}

func (f *renderFixture) resolveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resolves
}

func TestCrawlerThenBrowserCaches(t *testing.T) {
	f := crawlerCacheFixture(t)

	assertSheet(t, "crawler", f.crawlerGet("GET", "/p", uaGPT), "# Facts\n")
	if len(f.cache.sets) != 0 {
		t.Fatalf("the sheet was stored: %v", f.cache.sets)
	}
	page := f.crawlerGet("GET", "/p", uaFirefox)
	assertPage(t, "browser", page)
	if want := cache.RenderedPageKey(f.h.engine.Version(), "/p"); len(f.cache.sets) != 1 || f.cache.sets[0] != want {
		t.Fatalf("stores = %v, want one of %q", f.cache.sets, want)
	}
	resolves := f.resolveCount()
	hit := f.crawlerGet("GET", "/p", uaFirefox)
	if f.resolveCount() != resolves || hit.Body.String() != page.Body.String() {
		t.Fatalf("second browser request was not a hit (resolves %d -> %d)", resolves, f.resolveCount())
	}
	assertPage(t, "browser hit", hit)
	if !hasVary(hit, "User-Agent") {
		t.Errorf("hit Vary %q lacks User-Agent", hit.Header().Values("Vary"))
	}
}

func TestBrowserThenCrawlerCaches(t *testing.T) {
	f := crawlerCacheFixture(t)

	page := f.crawlerGet("GET", "/p", uaFirefox)
	assertPage(t, "browser", page)
	if len(f.cache.sets) != 1 {
		t.Fatalf("stores = %v", f.cache.sets)
	}
	resolves := f.resolveCount()

	assertSheet(t, "crawler", f.crawlerGet("GET", "/p", uaGPT), "# Facts\n")
	if f.resolveCount() != resolves+1 {
		t.Errorf("the crawler must render, not read the cache: resolves %d -> %d", resolves, f.resolveCount())
	}
	if len(f.cache.sets) != 1 {
		t.Errorf("the crawler request stored something: %v", f.cache.sets)
	}
	resolves = f.resolveCount()
	again := f.crawlerGet("GET", "/p", uaFirefox)
	if f.resolveCount() != resolves || again.Body.String() != page.Body.String() {
		t.Errorf("browser after a crawler is not a hit with the page (resolves %d -> %d)", resolves, f.resolveCount())
	}
	assertPage(t, "browser again", again)
}

func TestCrawlerVaryOnNotModified(t *testing.T) {
	f := crawlerCacheFixture(t)
	f.advance(2 * time.Second)
	if w := f.crawlerGet("GET", "/p", uaFirefox); w.Code != 200 {
		t.Fatalf("warm-up: %d", w.Code)
	}
	f.advance(time.Second)
	nm := f.crawlerGet("GET", "/p", uaFirefox, func(r *http.Request) { r.Header.Set("If-None-Match", "*") })
	if nm.Code != http.StatusNotModified {
		t.Fatalf("conditional GET: %d, want 304", nm.Code)
	}
	if !hasVary(nm, "User-Agent") {
		t.Errorf("304 Vary %q lacks User-Agent", nm.Header().Values("Vary"))
	}
}

func TestCrawlerPlainPageStaysCached(t *testing.T) {
	f := crawlerCacheFixture(t)

	first := f.crawlerGet("GET", "/q", uaFirefox)
	assertPage(t, "browser", first)
	resolves := f.resolveCount()
	for _, ua := range []string{uaGPT, uaFirefox} {
		w := f.crawlerGet("GET", "/q", ua)
		assertPage(t, ua, w)
		if hasVary(w, "User-Agent") {
			t.Errorf("%s: a non-switched page varies by User-Agent", ua)
		}
	}
	if f.resolveCount() != resolves {
		t.Errorf("an AI crawler on a cached plain page rendered again (resolves %d -> %d)", resolves, f.resolveCount())
	}
}

func TestCrawlerSwitchOffForgetsTheVary(t *testing.T) {
	f := crawlerCacheFixture(t)
	if w := f.crawlerGet("GET", "/p", uaFirefox); !hasVary(w, "User-Agent") {
		t.Fatalf("switched post lacks Vary: User-Agent")
	}
	// The editor turns the switch off: the save purges the page cache.
	off := crawlerEntityPage("Facts", "post", false)
	f.next = off
	f.cache.mu.Lock()
	f.cache.gen++
	f.cache.data = nil
	f.cache.mu.Unlock()

	f.crawlerGet("GET", "/p", uaFirefox) // renders once and forgets the path
	for _, ua := range []string{uaFirefox, uaGPT} {
		w := f.crawlerGet("GET", "/p", ua)
		assertPage(t, ua, w)
		if hasVary(w, "User-Agent") {
			t.Errorf("%s: Vary: User-Agent survived the switch turning off", ua)
		}
	}
}

func TestCrawlerPrivateResponseKeepsBothVary(t *testing.T) {
	f := crawlerCacheFixture(t)
	w := f.crawlerGet("GET", "/p", uaFirefox, func(r *http.Request) {
		*r = *r.WithContext(withUncachedRequest(r.Context()))
	})
	assertPage(t, "private", w)
	if !hasVary(w, "Cookie") || !hasVary(w, "User-Agent") {
		t.Errorf("Vary %q, want Cookie and User-Agent", w.Header().Values("Vary"))
	}
}

// A crawler never leads or follows a render flight: concurrent browsers get the
// page and concurrent crawlers the sheet, from one cold key.
func TestCrawlerConcurrentMissNeverMixes(t *testing.T) {
	const n = 8
	f := crawlerCacheFixture(t)
	key := cache.RenderedPageKey(f.h.engine.Version(), "/p")
	post := switchedPostPage("Facts")
	gate := make(chan struct{})
	f.next = func() (*routeResult, pageOutcome, error) {
		<-gate
		return post()
	}

	results := make([]*httptest.ResponseRecorder, 2*n)
	var wg sync.WaitGroup
	for i := range 2 * n {
		ua := uaFirefox
		if i%2 == 1 {
			ua = uaGPT
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = f.crawlerGet("GET", "/p", ua)
		}()
	}
	// One browser leads (n-1 park) and every crawler resolves on its own.
	ready := flightWaitFor(t, "browser followers and crawler renders", func() bool {
		return f.h.flight.waiting(key) == n-1 && f.resolveCount() == 1+n
	})
	close(gate)
	wg.Wait()
	if !ready {
		return
	}
	for i, w := range results {
		if i%2 == 1 {
			assertSheet(t, "crawler", w, "# Facts\n")
		} else {
			assertPage(t, "browser", w)
			if !hasVary(w, "User-Agent") {
				t.Errorf("browser %d: Vary %q lacks User-Agent", i, w.Header().Values("Vary"))
			}
		}
	}
	if len(f.cache.sets) != 1 || f.cache.sets[0] != key {
		t.Errorf("stores = %v, want one of %q", f.cache.sets, key)
	}
}

// A render that cannot store (here a per-request uncached one that sees the
// switch off) must not make the set forget the cached switched page.
func TestCrawlerUncachedRenderKeepsTheSwitchedPath(t *testing.T) {
	f := crawlerCacheFixture(t)
	f.crawlerGet("GET", "/p", uaFirefox)
	if !f.h.crawler.isSwitched("/p") {
		t.Fatal("the switched path was not remembered")
	}
	f.next = crawlerEntityPage("Facts", "post", false)
	f.crawlerGet("GET", "/p", uaFirefox, func(r *http.Request) {
		*r = *r.WithContext(withUncachedRequest(r.Context()))
	})
	if !f.h.crawler.isSwitched("/p") {
		t.Error("an uncached render removed the switched path")
	}
}
