package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// fallbackRig is a render fixture with a page at /item and the stub plugin
// declaring page_path_fallback on /item/. Other paths resolve to not found.
type fallbackRig struct {
	*renderFixture
	pages map[string]func() (*routeResult, pageOutcome, error)
	rt    *pluginhost.Runtime
	views []*render.PageView // every view the fixture built, in order
}

func newFallbackRig(t *testing.T, mutate func(*sdk.Manifest)) *fallbackRig {
	t.Helper()
	f := newRenderFixture(t)
	_, s := bootRoutes(t)
	rt := capaRuntimeWith(t, s, func(m *sdk.Manifest) {
		m.SDK, m.PagePathPrefixes, m.PagePathFallback = "^0.32", []string{"/item/"}, true
		if mutate != nil {
			mutate(m)
		}
	})
	f.h.pageFilter = pluginhost.NewPageFilter(rt, s.hooks)
	g := &fallbackRig{renderFixture: f, rt: rt, pages: map[string]func() (*routeResult, pageOutcome, error){"/item": membersPage}}
	f.h.resolve = func(_ context.Context, p string, _ *http.Request) (*routeResult, pageOutcome, error) {
		f.mu.Lock()
		f.resolves++
		f.mu.Unlock()
		if fn, ok := g.pages[p]; ok {
			return fn()
		}
		return &routeResult{NotFound: true}, pageOutcome{NotFound: true}, nil
	}
	base := f.h.buildView
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v, err := base(ctx, r, rr)
		if err == nil {
			g.views = append(g.views, v)
		}
		return v, err
	}
	return g
}

// wantFallbackPrivate checks the headers every fallback answer carries, 200 or 404.
func wantFallbackPrivate(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q", cc)
	}
	if !strings.Contains(w.Header().Get("Vary"), "Cookie") {
		t.Errorf("Vary = %q", w.Header().Get("Vary"))
	}
}

func hasCookie(w *httptest.ResponseRecorder, name string) bool {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return true
		}
	}
	return false
}

