package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/database"
)

type fakeValidator struct {
	keys  map[string]*auth.APIKey
	usage atomic.Int32
}

func (f *fakeValidator) ValidateKey(_ context.Context, raw string) (*auth.APIKey, error) {
	if k, ok := f.keys[raw]; ok {
		return k, nil
	}
	return nil, auth.ErrAPIKeyRevoked
}

func (f *fakeValidator) RecordUsage(context.Context, uuid.UUID, string) error {
	f.usage.Add(1)
	return nil
}

type fakeAllower struct{ allow bool }

func (f fakeAllower) Allow(uuid.UUID, int) bool { return f.allow }

type keyHarness struct {
	handler      http.Handler
	reachedKey   atomic.Int32
	reachedFall  atomic.Int32
	gotClaims    *auth.Claims
	gotAuthType  AuthType
	gotKeyInCtx  bool
	superadminDB bool
}

func newKeyHarness(t *testing.T, allow bool, keys map[string]*auth.APIKey) *keyHarness {
	t.Helper()
	h := &keyHarness{}
	fallback := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.reachedFall.Add(1)
			next.ServeHTTP(w, r)
		})
	}
	final := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.reachedKey.Add(1)
		h.gotClaims, _ = GetClaims(r.Context())
		h.gotAuthType = GetAuthType(r.Context())
		_, h.gotKeyInCtx = GetAPIKey(r.Context())
		h.superadminDB = database.IsSuperadmin(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	h.handler = AuthOrAPIKey(&fakeValidator{keys: keys}, fakeAllower{allow}, fallback)(final)
	return h
}

func testKey(scopes ...auth.APIKeyScope) *auth.APIKey {
	creator := uuid.New()
	return &auth.APIKey{ID: uuid.New(), Name: "tool", Scopes: scopes, CreatedBy: &creator, CreatorRole: "editor", IsActive: true, RateLimit: 1000}
}

func do(h http.Handler, method, target, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(""))
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthOrAPIKeyAllowlist(t *testing.T) {
	read, write, all, none := auth.ScopeReadEntities, auth.ScopeWriteEntities, auth.ScopeAll, auth.ScopeReadReports
	keys := map[string]*auth.APIKey{
		"read": testKey(read), "write": testKey(write), "all": testKey(all), "none": testKey(none),
	}
	h := newKeyHarness(t, true, keys)

	const id = "6f1b1d52-8b3e-4a52-9c2f-0a1b2c3d4e5f"
	cases := []struct {
		method, path                string
		read, write, all, noneScope bool
	}{
		{"GET", "/api/v1/entities", true, true, true, false},
		{"GET", "/api/v1/entities/" + id, true, true, true, false},
		{"GET", "/api/v1/entities/" + id + "/versions", true, true, true, false},
		{"GET", "/api/v1/entities/" + id + "/versions/3", true, true, true, false},
		{"GET", "/api/v1/render/theme", true, true, true, false},
		{"POST", "/api/v1/render/preview", true, true, true, false},
		{"PUT", "/api/v1/entities/" + id, false, true, true, false},
		{"PATCH", "/api/v1/entities/" + id, false, true, true, false},
		{"POST", "/api/v1/entities/" + id + "/restore/2", false, true, true, false},
		{"POST", "/api/v1/entities", false, true, true, false},
		{"POST", "/api/v1/entities/", false, true, true, false},
		{"PATCH", "/api/v1/entities/" + id + "/status", false, true, true, false},
		{"POST", "/api/v1/linking/suggest/" + id, true, true, true, false},
		{"POST", "/api/v1/linking/insert", false, true, true, false},
	}
	for _, c := range cases {
		for name, want := range map[string]bool{"read": c.read, "write": c.write, "all": c.all, "none": c.noneScope} {
			rec := do(h.handler, c.method, c.path, name)
			wantCode := http.StatusForbidden
			if want {
				wantCode = http.StatusOK
			}
			if rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
	if h.reachedFall.Load() != 0 {
		t.Fatal("key requests must never reach session auth")
	}
}

func TestAuthOrAPIKeySEOSettings(t *testing.T) {
	ownerKey := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":  ownerKey(auth.ScopeReadSEO),
		"write": ownerKey(auth.ScopeWriteSEO),
		"all":   ownerKey(auth.ScopeAll),
		"other": testKey(auth.ScopeWriteEntities),
	})
	cases := []struct {
		method, path string
		want         map[string]bool
	}{
		{"GET", "/api/v1/settings/seo", map[string]bool{"read": true, "write": true, "all": true}},
		{"GET", "/api/v1/settings/seo/", map[string]bool{"read": true, "write": true, "all": true}},
		{"PATCH", "/api/v1/settings/seo", map[string]bool{"write": true, "all": true}},
		{"PATCH", "/api/v1/settings/seo/", map[string]bool{"write": true, "all": true}},
	}
	for _, c := range cases {
		for _, name := range []string{"read", "write", "all", "other"} {
			wantCode := http.StatusForbidden
			if c.want[name] {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, c.method, c.path, name); rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
}

// History is owner-only: an owner-created key needs write:settings (snapshots hold
// settings that the settings routes gate; read:entities is not enough), an editor-created key
// never passes, and only GET on the three shapes is listed.
func TestAuthOrAPIKeyHistory(t *testing.T) {
	ownerKey := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"settings": ownerKey(auth.ScopeWriteSettings),
		"read":     ownerKey(auth.ScopeReadEntities),
		"all":      ownerKey(auth.ScopeAll),
		"menus":    ownerKey(auth.ScopeWriteMenus),
		"editor":   testKey(auth.ScopeReadEntities),
		"editAll":  testKey(auth.ScopeAll),
	})
	allowed := []string{"/api/v1/history", "/api/v1/history/", "/api/v1/history/menu/x", "/api/v1/history/theme_active/site/", "/api/v1/timeline", "/api/v1/timeline/"}
	for _, p := range allowed {
		for name, want := range map[string]bool{"settings": true, "read": false, "all": true, "menus": false, "editor": false, "editAll": false} {
			wantCode := http.StatusForbidden
			if want {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, "GET", p, name); rec.Code != wantCode {
				t.Errorf("GET %s with %s key: got %d want %d", p, name, rec.Code, wantCode)
			}
		}
	}
	for _, c := range [][2]string{
		{"POST", "/api/v1/history"}, {"POST", "/api/v1/timeline"}, {"PUT", "/api/v1/history/menu/x"},
		{"GET", "/api/v1/history/menu/a/b"}, {"GET", "/api/v1/history/menu"}, {"GET", "/api/v1/history/../users"},
		{"GET", "/api/v1/history/menu/../../users"}, {"GET", "/api/v1/timeline/x"},
	} {
		if rec := do(h.handler, c[0], c[1], "all"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with owner * key: got %d want 403", c[0], c[1], rec.Code)
		}
	}
}

