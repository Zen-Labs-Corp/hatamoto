package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/testutil"
)

// faviconSiteStore adds the favicon to the shared fake, which predates it.
type faviconSiteStore struct {
	fakeSiteStore
	updates int
	domain  string // last custom_domain and notification_email stored
	email   string
}

func (f *faviconSiteStore) Update(ctx context.Context, in siteconfig.UpdateInput) (*siteconfig.Config, error) {
	f.updates++
	if in.CustomDomain != nil {
		f.domain = *in.CustomDomain
	}
	if in.NotificationEmail != nil {
		f.email = *in.NotificationEmail
	}
	if in.FaviconURL != nil {
		f.cfg.FaviconURL = *in.FaviconURL
	}
	return f.fakeSiteStore.Update(ctx, in)
}

// siteKeyRouter mounts the site settings behind the same key-or-session auth
// the server uses; the session fallback injects role (none when "").
func siteKeyRouter(role string, store siteSettingsStore, keys map[string]*auth.APIKey, audit func(*http.Request, string, string, map[string]any)) http.Handler {
	mux := http.NewServeMux()
	r := httpx.NewGroup(mux, "/api/v1", middleware.AuthOrAPIKey(seoKeyValidator{keys}, nil, injectRole(role)))
	mountSiteSettings(r, &siteSettingsHandlers{
		store:      store,
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		invalidate: func(context.Context) {},
		audit:      audit,
	})
	return mux
}

func doSiteKey(h http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSiteSettings_KeyAccessMatrix(t *testing.T) {
	editorKey := func(name string, scopes ...auth.APIKeyScope) *auth.APIKey {
		k := seoKey(name, scopes...)
		k.CreatorRole = "editor"
		return k
	}
	keys := map[string]*auth.APIKey{
		"ws":    seoKey("ws", auth.ScopeWriteSettings),
		"all":   seoKey("all", auth.ScopeAll),
		"wsEd":  editorKey("wsEd", auth.ScopeWriteSettings),
		"allEd": editorKey("allEd", auth.ScopeAll),
		"wseo":  seoKey("wseo", auth.ScopeWriteSEO),
		"rseo":  seoKey("rseo", auth.ScopeReadSEO),
		"rent":  seoKey("rent", auth.ScopeReadEntities),
		"forms": seoKey("forms", auth.ScopeWriteForms),
		"terms": seoKey("terms", auth.ScopeWriteTerms),
	}
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/settings/site/", ""},
		{http.MethodPatch, "/api/v1/settings/site/", `{"favicon_url":"/media/favicon.png"}`},
		{http.MethodGet, "/api/v1/settings/site/theme", ""},
		{http.MethodPut, "/api/v1/settings/site/theme", `{"colors":{"primary":"#123456"}}`},
	}
	cases := []struct {
		name, role, key string
		want            int
	}{
		{"owner key ws", "", "ws", 200},
		{"owner key *", "", "all", 200},
		{"editor key ws", "", "wsEd", 403},
		{"editor key *", "", "allEd", 403},
		{"write:seo", "", "wseo", 403},
		{"read:seo", "", "rseo", 403},
		{"read:entities", "", "rent", 403},
		{"write:forms", "", "forms", 403},
		{"write:terms", "", "terms", 403},
		{"session owner", "owner", "", 200},
		{"session editor", "editor", "", 403},
		{"anonymous", "", "", 401},
	}
	for _, c := range cases {
		for _, rt := range routes {
			store := &faviconSiteStore{}
			rec := doSiteKey(siteKeyRouter(c.role, store, keys, nil), rt.method, rt.path, c.key, rt.body)
			testutil.Equal(t, c.want, rec.Code, c.name+" "+rt.method+" "+rt.path)
			if c.want != 200 {
				testutil.Equal(t, 0, store.updates, c.name+": nothing written")
				if c.want == 403 && !strings.Contains(rec.Body.String(), `"error":"forbidden"`) {
					t.Errorf("%s %s %s: body %s", c.name, rt.method, rt.path, rec.Body)
				}
			}
		}
	}
}

