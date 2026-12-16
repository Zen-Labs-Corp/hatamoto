package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seo"
	"time"
)

func llmsTestServer(settings string) *Server {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Server{
		logger:   logger,
		infra:    NewInfrastructure(logger),
		seoStore: seo.NewStore(&seoQuerier{row: seoRow{raw: []byte(settings)}}),
	}
}

func fakeLLMsBuild(calls *atomic.Int32) func(context.Context, string, seo.AIFiles) (llmsResult, error) {
	return func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		calls.Add(1)
		return llmsResult{base: base, body: []byte("# Acme Studio\n")}, nil
	}
}

func TestLLMsSwitchedOffIs404(t *testing.T) {
	for _, tc := range []struct {
		path, settings string
		full           bool
	}{
		{"/llms.txt", `{"ai_files":{"llms_off":true}}`, false},
		{"/llms-full.txt", `{"ai_files":{"full_off":true}}`, true},
	} {
		s := llmsTestServer(tc.settings)
		var calls atomic.Int32
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example"+tc.path, nil), tc.full, fakeLLMsBuild(&calls))
		if w.Code != http.StatusNotFound || calls.Load() != 0 {
			t.Fatalf("%s off: status %d, builds %d", tc.path, w.Code, calls.Load())
		}
	}
	// One file off leaves the other on.
	s := llmsTestServer(`{"ai_files":{"llms_off":true}}`)
	var calls atomic.Int32
	w := httptest.NewRecorder()
	s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms-full.txt", nil), true, fakeLLMsBuild(&calls))
	if w.Code != http.StatusOK {
		t.Fatalf("full with only llms off: status %d", w.Code)
	}
}

func TestLLMsHeadersAndCacheHit(t *testing.T) {
	s := llmsTestServer(`{}`)
	var calls atomic.Int32
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil), false, fakeLLMsBuild(&calls))
		return w
	}
	first, second := get(), get()
	if calls.Load() != 1 {
		t.Fatalf("builds = %d, want 1 (second read from the render cache)", calls.Load())
	}
	for _, w := range []*httptest.ResponseRecorder{first, second} {
		if w.Code != http.StatusOK || w.Body.String() != "# Acme Studio\n" {
			t.Fatalf("status %d body %q", w.Code, w.Body.String())
		}
		if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
			t.Fatalf("Content-Type = %q", got)
		}
		if got := w.Header().Get("Cache-Control"); got != "public, max-age=300, s-maxage=300" {
			t.Fatalf("Cache-Control = %q", got)
		}
	}
	// A purge drops the entry, so the next read builds again.
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	get()
	if calls.Load() != 2 {
		t.Fatalf("builds after purge = %d, want 2", calls.Load())
	}
}

func TestLLMsPoolBusySkipsCache(t *testing.T) {
	key := cache.RenderedPageKey("llms:http://acme.example", "/llms.txt")
	t.Run("busy result", func(t *testing.T) {
		s := llmsTestServer(`{}`)
		var calls atomic.Int32
		for range 2 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil)
			r = r.WithContext(database.WithAcquireBound(r.Context(), time.Second))
			s.serveLLMsWith(w, r, false, func(context.Context, string, seo.AIFiles) (llmsResult, error) {
				calls.Add(1)
				return llmsResult{base: "http://acme.example", body: []byte("# Acme Studio\n"), busy: true}, nil // an input fell back
			})
			if w.Code != http.StatusOK {
				t.Fatalf("status %d", w.Code)
			}
		}
		if calls.Load() != 2 {
			t.Fatalf("builds = %d, want 2: a busy build must not be stored", calls.Load())
		}
		if body, _ := s.infra.Cache.Get(context.Background(), key); body != nil {
			t.Fatal("busy build was cached")
		}
	})
	t.Run("settings gave up", func(t *testing.T) {
		s := llmsTestServer(`{}`)
		var calls atomic.Int32
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil)
		r = r.WithContext(database.WithAcquireBound(r.Context(), time.Second))
		database.NotePoolBusy(r.Context()) // a settings read gave up
		s.serveLLMsWith(w, r, false, fakeLLMsBuild(&calls))
		if calls.Load() != 0 {
			t.Fatalf("builds = %d, want 0 for a flagged request", calls.Load())
		}
		if body, _ := s.infra.Cache.Get(context.Background(), key); body != nil {
			t.Fatal("flagged request cached a body")
		}
	})
}