func TestAuthOrAPIKeySiteSettings(t *testing.T) {
	ownerKey := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	keys := map[string]*auth.APIKey{
		"ws":    ownerKey(auth.ScopeWriteSettings),
		"all":   ownerKey(auth.ScopeAll),
		"seo":   ownerKey(auth.ScopeWriteSEO),
		"forms": ownerKey(auth.ScopeWriteForms),
		"wsEd":  testKey(auth.ScopeWriteSettings),
		"allEd": testKey(auth.ScopeAll),
		"ent":   testKey(auth.ScopeReadEntities),
	}
	h := newKeyHarness(t, true, keys)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/settings/site"},
		{"GET", "/api/v1/settings/site/"},
		{"PATCH", "/api/v1/settings/site/"},
		{"GET", "/api/v1/settings/site/theme"},
		{"PUT", "/api/v1/settings/site/theme"},
	} {
		for name := range keys {
			wantCode := http.StatusForbidden
			if name == "ws" || name == "all" {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, c.method, c.path, name); rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
}

func TestAuthOrAPIKeyThemes(t *testing.T) {
	ownerKey := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	keys := map[string]*auth.APIKey{
		"wt":    ownerKey(auth.ScopeWriteThemes),
		"all":   ownerKey(auth.ScopeAll),
		"ws":    ownerKey(auth.ScopeWriteSettings),
		"went":  ownerKey(auth.ScopeWriteEntities),
		"ent":   testKey(auth.ScopeReadEntities),
		"wtEd":  testKey(auth.ScopeWriteThemes),
		"allEd": testKey(auth.ScopeAll),
	}
	h := newKeyHarness(t, true, keys)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/themes"},
		{"GET", "/api/v1/themes/"},
		{"GET", "/api/v1/themes/kumo/settings"},
		{"PUT", "/api/v1/themes/kumo/settings"},
		{"GET", "/api/v1/themes/kumo/settings/"},
		{"POST", "/api/v1/themes/upload"},
		{"POST", "/api/v1/themes/install"},
		{"POST", "/api/v1/themes/kumo/activate"},
		{"POST", "/api/v1/themes/default/activate"},
	} {
		for name := range keys {
			wantCode := http.StatusForbidden
			if name == "wt" || name == "all" {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, c.method, c.path, name); rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
	for _, c := range []struct{ method, path string }{
		{"DELETE", "/api/v1/themes/kumo/settings"},
		{"GET", "/api/v1/themes/Kumo/settings"},
		{"GET", "/api/v1/themes/a/b/settings"},
		{"POST", "/api/v1/themes/fetch"},
		{"POST", "/api/v1/themes/kumo/uninstall"},
		{"DELETE", "/api/v1/themes/kumo"},
		{"PUT", "/api/v1/themes/upload"},
		{"POST", "/api/v1/themes/Kumo/activate"},
		{"POST", "/api/v1/themes/a/b/activate"},
		{"GET", "/api/v1/themes/upload"},
	} {
		for _, name := range []string{"wt", "all"} {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s with %s key: got %d want 403", c.method, c.path, name, rec.Code)
			}
		}
	}
}

func TestAuthOrAPIKeyTrackingSiteAccess(t *testing.T) {
	ownerKey := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	keys := map[string]*auth.APIKey{
		"ws":    ownerKey(auth.ScopeWriteSettings),
		"all":   ownerKey(auth.ScopeAll),
		"seo":   ownerKey(auth.ScopeWriteSEO),
		"forms": ownerKey(auth.ScopeWriteForms),
		"ent":   ownerKey(auth.ScopeReadEntities),
		"wsEd":  testKey(auth.ScopeWriteSettings),
		"allEd": testKey(auth.ScopeAll),
	}
	h := newKeyHarness(t, true, keys)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/settings/tracking"},
		{"GET", "/api/v1/settings/tracking/"},
		{"PUT", "/api/v1/settings/tracking"},
		{"PUT", "/api/v1/settings/tracking/"},
		{"GET", "/api/v1/settings/site-access"},
		{"GET", "/api/v1/settings/site-access/"},
		{"PUT", "/api/v1/settings/site-access"},
		{"PUT", "/api/v1/settings/site-access/"},
	} {
		for name := range keys {
			wantCode := http.StatusForbidden
			if name == "ws" || name == "all" {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, c.method, c.path, name); rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
}

func TestAuthOrAPIKeyMedia(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":  testKey(auth.ScopeReadMedia),
		"write": testKey(auth.ScopeWriteMedia),
		"all":   testKey(auth.ScopeAll),
		"other": testKey(auth.ScopeWriteEntities),
	})
	cases := []struct {
		method, path string
		want         map[string]bool
	}{
		{"GET", "/api/v1/media", map[string]bool{"read": true, "write": true, "all": true}},
		{"GET", "/api/v1/media/", map[string]bool{"read": true, "write": true, "all": true}},
		{"POST", "/api/v1/media/upload", map[string]bool{"write": true, "all": true}},
		{"POST", "/api/v1/media/upload/", map[string]bool{"write": true, "all": true}},
	}
	for _, c := range cases {
		for _, name := range []string{"read", "write", "all", "other"} {
			wantCode := http.StatusForbidden
			if c.want[name] {
				wantCode = http.StatusOK
			}
			if rec := do(h.handler, c.method, c.path, name); rec.Code != wantCode {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, wantCode)
			}
		}
	}
}

