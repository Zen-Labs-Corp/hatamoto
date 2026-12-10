package server

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

const (
	accessTeaserText = "Free to read."
	accessGatedText  = "Only for readers with access."
	accessGatedPage  = "/gated"
)

// accessLayout prints the body and, separately, the content attribute a theme
// template can read, so a leak through either path shows up.
const accessLayout = `[{{.Body}}]{attrs:{{with .Entity}}{{.Attributes.content}}{{end}}}`

// accessProviderInfo is a provider named "club": its session cookie is hmp_club_s.
func accessProviderInfo() (pluginhost.AccessProviderInfo, bool) {
	return pluginhost.AccessProviderInfo{
		Plugin: "club", Cookies: []string{"s", "ref"}, Session: "hmp_club_s", GateType: "club_gate",
	}, true
}

// accessFixture is a render fixture whose theme prints the body and a club_gate
// section, serving a gated entry at accessGatedPage and a public one at /open.
func accessFixture(t *testing.T, check accessChecker, provider func() (pluginhost.AccessProviderInfo, bool)) *renderFixture {
	t.Helper()
	f := newRenderFixture(t)
	theme := fstest.MapFS{
		"theme.json":              {Data: []byte(`{"name":"acc","version":"1.0.0"}`)},
		"layouts/base.html":       {Data: []byte(accessLayout)},
		"sections/club_gate.html": {Data: []byte(`{{define "section-club_gate"}}<aside class="club-gate">join {{.Content.level}}</aside>{{end}}`)},
	}
	engine, err := render.New(render.Options{Layers: []fs.FS{theme}})
	if err != nil {
		t.Fatal(err)
	}
	f.h.engine = engine
	f.h.entryAccess = &entryAccess{check: check, provider: provider}
	build := f.h.buildView
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v, err := build(ctx, r, rr)
		if err == nil && rr.Page != nil && rr.Page.Entity != nil {
			v.Entity = &render.EntityView{ID: v.EntityID, Slug: "gated", Attributes: v.Attrs}
		}
		return v, err
	}
	f.next = func() (*routeResult, pageOutcome, error) {
		attrs := `{"access":{"level":"paid"},"content":"<p>` + accessTeaserText + `</p><hr class=\"hm-cut\"><p>` + accessGatedText + `</p>"}`
		e := &entity.Entity{ID: uuid.New(), Name: "Gated", Attributes: jsontext.Value(attrs)}
		return &routeResult{Page: &PublicPageResponse{Entity: e}, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	return f
}

func withCookies(cookies ...string) func(*http.Request) {
	return func(r *http.Request) {
		for _, c := range cookies {
			n, v, _ := strings.Cut(c, "=")
			r.AddCookie(&http.Cookie{Name: n, Value: v})
		}
	}
}

// fakeChecker grants when the session cookie value is "ok" and counts calls.
type fakeChecker struct {
	mu    sync.Mutex
	calls int
	got   map[string]string
}

func (c *fakeChecker) Granted(_ context.Context, cookies map[string]string, _ sdk.EntityRef, _ sdk.AccessRequirement) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.got = cookies
	return cookies["hmp_club_s"] == "ok"
}