// A waiter that gave up at its bound does not lose the build: the lead stores
// it when it finishes and the next request is a cache hit.
func TestLLMsLateBuildIsCached(t *testing.T) {
	s := llmsTestServer(`{}`)
	release := make(chan struct{})
	var calls atomic.Int32
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		calls.Add(1)
		<-release
		return llmsResult{base: base, body: []byte("# Acme Studio\n")}, nil
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil)
	r = r.WithContext(database.WithAcquireBound(r.Context(), 20*time.Millisecond))
	s.serveLLMsWith(w, r, false, build)
	if w.Code == http.StatusOK || !database.PoolBusyHit(r.Context()) {
		t.Fatalf("waiter must give up: status %d, flagged %v", w.Code, database.PoolBusyHit(r.Context()))
	}
	close(release)
	key := cache.RenderedPageKey("llms:http://acme.example", "/llms.txt")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if body, _ := s.infra.Cache.Get(context.Background(), key); body != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("late build was never cached")
		}
		time.Sleep(5 * time.Millisecond)
	}
	w = httptest.NewRecorder()
	s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil), false, build)
	if w.Code != http.StatusOK || w.Body.String() != "# Acme Studio\n" || calls.Load() != 1 {
		t.Fatalf("status %d body %q builds %d", w.Code, w.Body.String(), calls.Load())
	}
}

// A build cut off by the flight cap that still returns a body (silent
// fallbacks) must not be cached or kept as the last good copy.
func TestLLMsCutOffBuildIsNotCached(t *testing.T) {
	s := llmsTestServer(`{}`)
	s.llmsFlight.Cap, s.llmsFlight.HardCap = 20*time.Millisecond, 20*time.Millisecond
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		<-ctx.Done()
		return llmsResult{base: base, body: []byte("# partial\n")}, nil
	}
	w := httptest.NewRecorder()
	s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil), false, build)
	key := cache.RenderedPageKey("llms:http://acme.example", "/llms.txt")
	if body, _ := s.infra.Cache.Get(context.Background(), key); body != nil {
		t.Fatalf("a cut-off build was cached: %q", body)
	}
	if s.llmsLast[0].Load() != nil {
		t.Fatal("a cut-off build became the last good copy")
	}
}

func TestLLMsFlightCap(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{0: time.Minute, 30 * time.Second: time.Minute, 45 * time.Second: 90 * time.Second} {
		if got := llmsFlightCap(in); got != want {
			t.Errorf("llmsFlightCap(%s) = %s, want %s", in, got, want)
		}
	}
}

// With the cache entry gone and a rebuild running, the last good copy is served
// at once; the rebuilt file lands in the cache for the next request.
func TestLLMsServesLastGoodWhileRebuilding(t *testing.T) {
	s := llmsTestServer(`{}`)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		if calls.Add(1) == 1 {
			return llmsResult{base: base, body: []byte("# v1\n")}, nil
		}
		close(started)
		<-release
		return llmsResult{base: base, body: []byte("# v2\n")}, nil
	}
	get := func(host string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/llms.txt", nil), false, build)
		return w
	}
	if w := get("acme.example"); w.Body.String() != "# v1\n" {
		t.Fatalf("prime: %q", w.Body.String())
	}
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- get("acme.example") }()
	<-started
	second := make(chan *httptest.ResponseRecorder, 1)
	go func() { second <- get("acme.example") }()
	select {
	case w := <-second:
		if w.Code != http.StatusOK || w.Body.String() != "# v1\n" || w.Header().Get("Cache-Control") != llmsStaleCacheControl {
			t.Fatalf("stale answer: %d %q %q", w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request waited for the rebuild instead of serving the last good copy")
	}
	close(release)
	if w := <-first; w.Body.String() != "# v2\n" {
		t.Fatalf("rebuild answer: %q", w.Body.String())
	}
	if w := get("acme.example"); w.Body.String() != "# v2\n" || calls.Load() != 2 {
		t.Fatalf("after rebuild: %q, builds %d", w.Body.String(), calls.Load())
	}
}

// The copy is only for a rebuild in flight: after a purge with no build
// running, the first fetch builds and gets the fresh file.
func TestLLMsNoStaleWithoutBuild(t *testing.T) {
	s := llmsTestServer(`{}`)
	body := "# v1\n"
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		return llmsResult{base: base, body: []byte(body)}, nil
	}
	get := func() string {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil), false, build)
		return w.Body.String()
	}
	get()
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	body = "# v2\n"
	if got := get(); got != "# v2\n" {
		t.Fatalf("got %q, want the fresh file", got)
	}
}

