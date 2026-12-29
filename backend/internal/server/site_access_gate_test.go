package server

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/wpimport"
)

type gateFixture struct {
	f      *renderFixture
	set    siteaccess.Settings
	signed bool
	g      http.Handler
	reach  int // requests that reached the site behind the gate
	gate   *siteAccessGate
}

func newGateFixture(t *testing.T) *gateFixture {
	t.Helper()
	x := &gateFixture{f: newRenderFixture(t), set: siteaccess.Settings{Mode: siteaccess.ModeOpen, RetryAfter: 900, Epoch: 1, PasswordHash: "pw-hash"}}
	x.f.next = okPage("About")
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x.reach++
		switch r.URL.Path {
		case "/":
			x.f.h.handleRenderHome(w, r)
		case "/health", "/api/v1/ping":
			w.WriteHeader(http.StatusNoContent)
		default:
			x.f.h.handleRenderCatchAll(w, r)
		}
	})
	x.gate = &siteAccessGate{
		settings: func(context.Context) siteaccess.Settings { return x.set },
		signedIn: func(*http.Request) bool { return x.signed },
		verify:   func(_ context.Context, pw, hash string) bool { return pw == "secret" && hash == "pw-hash" },
		pages:    func() *renderHandlers { return x.f.h },
		key:      []byte("test-key"),
		limiter:  middleware.NewRateLimiter(0.2, 5),
		now:      time.Now,
	}
	x.g = x.gate.wrap(site)
	return x
}

func (x *gateFixture) do(method, target string, body string, mut ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.RemoteAddr = "203.0.113.7:1234"
	for _, m := range mut {
		m(r)
	}
	w := httptest.NewRecorder()
	x.g.ServeHTTP(w, r)
	return w
}

