package server

import (
	"net/http"
	"testing"
)

func TestFormFileLinkRouteMounted(t *testing.T) {
	f := newRenderFixture(t)
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
		subSitemap: stub("sub"), llms: stub("llms"), xsl: stub("xsl"), formPost: stub("form"),
		fileLink: stub("file"),
		capture: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/-/ff/abc.def" {
					t.Error("form file link went through capture")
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
		{"GET", 200, "file"},
		{"HEAD", 200, ""},
		{"POST", 405, ""},
	} {
		w := commentRoutesDo(h, c.method, "/-/ff/abc.def")
		if w.Code != c.code || (c.body != "" && w.Body.String() != c.body) {
			t.Errorf("%s: %d %q", c.method, w.Code, w.Body.String())
		}
	}
}

func TestRedactFormFileLinkToken(t *testing.T) {
	if got := redactPreviewToken("/-/ff/abc.def"); got != "/-/ff/<token>" {
		t.Errorf("got %q", got)
	}
}
