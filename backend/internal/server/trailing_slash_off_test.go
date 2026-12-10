package server

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/render"
)

// With the setting off, or no snapshot at all, public URLs are the slashless
// forms they were before the setting existed and both request forms serve 200.
func TestTrailingSlashOffServesBothForms(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(t *testing.T) *renderFixture{
		"flag off":     func(t *testing.T) *renderFixture { return slashFixture(t, false, nil) },
		"nil snapshot": func(t *testing.T) *renderFixture { f := newRenderFixture(t); f.next = okPage("About"); return f },
	} {
		f := mk(t)
		bodies := map[string]string{}
		for _, p := range []string{"/about", "/about/", "/blog", "/blog/"} {
			w := f.get(p)
			if w.Code != 200 {
				t.Errorf("%s %s: status %d, location %q", name, p, w.Code, w.Header().Get("Location"))
			}
			bodies[p] = w.Body.String()
		}
		if bodies["/about"] != bodies["/about/"] {
			t.Errorf("%s: /about and /about/ bodies differ", name)
		}
	}
}

func TestTrailingSlashOffSlashlessLiterals(t *testing.T) {
	t.Parallel()
	snap := slashSnapshot(t, false, map[string]string{"page": "", "post": ""})

	f := newRouteFixture(t)
	f.deps.snapshot = func(context.Context) (*entity.URLSnapshot, error) { return snap, nil }
	f.deps.repo = &fakeResolveRepo{rows: []*entity.Entity{fixtureEntity("page", "about", "")}}
	res, _, err := newRouteTestServer().resolveRouteWith(context.Background(), f.deps, "/about", httptest.NewRequest("GET", "/about", nil))
	if err != nil || res == nil || res.CanonicalURL != "/about" {
		t.Errorf("canonical = %+v %v, want /about", res, err)
	}

	other := uuid.New()
	slug := "about"
	l := &navLinks{snap: snap, homeID: uuid.New()}
	if got := l.menuHref(&menu.MenuItem{EntityID: &other, EntitySlug: &slug}); got != "/about" {
		t.Errorf("menu href = %q, want /about", got)
	}

	pg := render.NewPagination(snap.Public("/blog"), url.Values{}, 2, 10, 30)
	if got := pg.URL(2); got != "/blog?page=2" {
		t.Errorf("pagination = %q, want /blog?page=2", got)
	}

	in := sitemapInput{Snap: slashMultiSnapshot(t, false), BaseURL: "https://x.io", Today: testToday}
	about := localeEntry("about", "en", nil)
	misc, _ := planSitemap(sitemapInput{Snap: in.Snap, BaseURL: in.BaseURL, Today: in.Today, Entries: []*entity.SitemapEntry{about}}).GroupURLs("misc")
	if len(misc) != 1 || misc[0].Loc != "https://x.io/about" {
		t.Errorf("sitemap = %+v, want https://x.io/about", misc)
	}

	refs := []llmsRef{{entry: about, path: "/about"}}
	secs := llmsSections(planSitemap(in), in, refs, nil, nil, func(llmsRef) bool { return false }, "", "")
	var paths []string
	for _, s := range secs {
		for _, it := range s.Items {
			paths = append(paths, it.Path)
		}
	}
	if len(paths) != 1 || paths[0] != "/about" {
		t.Errorf("llms paths = %v, want [/about]", paths)
	}
}