// Another host never gets the copy of this one.
func TestLLMsStaleCopyIsPerHost(t *testing.T) {
	s := llmsTestServer(`{}`)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		if calls.Add(1) == 1 {
			return llmsResult{base: base, body: []byte("# acme\n")}, nil
		}
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		return llmsResult{base: base, body: []byte("# " + base + "\n")}, nil
	}
	get := func(host string, out chan<- string) {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/llms.txt", nil), false, build)
		out <- w.Body.String()
	}
	prime := make(chan string, 1)
	get("acme.example", prime)
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	done := make(chan string, 2)
	go get("acme.example", done)
	<-started
	go get("other.example", done)
	select {
	case got := <-done:
		t.Fatalf("a request answered before the rebuild finished: %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	got := []string{<-done, <-done}
	if got[0] == "# acme\n" || got[1] == "# acme\n" {
		t.Fatalf("the old copy leaked: %q", got)
	}
}

// Another host's running build does not make this host serve its old copy.
func TestLLMsStaleCopyNeedsOwnHostBuild(t *testing.T) {
	s := llmsTestServer(`{}`)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		if base == "http://other.example" {
			close(started)
			<-release
		} else if calls.Add(1) == 1 {
			return llmsResult{base: base, body: []byte("# old\n")}, nil
		}
		return llmsResult{base: base, body: []byte("# new " + base + "\n")}, nil
	}
	get := func(host string, out chan<- string) {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/llms.txt", nil), false, build)
		out <- w.Body.String()
	}
	prime := make(chan string, 1)
	get("acme.example", prime)
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	done := make(chan string, 2)
	go get("other.example", done)
	<-started
	go get("acme.example", done)
	select {
	case got := <-done:
		t.Fatalf("answered during another host's build: %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	for range 2 {
		if got := <-done; got == "# old\n" {
			t.Fatalf("the old copy was served")
		}
	}
}

// A request that arrives after a purge joins a build that began before it. The
// joiner must not store that body under its own, newer generation.
func TestLLMsJoinerDoesNotCacheBuildFromBeforePurge(t *testing.T) {
	s := llmsTestServer(`{}`)
	started, release := make(chan struct{}), make(chan struct{})
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		close(started)
		<-release
		return llmsResult{base: base, body: []byte("# before the change\n")}, nil
	}
	serve := func(done chan<- struct{}) {
		w := httptest.NewRecorder()
		s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://acme.example/llms.txt", nil), false, build)
		done <- struct{}{}
	}
	done := make(chan struct{}, 2)
	go serve(done)
	<-started
	_ = s.infra.CacheInvalidator.InvalidateRendered(context.Background())
	go serve(done) // reads the new generation, then joins the running build
	if !s.llmsFlight.WaitForWaiters(2, 5*time.Second) {
		t.Fatal("the second request never joined the build")
	}
	close(release)
	<-done
	<-done
	if body, _ := s.infra.Cache.Get(context.Background(), cache.RenderedPageKey("llms:http://acme.example", "/llms.txt")); body != nil {
		t.Fatalf("a build from before the purge was cached: %q", body)
	}
}

