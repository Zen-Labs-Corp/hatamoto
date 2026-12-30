package server

import (
	"net/http"
	"testing"
)

func TestPreviewPinRoutesMounted(t *testing.T) {
	f := newRenderFixture(t)
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
		subSitemap: stub("sub"), llms: stub("llms"), xsl: stub("xsl"), formPost: stub("form"),
		previewPinJS: stub("js"), previewPins: stub("pins"), previewPinPost: stub("post"), previewPinOpen: stub("open"),
		capture: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				t.Errorf("%s went through capture", req.URL.Path)
				next.ServeHTTP(w, req)
			})
		},
	})
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/-/preview/pin.js", "js"},
		{"GET", "/-/preview/pins", "pins"},
		{"GET", "/-/preview/open", "open"},
	} {
		if w := commentRoutesDo(h, c.method, c.path); w.Code != 200 || w.Body.String() != c.want {
			t.Errorf("%s %s: %d %q", c.method, c.path, w.Code, w.Body.String())
		}
	}
	// The post has its own limiter: a burst of 5, then 429.
	var codes []int
	for i := 0; i < 7; i++ {
		codes = append(codes, commentRoutesDo(h, "POST", "/-/preview/pin").Code)
	}
	if codes[0] != 200 || codes[4] != 200 || codes[5] != 429 || codes[6] != 429 {
		t.Errorf("post codes = %v", codes)
	}
}