func (c *fakeChecker) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func TestAccessCache_GatedTeaserUncached(t *testing.T) {
	chk := &fakeChecker{}
	f := accessFixture(t, chk, accessProviderInfo)

	first := f.get(accessGatedPage)
	if first.Code != 200 || !strings.Contains(first.Body.String(), accessTeaserText) || !strings.Contains(first.Body.String(), "club-gate") {
		t.Fatalf("teaser page: %d %s", first.Code, first.Body.String())
	}
	if strings.Contains(first.Body.String(), accessGatedText) {
		t.Fatalf("anonymous body has the gated text: %s", first.Body.String())
	}
	// The teaser is never stored: the next cookieless GET renders again.
	second := f.get(accessGatedPage)
	if f.resolves != 2 || second.Body.String() != first.Body.String() {
		t.Fatalf("second cookieless GET must render again (resolves=%d)", f.resolves)
	}

	// A referral cookie is not a session: same teaser, same policy, no checker call.
	ref := f.get(accessGatedPage, withCookies("hmp_club_ref=abc"))
	if f.resolves != 3 || ref.Body.String() != first.Body.String() || chk.count() != 0 {
		t.Fatalf("ref cookie: resolves=%d checker calls=%d", f.resolves, chk.count())
	}
	if cc := ref.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Errorf("ref cookie Cache-Control = %q", cc)
	}
	if !hasVaryCookie(ref.Header()) {
		t.Errorf("ref cookie Vary = %q", ref.Header().Values("Vary"))
	}
	if len(f.cache.sets) != 0 {
		t.Fatalf("gated teaser was stored: %d sets", len(f.cache.sets))
	}

	sets := len(f.cache.sets)
	granted := f.get(accessGatedPage, withCookies("hmp_club_s=ok"))
	body := granted.Body.String()
	if !strings.Contains(body, `<div class="hm-gated"><p>`+accessGatedText) || strings.Contains(body, "club-gate") {
		t.Fatalf("granted body: %s", body)
	}
	if cc := granted.Header().Get("Cache-Control"); cc != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if !strings.Contains(granted.Header().Get("Vary"), "Cookie") {
		t.Errorf("Vary = %q", granted.Header().Get("Vary"))
	}
	if len(f.cache.sets) != sets || chk.count() != 1 {
		t.Fatalf("sets %d -> %d, checker calls %d", sets, len(f.cache.sets), chk.count())
	}
	for k, b := range f.cache.data {
		if bytes.Contains(b, []byte(accessGatedText)) {
			t.Fatalf("granted body stored under %q", k)
		}
	}

	// A bad session cookie is refused, private and still never stored.
	bad := f.get(accessGatedPage, withCookies("hmp_club_s=nope"))
	if strings.Contains(bad.Body.String(), accessGatedText) || bad.Header().Get("Cache-Control") != "private, no-cache, no-store" {
		t.Fatalf("refused session: %q %s", bad.Header().Get("Cache-Control"), bad.Body.String())
	}
	if len(f.cache.sets) != sets {
		t.Error("session-cookie response was stored")
	}
}

func TestAccessRender_TeaserLeavesNoGatedText(t *testing.T) {
	f := accessFixture(t, &fakeChecker{}, accessProviderInfo)
	out := f.get(accessGatedPage, withCookies("hmp_club_s=bad")).Body.String()
	if strings.Contains(out, accessGatedText) || strings.Contains(out, "hm-gated") || strings.Contains(out, "hm-cut") {
		t.Fatalf("refused page leaks: %s", out)
	}
	if !strings.Contains(out, "attrs:&lt;p&gt;"+accessTeaserText+"&lt;/p&gt;") {
		t.Errorf("template-visible content is not the teaser: %s", out)
	}
}

func TestAccessRender_NoProviderIsTeaser(t *testing.T) {
	chk := &fakeChecker{}
	f := accessFixture(t, chk, func() (pluginhost.AccessProviderInfo, bool) { return pluginhost.AccessProviderInfo{}, false })
	out := f.get(accessGatedPage, withCookies("hmp_club_s=ok")).Body.String()
	if strings.Contains(out, accessGatedText) || chk.count() != 0 {
		t.Fatalf("no provider must serve the teaser without a check (calls %d): %s", chk.count(), out)
	}
}

// blockingChecker waits for its context, as a hung provider would.
type blockingChecker struct{}

func (blockingChecker) Granted(ctx context.Context, _ map[string]string, _ sdk.EntityRef, _ sdk.AccessRequirement) bool {
	<-ctx.Done()
	return true // even a late "yes" must not unlock the page
}

func TestAccessRender_TimeoutServesTeaser(t *testing.T) {
	f := accessFixture(t, blockingChecker{}, accessProviderInfo)
	start := time.Now()
	out := f.get(accessGatedPage, withCookies("hmp_club_s=ok")).Body.String()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
	if strings.Contains(out, accessGatedText) || !strings.Contains(out, accessTeaserText) {
		t.Fatalf("timeout must serve the teaser: %s", out)
	}
}