// Joiners on other hosts (no site address configured) rebuild one at a time.
func TestLLMsOtherHostRebuildsAreSerialised(t *testing.T) {
	s := llmsTestServer(`{}`)
	release := make(chan struct{})
	var active, peak atomic.Int32
	build := func(ctx context.Context, base string, _ seo.AIFiles) (llmsResult, error) {
		if base == "http://a.example" { // the shared build
			<-release
			return llmsResult{base: base, body: []byte("a")}, nil
		}
		n := active.Add(1)
		defer active.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		return llmsResult{base: base, body: []byte(base)}, nil
	}
	var wg sync.WaitGroup
	for _, host := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			s.serveLLMsWith(w, httptest.NewRequest(http.MethodGet, "http://"+host+".example/llms.txt", nil), false, build)
		}()
		if host == "a" {
			time.Sleep(20 * time.Millisecond) // a leads
		}
	}
	if !s.llmsFlight.WaitForWaiters(4, 5*time.Second) {
		t.Fatal("the requests never joined the build")
	}
	close(release)
	wg.Wait()
	if peak.Load() != 1 {
		t.Fatalf("%d other-host builds ran at once, want 1", peak.Load())
	}
}

func TestLLMsDetailsFromProfile(t *testing.T) {
	p := bizprofile.Profile{
		Email: "hello@acme.example", Phone: "+351 21 000 0000",
		Address:      bizprofile.Address{City: "Lisbon", Country: "Portugal"},
		OpeningHours: []bizprofile.Hours{{Days: []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}, Opens: "09:00", Closes: "18:00"}, {Days: []string{"Saturday"}, Opens: "10:00", Closes: "14:00"}},
	}
	want := "Based in Lisbon, Portugal.\nhello@acme.example, +351 21 000 0000.\nOpen Mon-Fri 09:00-18:00, Sat 10:00-14:00."
	if got := llmsDetails(p); got != want {
		t.Fatalf("details:\n%s\nwant:\n%s", got, want)
	}
	// Free-text hours win over the structured ones.
	p.HoursNote = "by appointment"
	if got := llmsDetails(p); got != "Based in Lisbon, Portugal.\nhello@acme.example, +351 21 000 0000.\nOpen by appointment." {
		t.Fatalf("details with note:\n%s", got)
	}
	if got := llmsDetails(bizprofile.Profile{}); got != "" {
		t.Fatalf("empty profile gave %q", got)
	}
}

func TestLimitPostsKeepsNewestPerLocale(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	mk := func(locale, schema string, d int) llmsRef {
		return llmsRef{entry: &entity.SitemapEntry{SchemaSlug: schema, PublishedAt: day(d)}, path: "/" + locale + schema + string(rune('a'+d)), locale: locale}
	}
	refs := []llmsRef{mk("en", "post", 1), mk("en", "post", 3), mk("en", "post", 2), mk("fr", "post", 1), mk("en", "page", 1)}
	got := limitPosts(refs, func(r llmsRef) bool { return r.entry.SchemaSlug == "post" }, 2)
	if len(got) != 4 { // two en posts, the fr post, the page
		t.Fatalf("kept %d refs, want 4", len(got))
	}
	for _, r := range got {
		if r.locale == "en" && r.entry.SchemaSlug == "post" && r.entry.PublishedAt.Equal(day(1)) {
			t.Fatal("the oldest en post survived the cap")
		}
	}
}

func TestLockCtxGivesUpWhenCancelled(t *testing.T) {
	var mu sync.Mutex
	mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := lockCtx(ctx, &mu); err == nil {
		t.Fatal("lockCtx took a held lock")
	}
	mu.Unlock()
	// The abandoned waiter takes the lock and hands it back.
	deadline := time.After(2 * time.Second)
	for !mu.TryLock() {
		select {
		case <-deadline:
			t.Fatal("lock never released by the abandoned waiter")
		case <-time.After(time.Millisecond):
		}
	}
	mu.Unlock()
	if err := lockCtx(context.Background(), &mu); err != nil {
		t.Fatal(err)
	}
	mu.Unlock()
}
