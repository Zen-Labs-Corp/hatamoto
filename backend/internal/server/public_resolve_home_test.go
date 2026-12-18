package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

// The home page answers at "/" and, until now, at its own slug too, with a
// canonical pointing at the slug: two addresses for one page. Its own path
// now 301s to "/" (issue #812), with the sitemap's rule for which page is home.
func TestResolveRoute_HomePageOwnPathRedirects(t *testing.T) {
	t.Parallel()
	home := fixtureEntity("page", "home", "")
	about := fixtureEntity("page", "about", "")
	tests := []struct {
		name   string
		homeID func(context.Context) (uuid.UUID, bool)
		path   string
		want   string // redirect target, "" for the page itself
	}{
		{"no home page set: the page with the slug home", func(context.Context) (uuid.UUID, bool) { return uuid.Nil, true }, "/home", "/"},
		{"no home page set: other pages stay", func(context.Context) (uuid.UUID, bool) { return uuid.Nil, true }, "/about", ""},
		{"the configured home page", func(context.Context) (uuid.UUID, bool) { return about.ID, true }, "/about/", "/"},
		{"a page called home that is not the home page", func(context.Context) (uuid.UUID, bool) { return about.ID, true }, "/home", ""},
		{"setting unreadable: nothing moves", func(context.Context) (uuid.UUID, bool) { return uuid.Nil, false }, "/home", ""},
		{"no setting reader (preview, tests)", nil, "/home", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRouteFixture(t)
			f.deps.repo = &fakeResolveRepo{rows: []*entity.Entity{home, about}}
			f.deps.homeID = tt.homeID
			res, _, err := newRouteTestServer().resolveRouteWith(context.Background(), f.deps, tt.path, httptest.NewRequest("GET", tt.path, nil))
			if err != nil || res == nil {
				t.Fatalf("got %+v %v", res, err)
			}
			switch {
			case tt.want == "" && res.Redirect != nil:
				t.Errorf("redirected to %s, want the page", res.Redirect.Target)
			case tt.want != "" && (res.Redirect == nil || res.Redirect.Target != tt.want || res.Redirect.Status != http.StatusMovedPermanently):
				t.Errorf("redirect = %+v, want 301 to %s", res.Redirect, tt.want)
			}
		})
	}
}

// In a multilingual site each locale has its own home: /fr/home goes to /fr/.
func TestResolveRoute_LocaleHomePageOwnPathRedirects(t *testing.T) {
	t.Parallel()
	f := newLocaleRouteFixture(t, false, fixtureLocales...)
	home := fixtureEntity("page", "home", "")
	home.Locale = "fr"
	f.deps.repo = &scopedRepo{fakeResolveRepo{rows: []*entity.Entity{home}}}
	f.deps.homeID = func(context.Context) (uuid.UUID, bool) { return uuid.New(), true }
	res, _, err := newRouteTestServer().resolveRouteWith(context.Background(), f.deps, "/fr/home", httptest.NewRequest("GET", "/fr/home", nil))
	if err != nil || res == nil {
		t.Fatalf("got %+v %v", res, err)
	}
	if res.Redirect == nil || res.Redirect.Target != "/fr" && res.Redirect.Target != "/fr/" {
		t.Errorf("redirect = %+v, want 301 to /fr/", res.Redirect)
	}
}