func TestAuthOrAPIKeyForms(t *testing.T) {
	owner := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":   testKey(auth.ScopeReadForms),
		"all":    testKey(auth.ScopeAll),
		"allOwn": owner(auth.ScopeAll),
		"fw":     owner(auth.ScopeWriteForms),
		"fwEd":   testKey(auth.ScopeWriteForms),
		"other":  testKey(auth.ScopeReadMedia),
		"terms":  owner(auth.ScopeWriteTerms),
	})
	const id = "0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"
	formsRead := map[string]int{"read": 200, "all": 200, "allOwn": 200, "fw": 200, "fwEd": 403, "other": 403, "terms": 403}
	subsRead := map[string]int{"read": 200, "all": 200, "allOwn": 200, "fw": 403, "fwEd": 403, "other": 403, "terms": 403}
	formsWrite := map[string]int{"fw": 200, "allOwn": 200, "read": 403, "all": 403, "fwEd": 403, "other": 403, "terms": 403}
	for _, c := range []struct {
		method, path string
		want         map[string]int
	}{
		{"GET", "/api/v1/forms", formsRead},
		{"GET", "/api/v1/forms/", formsRead},
		{"GET", "/api/v1/forms/" + id, formsRead},
		{"GET", "/api/v1/forms/" + id + "/", formsRead},
		{"GET", "/api/v1/forms/" + id + "/submissions", subsRead},
		{"GET", "/api/v1/forms/" + id + "/submissions/", subsRead},
		{"POST", "/api/v1/forms", formsWrite},
		{"POST", "/api/v1/forms/", formsWrite},
		{"PUT", "/api/v1/forms/" + id, formsWrite},
		{"DELETE", "/api/v1/forms/" + id, formsWrite},
	} {
		for name, want := range c.want {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != want {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, want)
			}
		}
	}
}

func TestAuthOrAPIKeyRedirects(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":  testKey(auth.ScopeReadEntities),
		"entw":  testKey(auth.ScopeWriteEntities),
		"redir": testKey(auth.ScopeWriteRedirects),
		"menus": testKey(auth.ScopeWriteMenus),
		"all":   testKey(auth.ScopeAll),
	})
	const id = "0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"
	readers := map[string]int{"read": 200, "entw": 200, "all": 200, "redir": 200, "menus": 403}
	writers := map[string]int{"redir": 200, "all": 200, "read": 403, "entw": 403, "menus": 403}
	for _, c := range []struct {
		method, path string
		want         map[string]int
	}{
		{"GET", "/api/v1/redirects", readers},
		{"GET", "/api/v1/redirects/", readers},
		{"GET", "/api/v1/redirects/explain", readers},
		{"POST", "/api/v1/redirects/", writers},
		{"PUT", "/api/v1/redirects/" + id, writers},
		{"DELETE", "/api/v1/redirects/" + id, writers},
	} {
		for name, want := range c.want {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != want {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, want)
			}
		}
	}
}

func TestAuthOrAPIKeyMenus(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":  testKey(auth.ScopeReadEntities),
		"entw":  testKey(auth.ScopeWriteEntities),
		"menus": testKey(auth.ScopeWriteMenus),
		"redir": testKey(auth.ScopeWriteRedirects),
		"all":   testKey(auth.ScopeAll),
	})
	const id = "0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"
	const base = "/api/v1/menus/"
	readers := map[string]int{"read": 200, "entw": 200, "menus": 200, "all": 200, "redir": 403}
	writers := map[string]int{"menus": 200, "all": 200, "read": 403, "entw": 403, "redir": 403}
	for _, c := range []struct {
		method, path string
		want         map[string]int
	}{
		{"GET", "/api/v1/menus", readers},
		{"GET", base, readers},
		{"GET", base + id, readers},
		{"POST", base, writers},
		{"POST", "/api/v1/menus", writers},
		{"PUT", base + id, writers},
		{"DELETE", base + id, writers},
		{"POST", base + id + "/items", writers},
		{"PUT", base + id + "/items", writers},
		{"PUT", base + id + "/items/" + id, writers},
		{"DELETE", base + id + "/items/" + id, writers},
		{"POST", base + id + "/items/reorder", writers},
	} {
		for name, want := range c.want {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != want {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, want)
			}
		}
	}
}