func TestAccessTeaser_StaticExport(t *testing.T) {
	chk := &fakeChecker{}
	f := accessFixture(t, chk, accessProviderInfo)
	var sawCookie string
	s := &Server{router: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawCookie = r.Header.Get("Cookie")
		f.h.handleRenderCatchAll(w, r)
	})}
	base, _ := url.Parse("https://example.com")
	var body bytes.Buffer
	if _, err := (&staticSource{s: s, base: base}).Fetch(context.Background(), accessGatedPage, &body); err != nil {
		t.Fatal(err)
	}
	if sawCookie != "" || chk.count() != 0 {
		t.Fatalf("export sent cookie %q, checker calls %d", sawCookie, chk.count())
	}
	if !strings.Contains(body.String(), accessTeaserText) || strings.Contains(body.String(), accessGatedText) {
		t.Fatalf("export body: %s", body.String())
	}
}

func assertGatedHeaders(t *testing.T, name string, h http.Header) {
	t.Helper()
	cc := h.Get("Cache-Control")
	if cc != "private, no-cache" || strings.Contains(cc, "max-age") || !hasVaryCookie(h) || h.Get("ETag") != "" {
		t.Errorf("%s: Cache-Control=%q Vary=%q ETag=%q", name, cc, h.Values("Vary"), h.Get("ETag"))
	}
}

func TestAccessHeaders_GatedAnonymousRevalidates(t *testing.T) {
	chk := &fakeChecker{}
	f := accessFixture(t, chk, accessProviderInfo)
	for _, p := range []string{accessGatedPage, accessGatedPage + "?format=md", accessGatedPage + "?format=json"} {
		w := f.get(p)
		assertGatedHeaders(t, p, w.Header())
		if !strings.Contains(w.Body.String(), accessTeaserText) || strings.Contains(w.Body.String(), accessGatedText) {
			t.Errorf("%s: body is not the teaser: %s", p, w.Body.String())
		}
	}
	ref := f.get(accessGatedPage, withCookies("hmp_club_ref=abc"))
	assertGatedHeaders(t, "ref cookie", ref.Header())

	r := httptest.NewRequest(http.MethodHead, accessGatedPage, nil)
	w := httptest.NewRecorder()
	f.h.handleRenderCatchAll(w, r)
	assertGatedHeaders(t, "HEAD", w.Header())

	if len(f.cache.sets) != 0 || chk.count() != 0 {
		t.Errorf("cache sets=%d checker calls=%d", len(f.cache.sets), chk.count())
	}
	for k, b := range f.cache.data {
		if bytes.Contains(b, []byte(accessTeaserText)) {
			t.Errorf("teaser stored under %q", k)
		}
	}
}

func TestAccessHeaders_PublicEntryUnchanged(t *testing.T) {
	f := accessFixture(t, &fakeChecker{}, accessProviderInfo)
	f.next = func() (*routeResult, pageOutcome, error) {
		e := &entity.Entity{ID: uuid.New(), Name: "Open", Attributes: jsontext.Value(`{"content":"<p>open</p>"}`)}
		return &routeResult{Page: &PublicPageResponse{Entity: e}, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	for i := 0; i < 2; i++ {
		w := f.get("/open")
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=60, s-maxage=300" {
			t.Errorf("GET %d Cache-Control = %q", i+1, cc)
		}
		if hasVaryCookie(w.Header()) {
			t.Errorf("GET %d Vary = %q", i+1, w.Header().Values("Vary"))
		}
	}
	if f.resolves != 1 || len(f.cache.sets) == 0 {
		t.Errorf("public page not cached: resolves=%d sets=%d", f.resolves, len(f.cache.sets))
	}
}

func TestAccessHeaders_MemberPrivate(t *testing.T) {
	f := accessFixture(t, &fakeChecker{}, accessProviderInfo)
	w := f.get(accessGatedPage, withCookies("hmp_club_s=ok"))
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if !hasVaryCookie(w.Header()) {
		t.Errorf("Vary = %q", w.Header().Values("Vary"))
	}
	if !strings.Contains(w.Body.String(), accessGatedText) {
		t.Errorf("member body lacks the gated text: %s", w.Body.String())
	}
	if len(f.cache.sets) != 0 {
		t.Errorf("member page stored: %d sets", len(f.cache.sets))
	}
}
