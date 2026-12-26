package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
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
	{"GET", "/oauth/authorize"},
	{"POST", "/oauth/register"},
	{"POST", "/oauth/token"},
	{"POST", "/oauth/revoke"},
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

// With the switch on, a malformed token or revoke request is refused before the store is
// reached (the store here has no database).
func TestMCPOAuthTokenAndRevokeRefuseEmptyForms(t *testing.T) {
	h := oauthBoot(t, func(context.Context) bool { return true })
	for _, p := range []string{"/oauth/token", "/oauth/revoke"} {
		req := httptest.NewRequest("POST", p, strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if p == "/oauth/token" && rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401 (no client_id)", p, rec.Code)
		}
		if p == "/oauth/revoke" && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400 (no token)", p, rec.Code)
		}
	}
	// A token request with a client id but no grant fields is invalid_request.
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader("client_id=00000000-0000-4000-8000-000000000001"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
		t.Errorf("no grant type: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPOAuthRetentionRegistered(t *testing.T) {
	var rec recordingAdder
	(&Server{}).addMCPOAuthRetention(&rec)
	if len(rec.names) != 1 || rec.names[0] != "mcp sign-in" {
		t.Fatalf("purges = %v", rec.names)
	}
	if n, err := rec.fns[0](context.Background()); n != 0 || err != nil {
		t.Fatalf("purge without a store = %d, %v", n, err)
	}
}

func TestMCPOAuthAllow(t *testing.T) {
	ctx := context.Background()
	if err := mcpOAuthAllow(ctx, mcpoauth.Person{UserID: uuid.New(), Role: "editor"}); err != nil {
		t.Fatalf("editor refused: %v", err)
	}
	if err := mcpOAuthAllow(ctx, mcpoauth.Person{UserID: uuid.New(), Role: ""}); !errors.Is(err, mcpoauth.ErrNotAllowed) {
		t.Fatalf("a person without a live role: %v", err)
	}
}

func TestMCPSignInURL(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	prefix := s.adminPathValue()
	got := s.mcpSignInURL("abc_-")
	want := prefix + "/login?next=" + url.QueryEscape(prefix+"/oauth/consent?req=abc_-")
	if got != want {
		t.Fatalf("mcpSignInURL = %q, want %q", got, want)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	next := u.Query().Get("next")
	if next != prefix+"/oauth/consent?req=abc_-" || admin.SafeNextFor(prefix, next) != next {
		t.Errorf("next %q is not accepted by the sign-in page", next)
	}
}