func TestPageFallbackClaimed(t *testing.T) {
	g := newFallbackRig(t, nil)
	w := g.get("/item/ada")
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	for _, want := range []string{
		"Profile of Ada",
		"<title>Ada Lovelace | Fixture Site</title>",
		`rel="canonical" href="https://x.io/item/ada"`,
		`property="og:url" content="https://x.io/item/ada"`,
		`property="og:title" content="Ada Lovelace"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
	wantFallbackPrivate(t, w)
	if len(g.cache.sets) != 0 {
		t.Errorf("a fallback page was stored: %d sets", len(g.cache.sets))
	}
	if !hasCookie(w, "hmp_capa_visited") {
		t.Errorf("the owner's cookie was not set on the claimed page")
	}
	if g.resolves != 2 {
		t.Errorf("resolves = %d, want 2 (path, then base)", g.resolves)
	}
	if len(g.views) != 1 || !g.views[0].PathFallback {
		t.Errorf("the view was not marked PathFallback")
	}
}

// The base page's own canonical (a loader or editor canonical_url) must not
// reach a fallback URL.
func TestPageFallbackCanonicalOverride(t *testing.T) {
	g := newFallbackRig(t, nil)
	g.pages["/item"] = func() (*routeResult, pageOutcome, error) {
		rr, o, err := membersPage()
		rr.CanonicalURL = "https://x.io/item"
		rr.Page.Meta.CanonicalURL = "https://x.io/item"
		rr.Page.Entity.Attributes = jsontext.Value(`{"canonical_url":"https://x.io/item","page_sections":[]}`)
		return rr, o, err
	}
	body := g.get("/item/ada").Body.String()
	if !strings.Contains(body, `rel="canonical" href="https://x.io/item/ada"`) || strings.Contains(body, `href="https://x.io/item"`) {
		t.Errorf("canonical not overridden:\n%s", body)
	}
}

// Parts of the base view that describe /item, not /item/ada, are left out.
func TestPageFallbackDropsBaseViewParts(t *testing.T) {
	g := newFallbackRig(t, nil)
	build := g.h.buildView
	g.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v, err := build(ctx, r, rr)
		v.Alternates = []render.Alternate{{Locale: "fr", Lang: "fr", Href: "https://x.io/fr/item"}}
		v.XDefaultHref = "https://x.io/item"
		v.JSONLD = []jsontext.Value{jsontext.Value(`{"@type":"WebPage","name":"BASE-MARKER"}`)}
		v.Breadcrumb = []render.Crumb{{Name: "Home", URL: "/"}, {Name: "Item", URL: "/item"}}
		v.Comments, v.CommentCount, v.CommentsOpen = &render.CommentThread{}, 3, true
		return v, err
	}
	w := g.get("/item/ada")
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	for _, bad := range []string{"hreflang", "BASE-MARKER", "BreadcrumbList"} {
		if strings.Contains(body, bad) {
			t.Errorf("fallback body still has %q", bad)
		}
	}
	v := g.views[0]
	if v.Comments != nil || v.CommentCount != 0 || v.CommentsOpen || len(v.Breadcrumb) != 0 || !v.PathFallback {
		t.Errorf("view not cleared: %+v", v)
	}
}

func TestPageFallbackFailsClosed(t *testing.T) {
	cases := []struct {
		name, path string
		setup      func(*fallbackRig)
		resolves   int
	}{
		{name: "no claim", path: "/item/nobody", resolves: 2},
		{name: "plugin error", path: "/item/err", resolves: 2},
		{name: "timeout", path: "/item/slow", resolves: 2},
		{name: "invalid title", path: "/item/badtitle", resolves: 2},
		{name: "title too long", path: "/item/longtitle", resolves: 2},
		{name: "owner unloaded", path: "/item/ada", resolves: 1, setup: func(g *fallbackRig) {
			g.rt.Unload(context.Background(), "capa")
		}},
		{name: "no base page", path: "/item/ada", resolves: 2, setup: func(g *fallbackRig) { delete(g.pages, "/item") }},
		{name: "base redirects", path: "/item/ada", resolves: 2, setup: func(g *fallbackRig) {
			g.pages["/item"] = func() (*routeResult, pageOutcome, error) {
				return &routeResult{Redirect: &redirectHit{Target: "/elsewhere", Status: 301}}, pageOutcome{}, nil
			}
		}},
		{name: "base is a listing", path: "/item/ada", resolves: 2, setup: func(g *fallbackRig) {
			g.pages["/item"] = func() (*routeResult, pageOutcome, error) {
				return &routeResult{Listing: &listingRoute{}}, pageOutcome{Status: 200}, nil
			}
		}},
		{name: "base is an archive", path: "/item/ada", resolves: 2, setup: func(g *fallbackRig) {
			g.pages["/item"] = func() (*routeResult, pageOutcome, error) {
				return &routeResult{Archive: &resolvedArchive{}}, pageOutcome{Status: 200}, nil
			}
		}},
		{name: "builder-only base", path: "/item/ada", resolves: 2, setup: func(g *fallbackRig) {
			build := g.h.buildView
			g.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
				v, err := build(ctx, r, rr)
				v.Doc = &builder.Doc{}
				return v, err
			}
		}},
		{name: "locale-prefixed path", path: "/fr/item/ada", resolves: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mutate func(*sdk.Manifest)
			if tc.name == "timeout" {
				mutate = func(m *sdk.Manifest) { m.Limits.HookTimeoutsMS = map[string]uint64{"render.page": 50} }
			}
			g := newFallbackRig(t, mutate)
			if tc.setup != nil {
				tc.setup(g)
			}
			w := g.get(tc.path)
			if w.Code != 404 {
				t.Fatalf("status %d, want 404", w.Code)
			}
			if strings.Contains(w.Body.String(), "Profile of Ada") {
				t.Error("the plugin's blocks were served")
			}
			wantFallbackPrivate(t, w)
			if hasCookie(w, "hmp_capa_visited") {
				t.Error("a plugin cookie was set on the 404")
			}
			if g.resolves != tc.resolves {
				t.Errorf("resolves = %d, want %d", g.resolves, tc.resolves)
			}
			if len(g.cache.sets) != 0 {
				t.Errorf("%d cache sets", len(g.cache.sets))
			}
			if len(g.notFound) != 1 || g.notFound[0] != strings.TrimSuffix(tc.path, "/") {
				t.Errorf("404 log = %v", g.notFound)
			}
		})
	}
}

// A page that exists at the requested path is served as before: the base is not
// resolved and the plugin sees no base_path.
func TestPageFallbackRealPageWins(t *testing.T) {
	g := newFallbackRig(t, nil)
	g.pages["/item/ada"] = membersPage
	w := g.get("/item/ada")
	if w.Code != 200 || strings.Contains(w.Body.String(), "Profile of Ada") {
		t.Fatalf("status %d, body %s", w.Code, w.Body.String())
	}
	if g.resolves != 1 {
		t.Errorf("resolves = %d, want 1", g.resolves)
	}
	if !hasCookie(w, "hmp_capa_visited") {
		t.Error("the ordinary render.page branch did not run")
	}
	if g.views[0].PathFallback {
		t.Error("a real page was marked PathFallback")
	}
}

// Without the manifest flag a prefix 404 stays a 404 and the base is not tried.
func TestPageFallbackNeedsFlag(t *testing.T) {
	g := newFallbackRig(t, func(m *sdk.Manifest) { m.PagePathFallback = false })
	w := g.get("/item/ada")
	if w.Code != 404 || g.resolves != 1 {
		t.Fatalf("status %d resolves %d, want 404 and 1", w.Code, g.resolves)
	}
}

// A base page the visitor cannot open is a quiet 404 and the plugin is not called.
func TestPageFallbackGatedBase(t *testing.T) {
	g := newFallbackRig(t, nil)
	g.h.entryAccess = &entryAccess{}
	g.pages["/item"] = func() (*routeResult, pageOutcome, error) {
		rr, o, err := membersPage()
		rr.Page.Entity.Attributes = jsontext.Value(`{"access":{"level":"paid"},"page_sections":[]}`)
		return rr, o, err
	}
	w := g.get("/item/ada")
	if w.Code != 404 || strings.Contains(w.Body.String(), "Profile of Ada") {
		t.Fatalf("status %d", w.Code)
	}
	if len(g.notFound) != 0 {
		t.Errorf("a gate refusal was logged as a broken link: %v", g.notFound)
	}
	if hasCookie(w, "hmp_capa_visited") {
		t.Error("the plugin ran for a gated base")
	}
}

// On a trailing-slash site only a claimed path redirects to its slash form.
func TestPageFallbackTrailingSlash(t *testing.T) {
	g := newFallbackRig(t, nil)
	reg := entity.NewURLRegistry(pageSchemaLister{}, nil)
	reg.SetTrailingSlash(func(context.Context) (bool, error) { return true, nil })
	g.h.snapshot = reg.Snapshot

	if w := g.get("/item/nobody"); w.Code != 404 {
		t.Errorf("unclaimed: status %d, want 404", w.Code)
	}
	wantSlashRedirect(t, g.get("/item/ada"), "/item/ada/")
	w := g.get("/item/ada/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Profile of Ada") {
		t.Errorf("slash form: status %d", w.Code)
	}
}