func TestSiteSettings_KeyPatchesFavicon(t *testing.T) {
	keys := map[string]*auth.APIKey{"ws": seoKey("ws", auth.ScopeWriteSettings)}
	store := &faviconSiteStore{}
	h := siteKeyRouter("", store, keys, nil)

	rec := doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "ws", `{"favicon_url":"/media/favicon.png"}`)
	testutil.Equal(t, http.StatusOK, rec.Code)
	if !strings.Contains(rec.Body.String(), `"favicon_url":"/media/favicon.png"`) {
		t.Fatalf("PATCH body: %s", rec.Body)
	}
	rec = doSiteKey(h, http.MethodGet, "/api/v1/settings/site/", "ws", "")
	testutil.Equal(t, http.StatusOK, rec.Code)
	if !strings.Contains(rec.Body.String(), `"favicon_url":"/media/favicon.png"`) {
		t.Fatalf("GET body: %s", rec.Body)
	}
}

func TestRestSettingsAuditEventKey(t *testing.T) {
	creator := uuid.New()
	key := seoKey("ci", auth.ScopeWriteSettings)
	key.CreatedBy = &creator
	var got admin.AuditEvent
	var ok bool
	h := middleware.AuthOrAPIKey(seoKeyValidator{map[string]*auth.APIKey{"k": key}}, nil, injectRole(""))(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, ok = restSettingsAuditEvent(r, admin.AuditSettingsUpdated, "site", map[string]any{})
		}))
	doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "k", "")
	if !ok {
		t.Fatal("no event for a key request")
	}
	testutil.Equal(t, "api_key", got.ActorKind)
	testutil.Equal(t, key.ID.String(), got.KeyID)
	testutil.Equal(t, "api-key:ci", got.Actor)
	testutil.Equal(t, creator.String(), got.ActorID)
	testutil.Equal(t, "api", got.Detail["via"])
}

func TestRestSettingsAuditEventSession(t *testing.T) {
	uid := uuid.New()
	req := httptest.NewRequest(http.MethodPatch, "/x", nil)
	req = req.WithContext(middleware.ContextWithClaims(req.Context(), &auth.Claims{UserID: uid, Role: "owner", Email: "owner@example.com"}))
	got, ok := restSettingsAuditEvent(req, admin.AuditSettingsUpdated, "site", map[string]any{})
	if !ok {
		t.Fatal("no event for a session request")
	}
	testutil.Equal(t, "", got.ActorKind)
	testutil.Equal(t, "", got.KeyID)
	testutil.Equal(t, "owner@example.com", got.Actor)
	testutil.Equal(t, uid.String(), got.ActorID)
}

func TestSiteSettings_PatchRejectsBadDomainAndEmail(t *testing.T) {
	keys := map[string]*auth.APIKey{"ws": seoKey("ws", auth.ScopeWriteSettings)}
	store := &faviconSiteStore{}
	h := siteKeyRouter("", store, keys, nil)
	for name, body := range map[string]string{
		"email line break":  `{"notification_email":"a@b.c\r\nBcc: x@y.z"}`,
		"email no at":       `{"notification_email":"nobody"}`,
		"email comma list":  `{"notification_email":"a@example.com,b@example.com"}`,
		"domain with path":  `{"custom_domain":"example.com/x"}`,
		"domain with tag":   `{"custom_domain":"<script>.example.com"}`,
		"domain line break": `{"custom_domain":"exam\nple.com"}`,
	} {
		rec := doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "ws", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400: %s", name, rec.Code, rec.Body)
		}
	}
	testutil.Equal(t, 0, store.updates)
	rec := doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "ws", `{"custom_domain":"www.example.com","notification_email":"owner@example.com"}`)
	testutil.Equal(t, http.StatusOK, rec.Code)
	rec = doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "ws", `{"custom_domain":" www.example.com ","notification_email":" a@example.com "}`)
	testutil.Equal(t, http.StatusOK, rec.Code)
	testutil.Equal(t, "www.example.com", store.domain)
	testutil.Equal(t, "a@example.com", store.email)
	rec = doSiteKey(h, http.MethodPatch, "/api/v1/settings/site/", "ws", `{"custom_domain":"","notification_email":""}`)
	testutil.Equal(t, http.StatusOK, rec.Code)
}