func TestAuthOrAPIKeyTermsSchemas(t *testing.T) {
	owner := func(scope auth.APIKeyScope) *auth.APIKey {
		k := testKey(scope)
		k.CreatorRole = "owner"
		return k
	}
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read":    owner(auth.ScopeReadEntities),
		"readEd":  testKey(auth.ScopeReadEntities),
		"terms":   owner(auth.ScopeWriteTerms),
		"termsEd": testKey(auth.ScopeWriteTerms),
		"allEd":   testKey(auth.ScopeAll),
		"menus":   owner(auth.ScopeWriteMenus),
	})
	const id = "0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"
	termsRead := map[string]int{"read": 200, "readEd": 200, "terms": 200, "allEd": 200, "termsEd": 403, "menus": 403}
	termsWrite := map[string]int{"terms": 200, "read": 403, "readEd": 403, "termsEd": 403, "allEd": 403, "menus": 403}
	schemasRead := map[string]int{"read": 200, "readEd": 200, "allEd": 200, "menus": 403}
	for _, c := range []struct {
		method, path string
		want         map[string]int
	}{
		{"GET", "/api/v1/terms", termsRead},
		{"GET", "/api/v1/terms/", termsRead},
		{"POST", "/api/v1/terms/", termsWrite},
		{"PUT", "/api/v1/terms/" + id, termsWrite},
		{"DELETE", "/api/v1/terms/" + id, termsWrite},
		{"GET", "/api/v1/schemas", schemasRead},
		{"GET", "/api/v1/schemas/" + id, schemasRead},
	} {
		for name, want := range c.want {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != want {
				t.Errorf("%s %s with %s key: got %d want %d", c.method, c.path, name, rec.Code, want)
			}
		}
	}
}

func TestAuthOrAPIKeyFormsRejectsNonUUID(t *testing.T) {
	fw := testKey(auth.ScopeWriteForms)
	fw.CreatorRole = "owner"
	h := newKeyHarness(t, true, map[string]*auth.APIKey{
		"read": testKey(auth.ScopeReadForms),
		"all":  testKey(auth.ScopeAll),
		"fw":   fw,
	})
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/forms/export"},
		{"GET", "/api/v1/forms/not-a-uuid/submissions"},
		{"GET", "/api/v1/forms/x"},
		{"GET", "/api/v1/forms/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d9/submissions"},
		{"PUT", "/api/v1/forms/x"},
		{"DELETE", "/api/v1/forms/export"},
	} {
		for _, name := range []string{"read", "all", "fw"} {
			if rec := do(h.handler, c.method, c.path, name); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s with %s key: got %d want 403", c.method, c.path, name, rec.Code)
			}
		}
	}
}

