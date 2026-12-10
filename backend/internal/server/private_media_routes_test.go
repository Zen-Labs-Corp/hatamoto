package server

import (
	"net/http"
	"testing"
)

func TestPrivateMediaRouteMounted(t *testing.T) {
	f := newRenderFixture(t)
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
		subSitemap: stub("sub"), llms: stub("llms"), xsl: stub("xsl"), formPost: stub("form"),
		privateMedia: stub("pm"),
		capture: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/-/pm/abc.def" {
					t.Error("private media link went through capture")
				}
				next.ServeHTTP(w, req)
			})
		},
	})
	for _, c := range []struct {
		method string
		code   int
		body   string
	}{
		{"GET", 200, "pm"},
		{"HEAD", 200, ""},
		{"POST", 405, ""},
	} {
		w := commentRoutesDo(h, c.method, "/-/pm/abc.def")
		if w.Code != c.code || (c.body != "" && w.Body.String() != c.body) {
			t.Errorf("%s: %d %q", c.method, w.Code, w.Body.String())
		}
	}
}

func TestRedactPrivateMediaToken(t *testing.T) {
	if got := redactPreviewToken("/-/pm/abc.def"); got != "/-/pm/<token>" {
		t.Errorf("got %q", got)
	}
}
