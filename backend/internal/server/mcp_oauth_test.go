package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

// oauthBoot boots the real routes with a public base URL and a store.
func oauthBoot(t *testing.T, on func(context.Context) bool) http.Handler {
	t.Helper()
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.PublicSite.BaseURL = "https://site.example"
	s.mcpOAuth = mcpoauth.NewStore(nil, mcpoauth.Options{})
	s.mcpOAuthOn = on
	s.hooks = hooks.New(s.logger)
	s.setupRoutes()
	return s.buildHandler()
}

func oauthDo(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var oauthDiscoveryRequests = [][2]string{
	{"GET", "/.well-known/oauth-protected-resource"},
	{"GET", "/.well-known/oauth-protected-resource/mcp"},
	{"GET", "/.well-known/oauth-authorization-server"},
	{"POST", "/oauth/register"},
}

func TestMCPOAuthOffAnswersNotFound(t *testing.T) {
	h := oauthBoot(t, nil)
	for _, rq := range oauthDiscoveryRequests {
		rec := oauthDo(h, rq[0], rq[1], `{}`)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status %d, want 404", rq[0], rq[1], rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"not found"}` {
			t.Errorf("%s %s: body %q", rq[0], rq[1], got)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s %s: Cache-Control %q", rq[0], rq[1], cc)
		}
	}
	rec := oauthDo(h, "POST", "/mcp", `{}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /mcp: status %d, want 401", rec.Code)
	}
	if v := rec.Header().Get("WWW-Authenticate"); strings.Contains(v, "resource_metadata") {
		t.Errorf("WWW-Authenticate advertises metadata while off: %q", v)
	}
}

func TestMCPOAuthOnServesMetadata(t *testing.T) {
	h := oauthBoot(t, func(context.Context) bool { return true })
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-authorization-server"} {
		rec := oauthDo(h, "GET", p, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", p, rec.Code)
		}
		var doc map[string]any
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		if p == "/.well-known/oauth-authorization-server" && doc["issuer"] != "https://site.example" {
			t.Errorf("issuer = %v", doc["issuer"])
		}
	}
	rec := oauthDo(h, "POST", "/mcp", `{}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /mcp: status %d, want 401", rec.Code)
	}
	want := `resource_metadata="https://site.example/.well-known/oauth-protected-resource"`
	if v := rec.Header().Get("WWW-Authenticate"); !strings.Contains(v, want) {
		t.Errorf("WWW-Authenticate = %q, want it to contain %s", v, want)
	}
}

func TestMCPOAuthEnabledWithoutSiteConfigIsOff(t *testing.T) {
	if (&Server{}).mcpOAuthEnabled(context.Background()) {
		t.Fatal("the switch reads on without site settings")
	}
}
