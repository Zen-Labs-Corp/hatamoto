//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/server"
)

// The page served at "/" also answered at its own slug with 200 and a
// canonical pointing at the slug, so the home page had two addresses. On a
// fresh install that is the first-boot page at /home. Its own path now answers
// with a 301 to "/" (issue #812).
func TestHomePageOwnPathRedirectsToRoot_Integration(t *testing.T) {
	r := newWPRig(t, "https://old.example.test")
	h := server.New(r.cfg, r.db, quietLogger()).Handler()
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "new-site.example.test"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/"); rec.Code != http.StatusOK {
		t.Fatalf("/ answered %d", rec.Code)
	}
	rec := get("/home")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("/home answered %d, want 301 to /", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/" && loc != "https://new-site.example.test/" {
		t.Errorf("/home redirects to %q, want /", loc)
	}
}