func TestSiteAccessGateModes(t *testing.T) {
	x := newGateFixture(t)

	// Open: pages serve and fill the page cache.
	if w := x.do("GET", "/about", ""); w.Code != 200 || len(x.f.cache.sets) == 0 {
		t.Fatalf("open: %d, cache sets %v", w.Code, x.f.cache.sets)
	}
	cached := len(x.f.cache.data)

	for _, c := range []struct {
		mode   siteaccess.Mode
		status int
		retry  string
	}{
		{siteaccess.ModeComingSoon, 200, ""},
		{siteaccess.ModeMaintenance, 503, "900"},
		{siteaccess.ModePassword, 401, ""},
	} {
		x.set.Mode = c.mode
		before := x.reach
		for _, p := range []string{"/", "/about"} {
			w := x.do("GET", p, "")
			if w.Code != c.status {
				t.Fatalf("%s %s: status %d", c.mode, p, w.Code)
			}
			hd := w.Header()
			if hd.Get("X-Robots-Tag") != "noindex" || hd.Get("Cache-Control") != "no-store" || hd.Get("Retry-After") != c.retry {
				t.Errorf("%s %s: headers %v", c.mode, p, hd)
			}
			if hd.Get("WWW-Authenticate") != "" {
				t.Errorf("%s: WWW-Authenticate set", c.mode)
			}
			if !strings.Contains(w.Body.String(), `name="robots" content="noindex`) || strings.Contains(w.Body.String(), "About") {
				t.Errorf("%s %s: body %q", c.mode, p, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "<form") != (c.mode == siteaccess.ModePassword) {
				t.Errorf("%s: form markup wrong", c.mode)
			}
		}
		if x.reach != before {
			t.Errorf("%s: gate let a request through", c.mode)
		}
	}
	if len(x.f.cache.data) != cached {
		t.Errorf("a gate response reached the page cache: %v", x.f.cache.sets)
	}
}

func TestSiteAccessGateMachineFilesAndRobots(t *testing.T) {
	x := newGateFixture(t)
	paths := []string{"/sitemap.xml", "/sitemap-posts.xml", "/sitemap.xsl", "/feed.xml", "/atom.xml", "/llms.txt", "/llms-full.txt", "/ads.txt", "/app-ads.txt"}
	for mode, want := range map[siteaccess.Mode]int{siteaccess.ModeComingSoon: 404, siteaccess.ModePassword: 404, siteaccess.ModeMaintenance: 503} {
		x.set.Mode = mode
		for _, p := range paths {
			w := x.do("GET", p, "")
			if w.Code != want || (want == 503) != (w.Header().Get("Retry-After") == "900") {
				t.Errorf("%s %s: %d %v", mode, p, w.Code, w.Header())
			}
		}
		w := x.do("GET", "/robots.txt", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Disallow: /") {
			t.Errorf("%s robots: %d %q", mode, w.Code, w.Body.String())
		}
	}
	x.set.Mode = siteaccess.ModeOpen
	if w := x.do("GET", "/robots.txt", ""); w.Code != 200 || x.reach == 0 {
		t.Errorf("open robots must reach the site")
	}
}

func TestSiteAccessGateTypeFeedIsMachinePath(t *testing.T) {
	x := newGateFixture(t)
	x.gate.typeFeed = func(_ context.Context, p string) bool { return p == "/changelog/feed.xml" }
	for mode, want := range map[siteaccess.Mode]int{siteaccess.ModeComingSoon: 404, siteaccess.ModePassword: 404, siteaccess.ModeMaintenance: 503} {
		x.set.Mode = mode
		w := x.do("GET", "/changelog/feed.xml", "")
		if w.Code != want || (want == 503) != (w.Header().Get("Retry-After") == "900") || strings.Contains(w.Body.String(), "<html") {
			t.Errorf("%s type feed: %d %v %q", mode, w.Code, w.Header(), w.Body.String())
		}
		// Any other path stays a page: the themed notice.
		w = x.do("GET", "/changelog/other.xml", "")
		if !strings.Contains(w.Body.String(), `name="robots" content="noindex`) {
			t.Errorf("%s other path: %d %q", mode, w.Code, w.Body.String())
		}
	}
}

func TestSiteAccessGateBypassAndSignedIn(t *testing.T) {
	x := newGateFixture(t)
	for _, mode := range []siteaccess.Mode{siteaccess.ModeComingSoon, siteaccess.ModeMaintenance, siteaccess.ModePassword} {
		x.set.Mode = mode
		for _, p := range []string{"/health", "/api/v1/ping"} {
			if w := x.do("GET", p, ""); w.Code != http.StatusNoContent {
				t.Errorf("%s %s: %d", mode, p, w.Code)
			}
		}
		// A form POST is gated like a page.
		if w := x.do("POST", "/forms/contact/submit", "a=b"); w.Code == http.StatusNoContent || w.Code == http.StatusSeeOther {
			t.Errorf("%s: form post passed: %d", mode, w.Code)
		}
		x.signed = true
		w := x.do("GET", "/about", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "About") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s signed in: %d %q %v", mode, w.Code, w.Header().Get("Cache-Control"), w.Body.Len())
		}
		x.signed = false
	}
}

func submitBody(pw string) string {
	return url.Values{"password": {pw}, "next": {"/about"}}.Encode()
}