func TestDeniedRoutes(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"all": testKey(auth.ScopeAll)})
	const u = "0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"
	denied := []struct{ method, path string }{
		{"GET", "/api/v1/users"},
		{"GET", "/api/v1/settings"},
		{"PUT", "/api/v1/settings"},
		{"GET", "/api/v1/api-keys"},
		{"POST", "/api/v1/api-keys"},
		{"GET", "/api/v1/plugins"},
		{"POST", "/api/v1/media"},
		{"GET", "/api/v1/media/abc"},
		{"PUT", "/api/v1/media/abc"},
		{"DELETE", "/api/v1/media/abc"},
		// menus: UUID ids only
		{"GET", "/api/v1/menus/x"},
		{"PUT", "/api/v1/menus/x"},
		{"DELETE", "/api/v1/menus/x"},
		{"PATCH", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"PUT", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/items/reorder"},
		{"DELETE", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/items"},
		{"GET", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/items"},
		{"PUT", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/items/x"},
		{"POST", "/api/v1/menus/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/items/reorder/extra"},
		{"GET", "/api/v1/menus/../users"},
		// history: GET only, kind/id shape fixed
		{"DELETE", "/api/v1/history/menu/x"},
		{"GET", "/api/v1/history/menu/a/b"},
		{"GET", "/api/v1/history/menu"},
		{"GET", "/api/v1/history/Menu/x"},
		{"GET", "/api/v1/history/../users"},
		{"GET", "/api/v1/history/menu/../../users"},
		{"GET", "/api/v1/timeline/x"},
		{"PUT", "/api/v1/timeline"},
		{"GET", "/api/v1/menus/x%2Fy"},
		// redirects: list/explain/create/update/delete only, UUID ids
		{"GET", "/api/v1/redirects/x"},
		{"PUT", "/api/v1/redirects/x"},
		{"DELETE", "/api/v1/redirects/x"},
		{"PATCH", "/api/v1/redirects/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"GET", "/api/v1/redirects/explain/extra"},
		{"POST", "/api/v1/redirects/import"},
		{"GET", "/api/v1/redirects/../users"},
		// terms and schemas: UUID ids only, schema writes closed
		{"GET", "/api/v1/terms/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"PUT", "/api/v1/terms/x"},
		{"DELETE", "/api/v1/terms/x"},
		{"PATCH", "/api/v1/terms/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"PUT", "/api/v1/terms/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/extra"},
		{"GET", "/api/v1/terms/../users"},
		{"GET", "/api/v1/schemas/x"},
		{"POST", "/api/v1/schemas"},
		{"PUT", "/api/v1/schemas/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"PATCH", "/api/v1/schemas/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"DELETE", "/api/v1/schemas/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90"},
		{"POST", "/api/v1/schemas/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/impact"},
		// entity terms stay closed to keys
		{"GET", "/api/v1/entities/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/terms"},
		{"PUT", "/api/v1/entities/0b6f6a52-6c1e-4d3b-9a43-2f1f5e7c8d90/terms"},
		{"DELETE", "/api/v1/entities/x"},
		{"GET", "/api/v1/entities/x/../users"},
		{"GET", "/api/v1/entities/x/%2e%2e/users"},
		{"GET", "/api/v1/entities/x%2Fusers"},
		{"GET", "/api/v1/entities//x"},
		{"GET", "/api/v1/entities/x/other"},
		{"POST", "/api/v1/entities/x/restore"},
		{"POST", "/api/v1/entities/x/status"},
		{"PUT", "/api/v1/entities/x/status"},
		{"POST", "/api/v1/entities/validate/extra"},
		{"HEAD", "/api/v1/entities"},
		{"GET", "/api/v1/renderx/theme"},
		{"GET", "/prefix/api/v1/entities"},
		// linking: only suggest + insert are key-reachable
		{"GET", "/api/v1/linking/suggest/x"},
		{"POST", "/api/v1/linking/suggest"},
		{"POST", "/api/v1/linking/suggest/x/extra"},
		{"GET", "/api/v1/linking/insert"},
		{"POST", "/api/v1/linking/insert/x"},
		{"GET", "/api/v1/linking/rules"},
		{"POST", "/api/v1/linking/rules"},
		{"DELETE", "/api/v1/linking/rules/all"},
		{"GET", "/api/v1/linking/equity"},
		// settings/seo: GET and PATCH only, exact path
		{"PUT", "/api/v1/settings/seo"},
		{"POST", "/api/v1/settings/seo"},
		{"DELETE", "/api/v1/settings/seo"},
		{"GET", "/api/v1/settings/seo/extra"},
		{"PATCH", "/api/v1/settings/seo/extra"},
		{"GET", "/api/v1/settings/seo/../site"},
		{"GET", "/api/v1/settings/seo%2Fx"},
		// settings/site, tracking, site-access: exact paths and listed methods only
		{"PUT", "/api/v1/settings/site"},
		{"POST", "/api/v1/settings/site"},
		{"DELETE", "/api/v1/settings/site"},
		{"POST", "/api/v1/settings/site/theme"},
		{"PATCH", "/api/v1/settings/site/theme"},
		{"DELETE", "/api/v1/settings/site/theme"},
		{"GET", "/api/v1/settings/site/extra"},
		{"GET", "/api/v1/settings/site/theme/x"},
		{"GET", "/api/v1/settings/site/../seo"},
		{"GET", "/api/v1/settings/site%2Ftheme"},
		{"POST", "/api/v1/settings/tracking"},
		{"PATCH", "/api/v1/settings/tracking"},
		{"DELETE", "/api/v1/settings/tracking"},
		{"POST", "/api/v1/settings/site-access"},
		{"PATCH", "/api/v1/settings/site-access"},
		{"DELETE", "/api/v1/settings/site-access"},
		{"POST", "/api/v1/settings/tracking/notice"},
		{"GET", "/api/v1/settings/tracking/tags/ga4"},
		{"GET", "/api/v1/settings/site-access/x"},
		{"GET", "/api/v1/settings/site-access/../tracking"},
		{"GET", "/api/v1/settings/site%2Daccess"},
		// forms: GET list/one/submissions, POST list, PUT/DELETE one; UUID ids; submissions read-only
		{"PUT", "/api/v1/forms"},
		{"DELETE", "/api/v1/forms"},
		{"POST", "/api/v1/forms/x"},
		{"PUT", "/api/v1/forms/x"},
		{"DELETE", "/api/v1/forms/x"},
		{"GET", "/api/v1/forms/x/submissions/y"},
		{"PATCH", "/api/v1/forms/x/submissions/y"},
		{"DELETE", "/api/v1/forms/x/submissions/y"},
		{"POST", "/api/v1/forms/x/submissions/y/email"},
		{"GET", "/api/v1/forms/x/submissions/y/extra"},
		{"POST", "/api/v1/forms/" + u},
		{"PATCH", "/api/v1/forms/" + u},
		{"PUT", "/api/v1/forms/" + u + "/extra"},
		{"GET", "/api/v1/forms/" + u + "/submissions/" + u},
		{"PATCH", "/api/v1/forms/" + u + "/submissions/" + u},
		{"DELETE", "/api/v1/forms/" + u + "/submissions/" + u},
		{"POST", "/api/v1/forms/" + u + "/submissions/" + u + "/email"},
		{"PUT", "/api/v1/forms/" + u + "/submissions"},
		{"DELETE", "/api/v1/forms/" + u + "/submissions"},
		{"GET", "/api/v1/forms/x%2Fy"},
		{"GET", "/api/v1/forms/../users"},
	}
	for _, c := range denied {
		if rec := do(h.handler, c.method, c.path, "all"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d want 403", c.method, c.path, rec.Code)
		}
	}
	if h.reachedKey.Load() != 0 {
		t.Fatal("denied routes reached the handler")
	}
}

func TestRevokedKey401(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{})
	if rec := do(h.handler, "GET", "/api/v1/entities", "gone"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d want 401", rec.Code)
	}
}

func TestNilCreatedBy401(t *testing.T) {
	k := testKey(auth.ScopeAll)
	k.CreatedBy = nil
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"orphan": k})
	if rec := do(h.handler, "GET", "/api/v1/entities", "orphan"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d want 401", rec.Code)
	}
}

func TestNoHeaderFallsThrough(t *testing.T) {
	h := newKeyHarness(t, true, nil)
	do(h.handler, "GET", "/api/v1/users", "")
	if h.reachedFall.Load() != 1 {
		t.Fatal("request without X-API-Key must go to session auth")
	}
}

func TestClaimsNotSuperadminRoleEditor(t *testing.T) {
	k := testKey(auth.ScopeAll)
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": k})
	if rec := do(h.handler, "GET", "/api/v1/entities", "k"); rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	c := h.gotClaims
	if c == nil || c.Role != "editor" || c.IsSuperadmin || c.UserID != *k.CreatedBy {
		t.Fatalf("unexpected claims: %+v", c)
	}
	if h.superadminDB {
		t.Fatal("db context must not be superadmin")
	}
	if h.gotAuthType != AuthTypeAPIKey || !h.gotKeyInCtx {
		t.Fatal("api key and auth type must be in context")
	}
}

func TestRateLimited429(t *testing.T) {
	h := newKeyHarness(t, false, map[string]*auth.APIKey{"k": testKey(auth.ScopeAll)})
	if rec := do(h.handler, "GET", "/api/v1/entities", "k"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("got %d want 429", rec.Code)
	}
}

func TestRateLimited429DryRun(t *testing.T) {
	h := newKeyHarness(t, false, map[string]*auth.APIKey{"k": testKey(auth.ScopeAll)})
	rec := do(h.handler, "PATCH", "/api/v1/entities/6f1b1d52-8b3e-4a52-9c2f-0a1b2c3d4e5f?dry_run=1", "k")
	if rec.Code != http.StatusTooManyRequests || h.reachedKey.Load() != 0 || h.reachedFall.Load() != 0 {
		t.Fatalf("got %d reached key=%d fallback=%d, want 429 and neither", rec.Code, h.reachedKey.Load(), h.reachedFall.Load())
	}
}

func TestHeaderPlusCookieStillKeyPath(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": testKey(auth.ScopeAll)})
	req := httptest.NewRequest("GET", "/api/v1/users", nil)
	req.Header.Set("X-API-Key", "k")
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "session"})
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || h.reachedFall.Load() != 0 {
		t.Fatalf("cookie+key on a non-allowlisted route: code=%d fallback=%d", rec.Code, h.reachedFall.Load())
	}
}

func TestWriteKeyCanCreateAndPublish(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"w": testKey(auth.ScopeWriteEntities)})
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/entities"},
		{"PATCH", "/api/v1/entities/abc/status"},
	} {
		if rec := do(h.handler, c.method, c.path, "w"); rec.Code != http.StatusOK {
			t.Errorf("%s %s: got %d want 200", c.method, c.path, rec.Code)
		}
	}
}

