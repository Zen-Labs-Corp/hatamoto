package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/httpx"
)

// "/p/{slug}" and the plugin mount coexist in one ServeMux: one segment goes
// to the slug route (no 307 to a trailing slash), deeper paths to the plugin.
func TestPluginSlugRouteBesideMount(t *testing.T) {
	mux := http.NewServeMux()
	g := httpx.NewGroup(mux, "")
	g.HandleFunc("GET "+pluginSlugPath, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("slug:" + r.PathValue("slug")))
	})
	g.HandleFunc("GET "+pluginPublicMount, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("plugin:" + r.PathValue("plugin") + ":" + r.PathValue("rest")))
	})
	for path, want := range map[string]string{
		"/p/hello":      "slug:hello",
		"/p/plug/x":     "plugin:plug:x",
		"/p/plug/x/y/z": "plugin:plug:x/y/z",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s: %d %q, want 200 %q", path, w.Code, w.Body.String(), want)
		}
	}
}

func pluginRouteRequest(method, path, plugin, rest string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.SetPathValue("plugin", plugin)
	r.SetPathValue("rest", rest)
	return r
}

// An unknown plugin name on a GET/HEAD falls through to the render catch-all
// (stored redirect, else the HTML 404); other methods and a missing render
// engine keep the JSON 404.
func TestPluginPublicRouteUnknownFallsThrough(t *testing.T) {
	f := newRenderFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Redirect: &redirectHit{Target: "/new", Status: 301}}, pageOutcome{Status: 200}, nil
	}
	s := &Server{renderHandlers: f.h}

	for _, m := range []string{http.MethodGet, http.MethodHead} {
		w := httptest.NewRecorder()
		s.handlePluginPublicRoute(w, pluginRouteRequest(m, "/p/gone/", "gone", ""))
		if w.Code != 301 || w.Header().Get("Location") != "/new" {
			t.Errorf("%s: %d %q, want 301 /new", m, w.Code, w.Header().Get("Location"))
		}
	}

	w := httptest.NewRecorder()
	s.handlePluginPublicRoute(w, pluginRouteRequest(http.MethodPost, "/p/gone/x", "gone", "x"))
	if w.Code != 404 || w.Header().Get("Content-Type") == "" || w.Header().Get("Location") != "" {
		t.Errorf("POST: %d %q %q, want the plain 404", w.Code, w.Header().Get("Content-Type"), w.Header().Get("Location"))
	}

	w = httptest.NewRecorder()
	(&Server{}).handlePluginPublicRoute(w, pluginRouteRequest(http.MethodGet, "/p/gone/x", "gone", "x"))
	if w.Code != 404 || w.Header().Get("Location") != "" {
		t.Errorf("nil render handlers: %d, want 404", w.Code)
	}
}