func TestSiteAccessGatePassword(t *testing.T) {
	x := newGateFixture(t)
	x.set.Mode = siteaccess.ModePassword

	w := x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	if w.Code != 401 || !strings.Contains(w.Body.String(), `role="alert"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: %d %v", w.Code, w.Result().Cookies())
	}

	w = x.do("POST", siteaccess.SubmitPath, submitBody("secret"))
	if w.Code != 303 || w.Header().Get("Location") != "/about" {
		t.Fatalf("right password: %d %v", w.Code, w.Header())
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteLaxMode || cs[0].MaxAge != 30*24*3600 || cs[0].Secure {
		t.Fatalf("cookie %+v", cs)
	}
	withCookie := func(c *http.Cookie) func(*http.Request) { return func(r *http.Request) { r.AddCookie(c) } }
	if w := x.do("GET", "/about", "", withCookie(cs[0])); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("with cookie: %d %v", w.Code, w.Header())
	}

	// Tampered, and issued before a password change (epoch bump): gate again.
	bad := *cs[0]
	bad.Value = strings.Replace(bad.Value, "v1.", "v1.9", 1)
	if w := x.do("GET", "/about", "", withCookie(&bad)); w.Code != 401 {
		t.Errorf("tampered cookie: %d", w.Code)
	}
	x.set.Epoch++
	if w := x.do("GET", "/about", "", withCookie(cs[0])); w.Code != 401 {
		t.Errorf("old epoch cookie: %d", w.Code)
	}

	// https sets Secure; an off-site next never redirects away.
	w = x.do("POST", siteaccess.SubmitPath, url.Values{"password": {"secret"}, "next": {"//evil.test"}}.Encode(), func(r *http.Request) { r.TLS = &tls.ConnectionState{} })
	if w.Header().Get("Location") != "/" {
		t.Errorf("unsafe next: %q", w.Header().Get("Location"))
	}
	if cs := w.Result().Cookies(); len(cs) != 1 || !cs[0].Secure {
		t.Errorf("cookie over https is not Secure: %+v", cs)
	}

	// The submit path is dead outside password mode.
	x.set.Mode = siteaccess.ModeMaintenance
	if w := x.do("POST", siteaccess.SubmitPath, submitBody("secret")); w.Code != 503 {
		t.Errorf("submit in maintenance: %d", w.Code)
	}
}

func TestSiteAccessGateRateLimit(t *testing.T) {
	x := newGateFixture(t)
	x.set.Mode = siteaccess.ModePassword
	var last *httptest.ResponseRecorder
	for range 7 {
		last = x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	}
	if last.Code != http.StatusTooManyRequests || last.Header().Get("Retry-After") == "" {
		t.Fatalf("after burst: %d %v", last.Code, last.Header())
	}
}

func TestSiteAccessPausesIndexNow(t *testing.T) {
	set := seo.Defaults()
	set.IndexNow.Enabled, set.IndexNow.Key = true, "k"
	paused := false
	r := &indexNowResolver{
		settings: func(context.Context) *seo.Settings { return &set },
		baseURL:  func(context.Context) string { return "https://example.com" },
		paused:   func(context.Context) bool { return paused },
	}
	if _, ok := r.Config(context.Background()); !ok {
		t.Fatal("open: pings must be on")
	}
	paused = true
	if _, ok := r.Config(context.Background()); ok {
		t.Fatal("a held-back site must not ping")
	}
}

// The anonymous public API, through the real mux and dispatcher, must follow
// the mode: it lists every published entity, so it may not answer a visitor.
func TestSiteAccessGatesPublicAPIOnRealMux(t *testing.T) {
	h, s := wiredHandler(t, false, "/admin")
	var set siteaccess.Settings
	s.accessSettings = func(context.Context) (siteaccess.Settings, error) { return set, nil }

	paths := []string{
		"/api/v1/public/llms.txt", "/api/v1/public/sitemap.xml", "/api/v1/public/sitemap-posts.xml",
		"/api/v1/public/knowledge-graph?page=1", "/api/v1/public/terms/tag/news/entities",
		"/api/v1/public/forms/contact",
		"/api/v1/public/content/post", "/api/v1/public/content/post/hello", "/api/v1/public/terms/tag",
	}
	for mode, want := range map[siteaccess.Mode]int{
		siteaccess.ModeComingSoon: 404, siteaccess.ModePassword: 404, siteaccess.ModeMaintenance: 503,
	} {
		set = siteaccess.Settings{Mode: mode, RetryAfter: 900, Epoch: 1, PasswordHash: "x"}
		for _, p := range paths {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "{") {
				t.Errorf("%s GET %s: %d %q %v", mode, p, w.Code, w.Body.String(), w.Header())
			}
		}
		// The MCP endpoint authenticates API keys itself, so it reaches its own 401.
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/mcp", nil))
		if w.Code != 401 {
			t.Errorf("%s: /mcp answered %d, want its own 401", mode, w.Code)
		}
		// The authenticated API still reaches its own guard (401), not the gate.
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/entities", nil))
		if w.Code != 401 {
			t.Errorf("%s: admin API answered %d, want its own 401", mode, w.Code)
		}
	}
}

func TestSiteAccessPublicAPIPrefixAndPass(t *testing.T) {
	x := newGateFixture(t)
	x.gate.apiPrefix = "/api/feed"
	x.set.Mode = siteaccess.ModePassword
	for _, p := range []string{"/api/feed/llms.txt", "/api/v1/public/llms.txt", "/api/v1/public/llms-full.txt", "/api/other"} {
		if w := x.do("GET", p, ""); w.Code != 404 || x.reach != 0 {
			t.Errorf("%s: %d, reached %d", p, w.Code, x.reach)
		}
	}
	// A signed-in admin and a valid visitor cookie still get through.
	x.signed = true
	x.do("GET", "/api/v1/public/llms.txt", "")
	x.signed = false
	cookie := &http.Cookie{Name: siteaccess.CookieName, Value: siteaccess.Sign(x.gate.key, x.set.Epoch, time.Now())}
	x.do("GET", "/api/feed/llms.txt", "", func(r *http.Request) { r.AddCookie(cookie) })
	if x.reach != 2 {
		t.Errorf("admin and cookie requests reached %d, want 2", x.reach)
	}
}

// The agent access-log ingest authenticates itself and must keep working in
// every mode, at /api/v1/public and under the public API prefix.
func TestSiteAccessLeavesAgentLogIngestOpen(t *testing.T) {
	x := newGateFixture(t)
	x.gate.apiPrefix = "/api/feed"
	for _, mode := range []siteaccess.Mode{siteaccess.ModeComingSoon, siteaccess.ModePassword, siteaccess.ModeMaintenance} {
		x.set.Mode = mode
		before := x.reach
		for _, p := range []string{"/api/v1/public/agent-logs", "/api/feed/agent-logs"} {
			x.do("POST", p, "")
		}
		if x.reach != before+2 {
			t.Errorf("%s: ingest reached %d of 2", mode, x.reach-before)
		}
		if w := x.do("GET", "/api/v1/public/llms.txt", ""); w.Code == 200 {
			t.Errorf("%s: public API no longer gated", mode)
		}
	}
}

// A failed settings read must not open the gate: with a mode already read it
// keeps that mode, with none yet it holds visitors back, and a site without a
// config row is open.
func TestSiteAccessSettingsFailClosed(t *testing.T) {
	var set siteaccess.Settings
	var err error
	s := &Server{accessSettings: func(context.Context) (siteaccess.Settings, error) { return set, err }}
	ctx := context.Background()

	err = errors.New("db down")
	if got := s.siteAccessSettings(ctx); got.Mode != siteaccess.ModeMaintenance {
		t.Fatalf("no settings read yet: mode %q, want maintenance", got.Mode)
	}
	set, err = siteaccess.Settings{Mode: siteaccess.ModePassword, Epoch: 3}, nil
	if got := s.siteAccessSettings(ctx); got.Mode != siteaccess.ModePassword {
		t.Fatalf("read: %+v", got)
	}
	set, err = siteaccess.Settings{}, errors.New("db down")
	if got := s.siteAccessSettings(ctx); got.Mode != siteaccess.ModePassword || got.Epoch != 3 {
		t.Fatalf("failed read: %+v, want the last settings", got)
	}
	err = siteconfig.ErrNotConfigured
	if got := s.siteAccessSettings(ctx); got.Mode != siteaccess.ModeOpen {
		t.Fatalf("no config row: mode %q, want open", got.Mode)
	}
}

// With the page cache full of real pages and the settings unreadable, a
// visitor still gets the gate, never a cached page.
func TestSiteAccessUnreadableSettingsNeverServeCachedPages(t *testing.T) {
	x := newGateFixture(t)
	if w := x.do("GET", "/about", ""); w.Code != 200 || len(x.f.cache.data) == 0 {
		t.Fatalf("open: %d, cache %v", w.Code, x.f.cache.sets)
	}
	s := &Server{accessSettings: func(context.Context) (siteaccess.Settings, error) {
		return siteaccess.Settings{}, errors.New("db down")
	}}
	x.gate.settings = s.siteAccessSettings
	before := x.reach
	w := x.do("GET", "/about", "")
	if w.Code != 503 || strings.Contains(w.Body.String(), "About") || x.reach != before {
		t.Fatalf("unreadable settings: %d reached %d %q", w.Code, x.reach-before, w.Body.String())
	}
}

// A let-through visitor's revalidation must never refresh a shared cache's
// public copy: the 304 carries the same private, no-store as the 200.
func TestSiteAccessLetThrough304IsNotPublicCacheable(t *testing.T) {
	x := newGateFixture(t)
	x.f.advance(2 * time.Second)
	x.set.Mode = siteaccess.ModePassword
	x.signed = true
	first := x.do("GET", "/about", "")
	if first.Code != 200 || first.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("200: %d %q", first.Code, first.Header().Get("Cache-Control"))
	}
	x.f.advance(time.Second)
	w := x.do("GET", "/about", "", func(r *http.Request) { r.Header.Set("If-None-Match", "*") })
	if w.Code != http.StatusNotModified {
		t.Fatalf("status %d, want 304 from the page handler", w.Code)
	}
	if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("304 Cache-Control = %q, want private, no-store", got)
	}
}

// Both AI files, at the root and under /api/v1/public, answer a plain refusal
// while the gate holds visitors back: never the file, never a themed notice.
func TestSiteAccessGateHoldsAIFiles(t *testing.T) {
	x := newGateFixture(t)
	for _, c := range []struct {
		mode  siteaccess.Mode
		code  int
		body  string
		retry string
	}{
		{siteaccess.ModeComingSoon, 404, "Not found\n", ""},
		{siteaccess.ModePassword, 404, "Not found\n", ""},
		{siteaccess.ModeMaintenance, 503, "Service unavailable\n", "900"},
	} {
		x.set.Mode = c.mode
		before := x.reach
		for _, p := range []string{"/llms.txt", "/llms-full.txt", "/api/v1/public/llms.txt", "/api/v1/public/llms-full.txt"} {
			w := x.do("GET", p, "")
			if w.Code != c.code || w.Body.String() != c.body || w.Header().Get("Retry-After") != c.retry {
				t.Errorf("%s %s: %d %q retry %q", c.mode, p, w.Code, w.Body.String(), w.Header().Get("Retry-After"))
			}
			if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
				t.Errorf("%s %s: Content-Type %q", c.mode, p, ct)
			}
		}
		if x.reach != before {
			t.Errorf("%s: the gate let an AI file request through", c.mode)
		}
	}
}

// /p/<x> and /p/<unknown>/... render pages (stored redirects, themed 404), so
// they follow the mode; an installed plugin's routes keep bypassing it.
func TestSiteAccessGatePluginFallthrough(t *testing.T) {
	x := newGateFixture(t)
	x.gate.pluginKnown = func(name string) bool { return name == "capa" }
	x.set.Mode = siteaccess.ModeMaintenance

	for _, p := range []string{"/p/x", "/p/x/", "/p/nobody/y", "/p/"} {
		before := x.reach
		if w := x.do("GET", p, ""); w.Code != 503 || x.reach != before {
			t.Errorf("GET %s: %d, reached site %v; want the 503 gate answer", p, w.Code, x.reach != before)
		}
	}
	for _, p := range []string{"/p/capa/who/ada", "/p/capa/assets/plugin.css", "/p/capa"} {
		before := x.reach
		if w := x.do("GET", p, ""); x.reach != before+1 {
			t.Errorf("GET %s: %d, did not reach the site (gate answered)", p, w.Code)
		}
	}
}

// An import's URL audit sees the pages behind the notice, so a missing page is
// a 404 to it and not the notice's own status. A visitor cannot ask for that.
func TestSiteAccessGateLetsURLAuditThrough(t *testing.T) {
	x := newGateFixture(t)
	x.gate = &siteAccessGate{settings: x.gate.settings, signedIn: x.gate.signedIn, pages: x.gate.pages, now: x.gate.now}
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/about" {
			w.WriteHeader(http.StatusNotFound)
		}
	})
	p := wpimport.HandlerProber{Handler: x.gate.wrap(site), Host: "new.example.test"}
	for _, mode := range []siteaccess.Mode{siteaccess.ModeComingSoon, siteaccess.ModeMaintenance, siteaccess.ModePassword} {
		x.set.Mode = mode
		for path, want := range map[string]int{"/about": http.StatusOK, "/gone": http.StatusNotFound} {
			if code, _, err := p.Probe(context.Background(), path); err != nil || code != want {
				t.Errorf("%s: audit of %s = %d, %v; want %d", mode, path, code, err, want)
			}
		}
	}
	x.set.Mode = siteaccess.ModeMaintenance
	if w := x.do("GET", "/about", ""); w.Code != http.StatusServiceUnavailable {
		t.Errorf("visitor got %d, want the maintenance page", w.Code)
	}
}