func TestReadKeyCannotCreateOrPublish(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"r": testKey(auth.ScopeReadEntities)})
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/entities"},
		{"PATCH", "/api/v1/entities/abc/status"},
	} {
		if rec := do(h.handler, c.method, c.path, "r"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d want 403", c.method, c.path, rec.Code)
		}
	}
}

func TestStillNoDelete(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"all": testKey(auth.ScopeAll)})
	for _, p := range []string{"/api/v1/entities/abc", "/api/v1/entities/abc/status", "/api/v1/entities"} {
		if rec := do(h.handler, "DELETE", p, "all"); rec.Code != http.StatusForbidden {
			t.Errorf("DELETE %s: got %d want 403", p, rec.Code)
		}
	}
}

func TestAuthOrAPIKeyRejectsCreatorWithoutEditRole(t *testing.T) {
	for _, tc := range []struct {
		role string
		want int
	}{
		{"owner", http.StatusOK},
		{"editor", http.StatusOK},
		{"viewer", http.StatusUnauthorized},
		{"", http.StatusUnauthorized}, // user deleted/missing: ValidateKey leaves the role empty
		{"EDITOR", http.StatusUnauthorized},
	} {
		t.Run("role="+tc.role, func(t *testing.T) {
			k := testKey(auth.ScopeReadEntities)
			k.CreatorRole = tc.role
			h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": k})
			if rec := do(h.handler, "GET", "/api/v1/entities", "k"); rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestAuthOrAPIKeyOwnerOnlyScopeNeedsOwnerCreator(t *testing.T) {
	for _, scope := range []auth.APIKeyScope{auth.ScopeReadSEO, auth.ScopeWriteSEO, auth.ScopeAll} {
		for _, role := range []string{"owner", "editor"} {
			t.Run(string(scope)+"/"+role, func(t *testing.T) {
				k := testKey(scope)
				k.CreatorRole = role
				h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": k})
				for _, method := range []string{"GET", "PATCH"} {
					rec := do(h.handler, method, "/api/v1/settings/seo", "k")
					needWrite := method == "PATCH"
					allowed := role == "owner" && (scope == auth.ScopeAll || scope == auth.ScopeWriteSEO || (!needWrite && scope == auth.ScopeReadSEO))
					if allowed && rec.Code == http.StatusForbidden {
						t.Errorf("%s: owner creator refused (403)", method)
					}
					if !allowed && (rec.Code != http.StatusForbidden || strings.TrimSpace(rec.Body.String()) != `{"error":"forbidden"}`) {
						t.Errorf("%s: got %d %q, want 403 forbidden", method, rec.Code, rec.Body.String())
					}
				}
			})
		}
	}
	for _, scope := range []auth.APIKeyScope{auth.ScopeWriteThemes, auth.ScopeAll} {
		for _, role := range []string{"owner", "editor"} {
			t.Run(string(scope)+"/themes/"+role, func(t *testing.T) {
				k := testKey(scope)
				k.CreatorRole = role
				h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": k})
				rec := do(h.handler, "GET", "/api/v1/themes/", "k")
				act := do(h.handler, "POST", "/api/v1/themes/kumo/activate", "k")
				if role == "owner" {
					if act.Code == http.StatusForbidden {
						t.Errorf("owner creator refused activate (403)")
					}
					if rec.Code == http.StatusForbidden {
						t.Errorf("owner creator refused (403)")
					}
				} else {
					for _, r := range []*httptest.ResponseRecorder{rec, act} {
						if r.Code != http.StatusForbidden || strings.TrimSpace(r.Body.String()) != `{"error":"forbidden"}` {
							t.Errorf("got %d %q, want 403 forbidden", r.Code, r.Body.String())
						}
					}
				}
			})
		}
	}
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": testKey(auth.ScopeAll)})
	if rec := do(h.handler, "GET", "/api/v1/entities", "k"); rec.Code != http.StatusOK {
		t.Errorf("* editor key on entities: got %d want 200", rec.Code)
	}
}

func TestAPIKeyCreatorCanAct(t *testing.T) {
	id := uuid.New()
	for role, want := range map[string]bool{"owner": true, "editor": true, "viewer": false, "": false} {
		if got := authzsubject.CreatorCanAct(context.Background(), &auth.APIKey{CreatedBy: &id, CreatorRole: role}); got != want {
			t.Errorf("role %q: got %v want %v", role, got, want)
		}
	}
}

// Denying only apikey.creator.act must stop an owner-created * key on an
// allow-listed route with the creator check's 401, not the allow-list's 403.
func TestAPIKeyCreatorActDenied(t *testing.T) {
	deny := authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		if a == authz.ActionAPIKeyCreatorAct {
			return false, nil
		}
		return authz.Default().Can(ctx, s, a, o)
	})
	key := testKey(auth.ScopeAll)
	key.CreatorRole = "owner"
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"k": key})
	if rec := do(h.handler, "GET", "/api/v1/entities", "k"); rec.Code != http.StatusOK {
		t.Fatalf("before deny: got %d want 200", rec.Code)
	}
	authztest.Use(t, deny)
	rec := do(h.handler, "GET", "/api/v1/entities", "k")
	if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != `{"error":"invalid api key"}` {
		t.Errorf("got %d %q, want 401 invalid api key", rec.Code, rec.Body.String())
	}
}

