package server

import (
	"net/http"
	"testing"
)

// A bare /p/<installed plugin> keeps the mux's old answer, a 307 to
// /p/<plugin>/ with the query; any other name renders as a page.
func TestPluginSlugBareRedirect(t *testing.T) {
	f := newRenderFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{NotFound: true}, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
	}
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
		subSitemap: stub("sub"), llms: stub("llms"), xsl: stub("xsl"), formPost: stub("form"),
		pluginKnown: func(name string) bool { return name == "capa" },
	})
	w := getPath(h, "/p/capa?a=1&b=2")
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/p/capa/?a=1&b=2" {
		t.Errorf("/p/capa: %d -> %q, want 307 -> /p/capa/?a=1&b=2", w.Code, w.Header().Get("Location"))
	}
	if w := getPath(h, "/p/capa"); w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/p/capa/" {
		t.Errorf("/p/capa: %d -> %q", w.Code, w.Header().Get("Location"))
	}
	if w := getPath(h, "/p/other"); w.Code != http.StatusNotFound {
		t.Errorf("/p/other: %d, want the rendered 404", w.Code)
	}
}
