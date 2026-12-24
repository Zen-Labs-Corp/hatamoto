package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/statichost"
)

// slashFixture is a render fixture whose snapshot carries the slash flag and,
// when set is non-nil, a locale set.
func slashFixture(t *testing.T, slash bool, set *entity.LocaleSet) *renderFixture {
	t.Helper()
	f := newRenderFixture(t)
	reg := entity.NewURLRegistry(pageSchemaLister{}, nil)
	reg.SetTrailingSlash(func(context.Context) (bool, error) { return slash, nil })
	if set != nil {
		reg.SetLocales(func(context.Context) (*entity.LocaleSet, error) { return set, nil })
	}
	f.h.snapshot = reg.Snapshot
	f.next = okPage("About")
	return f
}

func wantSlashRedirect(t *testing.T, w *httptest.ResponseRecorder, loc string) {
	t.Helper()
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != loc {
		t.Fatalf("status %d location %q, want 301 %q", w.Code, w.Header().Get("Location"), loc)
	}
}

func TestSlashRedirectBasics(t *testing.T) {
	f := slashFixture(t, true, nil)
	wantSlashRedirect(t, f.get("/about"), "/about/")
	wantSlashRedirect(t, f.get("/about?x=1"), "/about/?x=1")
	if w := f.get("/about/"); w.Code != 200 {
		t.Fatalf("/about/ status %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodHead, "/about", nil)
	w := httptest.NewRecorder()
	f.h.handleRenderCatchAll(w, r)
	wantSlashRedirect(t, w, "/about/")
}

func TestSlashRedirectRouteKinds(t *testing.T) {
	f := slashFixture(t, true, nil)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Archive: &resolvedArchive{}, Kind: resolveKindArchive}, pageOutcome{Status: 200}, nil
	}
	wantSlashRedirect(t, f.get("/blog"), "/blog/")
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Listing: &listingRoute{}}, pageOutcome{Status: 200}, nil
	}
	wantSlashRedirect(t, f.get("/tag/go"), "/tag/go/")
}

func TestSlashRedirectIneligible(t *testing.T) {
	f := slashFixture(t, true, nil)
	for _, p := range []string{"/feed.xml", "/api/x", "/media/x.png", "/media/2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3/x"} {
		if w := f.get(p); w.Code == http.StatusMovedPermanently {
			t.Errorf("%s redirected to %q", p, w.Header().Get("Location"))
		}
	}
	if w := f.get("/"); w.Code != 200 {
		t.Errorf("/ status %d", w.Code)
	}
}

func TestSlashRedirectProtocolRelativeNeverRedirects(t *testing.T) {
	f := slashFixture(t, true, nil)
	for _, p := range []string{"//evil.com", "/\\evil.com", "/\\evil.com/x"} {
		w := f.get(p)
		if w.Code == http.StatusMovedPermanently {
			t.Errorf("%q got a 301", p)
		}
		if loc := w.Header().Get("Location"); strings.HasPrefix(loc, "//") || strings.HasPrefix(loc, "/\\") {
			t.Errorf("%q Location %q is protocol-relative", p, loc)
		}
	}
}

func TestSlashRedirectNotFoundStays404(t *testing.T) {
	f := slashFixture(t, true, nil)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{NotFound: true}, pageOutcome{Status: 404, NotFound: true}, nil
	}
	if w := f.get("/missing"); w.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", w.Code)
	}
}

func TestSlashRedirectUserRedirectWins(t *testing.T) {
	f := slashFixture(t, true, nil)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Redirect: &redirectHit{Target: "/elsewhere", Status: http.StatusFound}}, pageOutcome{}, nil
	}
	w := f.get("/about")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/elsewhere" {
		t.Fatalf("resolved redirect: status %d location %q", w.Code, w.Header().Get("Location"))
	}
	// A rule created after the page was cached wins over the slash step too.
	f.next = okPage("About")
	f.get("/about/")
	f.redirect = &redirect.Redirect{TargetURL: "/elsewhere", StatusCode: http.StatusFound}
	w = f.get("/about")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/elsewhere" {
		t.Fatalf("cached redirect: status %d location %q", w.Code, w.Header().Get("Location"))
	}
}

func TestSlashRedirectAfterCachedPage(t *testing.T) {
	f := slashFixture(t, true, nil)
	if w := f.get("/about/"); w.Code != 200 {
		t.Fatalf("prime status %d", w.Code)
	}
	if len(f.cache.sets) != 1 {
		t.Fatalf("cache sets = %v, want the primed page", f.cache.sets)
	}
	wantSlashRedirect(t, f.get("/about"), "/about/")
	if len(f.cache.sets) != 1 {
		t.Errorf("the redirect was cached: %v", f.cache.sets)
	}
}

func TestSlashRedirectSkipsExport(t *testing.T) {
	f := slashFixture(t, true, nil)
	w := f.get("/about", func(r *http.Request) { *r = *r.WithContext(statichost.WithExport(r.Context())) })
	if w.Code != 200 {
		t.Fatalf("export status %d", w.Code)
	}
}

func TestSlashRedirectOff(t *testing.T) {
	f := slashFixture(t, false, nil)
	for _, p := range []string{"/about", "/about/"} {
		if w := f.get(p); w.Code != 200 {
			t.Errorf("%s status %d", p, w.Code)
		}
	}
}

func TestSlashRedirectLocaleHome(t *testing.T) {
	set, err := entity.NewLocaleSet("en", []entity.LocaleEntry{{Tag: "en", Segment: "en"}, {Tag: "fr", Segment: "fr"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	f := slashFixture(t, true, set)
	wantSlashRedirect(t, f.get("/fr"), "/fr/")
	// The bare root goes straight to the default locale's slash form.
	w := httptest.NewRecorder()
	f.h.handleRenderHome(w, httptest.NewRequest(http.MethodGet, "/?x=1", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/en/?x=1" {
		t.Fatalf("root: status %d location %q", w.Code, w.Header().Get("Location"))
	}
	f = slashFixture(t, false, set)
	if w := f.get("/"); w.Header().Get("Location") != "/en" {
		t.Fatalf("flag off root location %q", w.Header().Get("Location"))
	}
}