// TestKeyRoutesKeepTheirScopes pins the scope each allow-list row needed before
// the rows named authz actions: the built-in authorizer must admit a key with
// exactly that scope and refuse one without scopes.
func TestKeyRoutesKeepTheirScopes(t *testing.T) {
	wantScope := map[string]auth.APIKeyScope{
		"GET ^/api/v1/entities/?$":                                     auth.ScopeReadEntities,
		"GET ^/api/v1/entities/[^/]+/?$":                               auth.ScopeReadEntities,
		"GET ^/api/v1/entities/[^/]+/versions(/[^/]+)?/?$":             auth.ScopeReadEntities,
		"GET ^/api/v1/render/theme/?$":                                 auth.ScopeReadEntities,
		"POST ^/api/v1/render/preview/?$":                              auth.ScopeReadEntities,
		"POST ^/api/v1/entities/?$":                                    auth.ScopeWriteEntities,
		"PATCH ^/api/v1/entities/[^/]+/status/?$":                      auth.ScopeWriteEntities,
		"PUT ^/api/v1/entities/[^/]+/?$":                               auth.ScopeWriteEntities,
		"PATCH ^/api/v1/entities/[^/]+/?$":                             auth.ScopeWriteEntities,
		"POST ^/api/v1/entities/[^/]+/restore/[^/]+/?$":                auth.ScopeWriteEntities,
		"POST ^/api/v1/linking/suggest/[^/]+/?$":                       auth.ScopeReadEntities,
		"POST ^/api/v1/linking/insert/?$":                              auth.ScopeWriteEntities,
		"GET ^/api/v1/settings/seo/?$":                                 auth.ScopeReadSEO,
		"PATCH ^/api/v1/settings/seo/?$":                               auth.ScopeWriteSEO,
		"GET ^/api/v1/settings/site/?$":                                auth.ScopeWriteSettings,
		"PATCH ^/api/v1/settings/site/?$":                              auth.ScopeWriteSettings,
		"GET ^/api/v1/settings/site/theme/?$":                          auth.ScopeWriteSettings,
		"PUT ^/api/v1/settings/site/theme/?$":                          auth.ScopeWriteSettings,
		"GET ^/api/v1/settings/tracking/?$":                            auth.ScopeWriteSettings,
		"PUT ^/api/v1/settings/tracking/?$":                            auth.ScopeWriteSettings,
		"GET ^/api/v1/settings/site-access/?$":                         auth.ScopeWriteSettings,
		"PUT ^/api/v1/settings/site-access/?$":                         auth.ScopeWriteSettings,
		"GET ^/api/v1/themes/?$":                                       auth.ScopeWriteThemes,
		"GET ^/api/v1/themes/" + themeName + "/settings/?$":            auth.ScopeWriteThemes,
		"PUT ^/api/v1/themes/" + themeName + "/settings/?$":            auth.ScopeWriteThemes,
		"POST ^/api/v1/themes/upload/?$":                               auth.ScopeWriteThemes,
		"POST ^/api/v1/themes/install/?$":                              auth.ScopeWriteThemes,
		"POST ^/api/v1/themes/" + themeName + "/activate/?$":           auth.ScopeWriteThemes,
		"GET ^/api/v1/media/?$":                                        auth.ScopeReadMedia,
		"POST ^/api/v1/media/upload/?$":                                auth.ScopeWriteMedia,
		"GET ^/api/v1/forms/?$":                                        auth.ScopeReadForms,
		"GET ^/api/v1/forms/" + formID + "/?$":                         auth.ScopeReadForms,
		"GET ^/api/v1/forms/" + formID + "/submissions/?$":             auth.ScopeReadForms,
		"POST ^/api/v1/forms/?$":                                       auth.ScopeWriteForms,
		"PUT ^/api/v1/forms/" + formID + "/?$":                         auth.ScopeWriteForms,
		"DELETE ^/api/v1/forms/" + formID + "/?$":                      auth.ScopeWriteForms,
		"GET ^/api/v1/redirects/?$":                                    auth.ScopeReadEntities,
		"GET ^/api/v1/redirects/explain/?$":                            auth.ScopeReadEntities,
		"POST ^/api/v1/redirects/?$":                                   auth.ScopeWriteRedirects,
		"PUT ^/api/v1/redirects/" + formID + "/?$":                     auth.ScopeWriteRedirects,
		"DELETE ^/api/v1/redirects/" + formID + "/?$":                  auth.ScopeWriteRedirects,
		"GET ^/api/v1/menus/?$":                                        auth.ScopeReadEntities,
		"GET ^/api/v1/menus/" + formID + "/?$":                         auth.ScopeReadEntities,
		"POST ^/api/v1/menus/?$":                                       auth.ScopeWriteMenus,
		"PUT ^/api/v1/menus/" + formID + "/?$":                         auth.ScopeWriteMenus,
		"DELETE ^/api/v1/menus/" + formID + "/?$":                      auth.ScopeWriteMenus,
		"POST ^/api/v1/menus/" + formID + "/items/?$":                  auth.ScopeWriteMenus,
		"PUT ^/api/v1/menus/" + formID + "/items/?$":                   auth.ScopeWriteMenus,
		"PUT ^/api/v1/menus/" + formID + "/items/" + formID + "/?$":    auth.ScopeWriteMenus,
		"DELETE ^/api/v1/menus/" + formID + "/items/" + formID + "/?$": auth.ScopeWriteMenus,
		"POST ^/api/v1/menus/" + formID + "/items/reorder/?$":          auth.ScopeWriteMenus,
		"GET ^/api/v1/terms/?$":                                        auth.ScopeReadEntities,
		"POST ^/api/v1/terms/?$":                                       auth.ScopeWriteTerms,
		"PUT ^/api/v1/terms/" + formID + "/?$":                         auth.ScopeWriteTerms,
		"DELETE ^/api/v1/terms/" + formID + "/?$":                      auth.ScopeWriteTerms,
		"GET ^/api/v1/schemas/?$":                                      auth.ScopeReadEntities,
		"GET ^/api/v1/history/?$":                                      auth.ScopeWriteSettings,
		"GET ^/api/v1/history/[a-z_]+/[^/]+/?$":                        auth.ScopeWriteSettings,
		"GET ^/api/v1/timeline/?$":                                     auth.ScopeWriteSettings,
		"GET ^/api/v1/schemas/" + formID + "/?$":                       auth.ScopeReadEntities,
	}
	if len(keyRoutes) != len(wantScope) {
		t.Fatalf("%d allow-list rows, %d pinned scopes", len(keyRoutes), len(wantScope))
	}
	creator := uuid.New()
	subject := func(scopes ...auth.APIKeyScope) authz.Subject {
		return authzsubject.ForKey(&auth.APIKey{ID: uuid.New(), CreatedBy: &creator, CreatorRole: "owner", Scopes: scopes})
	}
	for _, kr := range keyRoutes {
		id := kr.method + " " + kr.re.String()
		scope, ok := wantScope[id]
		if !ok {
			t.Errorf("row %q has no pinned scope", id)
			continue
		}
		if kr.action == "" {
			t.Errorf("row %q has no action", id)
			continue
		}
		if got, err := authz.Default().Can(context.Background(), subject(scope), kr.action, authz.Object{}); err != nil || !got {
			t.Errorf("row %q: key with %s denied (%v)", id, scope, err)
		}
		if got, err := authz.Default().Can(context.Background(), subject(), kr.action, authz.Object{}); err != nil || got {
			t.Errorf("row %q: key without scopes allowed (%v)", id, err)
		}
	}
}

func TestKeyRoutesDenyAll(t *testing.T) {
	// The creator check passes; the route's own action is what is denied.
	authztest.Use(t, authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		return a == authz.ActionAPIKeyCreatorAct, nil
	}))
	owner := testKey(auth.ScopeAll)
	owner.CreatorRole = "owner"
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"owner": owner})
	if rec := do(h.handler, "GET", "/api/v1/entities", "owner"); rec.Code != http.StatusForbidden {
		t.Fatalf("owner * key under deny-all: got %d want 403", rec.Code)
	}
	if h.reachedKey.Load() != 0 {
		t.Fatal("denied request reached the handler")
	}
}

// An editor-created "*" key must not reach owner-only data: the SEO settings
// scopes need an owner creator, and users are not on the allow-list at all.
func TestEditorCreatedAllKeyIsRefused(t *testing.T) {
	h := newKeyHarness(t, true, map[string]*auth.APIKey{"all": testKey(auth.ScopeAll)})
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/settings/seo"},
		{"PATCH", "/api/v1/settings/seo"},
		{"GET", "/api/v1/users"},
	} {
		if rec := do(h.handler, c.method, c.path, "all"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d want 403", c.method, c.path, rec.Code)
		}
	}
	if h.reachedKey.Load() != 0 {
		t.Fatal("refused request reached the handler")
	}
	if rec := do(h.handler, "GET", "/api/v1/entities", "all"); rec.Code != http.StatusOK {
		t.Errorf("editor-created * key on entities: got %d want 200", rec.Code)
	}
}

// TestKeyRoutePatternsCompile checks every allow-list pattern is valid: they
// compile on first use, so a typo would otherwise surface in a request.
func TestKeyRoutePatternsCompile(t *testing.T) {
	for _, kr := range keyRoutes {
		if _, err := regexp.Compile(kr.re.String()); err != nil {
			t.Errorf("%s %s: %v", kr.method, kr.re, err)
		}
	}
}
