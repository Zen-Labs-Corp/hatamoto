package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
)

type activation struct {
	name  string
	force bool
}

type fakeInstaller struct {
	installs                []packages.InstallRequest
	registry                []string // names asked from the registry
	activated               []activation
	installErr, activateErr error
	active                  string
	noRegistry              bool
}

func (f *fakeInstaller) Install(_ context.Context, _ []byte, req packages.InstallRequest) (*packages.Installed, error) {
	f.installs = append(f.installs, req)
	return f.installed()
}

func (f *fakeInstaller) InstallFromRegistry(_ context.Context, kind packages.Kind, name string, req packages.InstallRequest) (*packages.Installed, error) {
	if kind != packages.KindTheme {
		return nil, fmt.Errorf("kind %q", kind)
	}
	f.registry = append(f.registry, name)
	f.installs = append(f.installs, req)
	return f.installed()
}

func (f *fakeInstaller) installed() (*packages.Installed, error) {
	if f.installErr != nil {
		return nil, f.installErr
	}
	return &packages.Installed{Kind: packages.KindTheme, Name: "kumo", Version: "1.3.0"}, nil
}

func (f *fakeInstaller) Activate(_ context.Context, name string, force bool) error {
	f.activated = append(f.activated, activation{name, force})
	return f.activateErr
}

func (f *fakeInstaller) ActiveTheme() string { return f.active }

func (f *fakeInstaller) RegistryConfigured() bool { return !f.noRegistry }

// installRouter mounts the install routes behind the server's key-or-session
// auth. A nil m models a server without a package manager.
func installRouter(role string, m *fakeInstaller, keys map[string]*auth.APIKey) http.Handler {
	mux := http.NewServeMux()
	r := httpx.NewGroup(mux, "/api/v1", middleware.AuthOrAPIKey(seoKeyValidator{keys}, nil, injectRole(role)))
	mountThemeInstall(r, &themeInstallHandlers{
		mgr: func() themeInstaller {
			if m == nil {
				return nil
			}
			return m
		},
		logger:     quietLogger(),
		invalidate: func(context.Context) {},
	})
	return mux
}

func themePackage(t *testing.T) []byte {
	t.Helper()
	raw, err := packages.PackFiles(map[string][]byte{
		packages.ThemeManifest: []byte(`{"name":"kumo","version":"1.3.0"}`),
		"layouts/base.html":    []byte("x"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func pluginPackage(t *testing.T) []byte {
	t.Helper()
	raw, err := packages.PackFiles(map[string][]byte{
		packages.PluginManifest: []byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":[]}`),
		packages.PluginWasm:     []byte("\x00asm\x01\x00\x00\x00"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func ownerKeys() map[string]*auth.APIKey {
	return map[string]*auth.APIKey{"k": seoKey("deploy", auth.ScopeWriteThemes)}
}

func upload(h http.Handler, query, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/v1/themes/upload"+query, bytes.NewReader(body))
	req.Header.Set("X-API-Key", "k")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const octet = "application/octet-stream"

func TestThemeInstallREST_Upload(t *testing.T) {
	m := &fakeInstaller{}
	h := installRouter("", m, ownerKeys())

	rec := upload(h, "", octet, themePackage(t))
	if rec.Code != 201 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"name":"kumo","version":"1.3.0","updated":false,"active":false}` {
		t.Fatalf("body = %s", got)
	}
	if len(m.installs) != 1 || m.installs[0].Source != packages.SourceUpload || m.installs[0].Confirm {
		t.Fatalf("installs = %+v", m.installs)
	}

	if rec := upload(h, "?confirm=true", octet+"; charset=binary", themePackage(t)); rec.Code != 201 || !m.installs[1].Confirm {
		t.Fatalf("confirm: %d %+v", rec.Code, m.installs)
	}
	n := len(m.installs)
	for _, c := range []struct {
		name, query, ct string
		body            []byte
		want            int
	}{
		{"bad confirm", "?confirm=maybe", octet, themePackage(t), 400},
		{"json", "", "application/json", themePackage(t), 415},
		{"no content type", "", "", themePackage(t), 415},
		{"empty", "", octet, nil, 400},
		{"plugin", "", octet, pluginPackage(t), 422},
		{"garbage", "", octet, []byte("not a package"), 422},
	} {
		if rec := upload(h, c.query, c.ct, c.body); rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, rec.Code, rec.Body, c.want)
		}
	}
	if len(m.installs) != n {
		t.Fatalf("Install ran for a refused upload: %+v", m.installs[n:])
	}
	if rec := upload(h, "", octet, pluginPackage(t)); !strings.Contains(rec.Body.String(), "not a theme package") {
		t.Fatalf("plugin body = %s", rec.Body)
	}
}

func TestThemeInstallREST_UploadTooLarge(t *testing.T) {
	m := &fakeInstaller{}
	req := httptest.NewRequest("POST", "/api/v1/themes/upload", strings.NewReader("x"))
	req.ContentLength = packages.DefaultLimits.Archive + 1
	req.Header.Set("X-API-Key", "k")
	req.Header.Set("Content-Type", octet)
	rec := httptest.NewRecorder()
	installRouter("", m, ownerKeys()).ServeHTTP(rec, req)
	if rec.Code != 413 || len(m.installs) != 0 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestThemeInstallREST_Refusals(t *testing.T) {
	need := &packages.ConfirmationRequired{Kind: packages.KindTheme, Name: "kumo", OldVersion: "1.3.0", NewVersion: "1.2.0", Downgrade: true}
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"unsigned", packages.ErrUnsignedNotAllowed, 422},
		{"untrusted", packages.ErrUntrustedKey, 422},
		{"registry off", packages.ErrRegistryOff, 422},
		{"revoked", packages.ErrRevoked, 422},
		{"confirm", need, 409},
		{"other", errors.New("db down"), 500},
	} {
		for _, via := range []string{"upload", "install"} {
			m := &fakeInstaller{installErr: c.err}
			h := installRouter("", m, ownerKeys())
			var rec *httptest.ResponseRecorder
			if via == "upload" {
				rec = upload(h, "", octet, themePackage(t))
			} else {
				rec = doTheme(h, "POST", "/api/v1/themes/install", "k", `{"name":"kumo"}`)
			}
			if rec.Code != c.want {
				t.Errorf("%s via %s: %d %s, want %d", c.name, via, rec.Code, rec.Body, c.want)
				continue
			}
			body := decodeThemeBody(t, rec)
			if s, _ := body["error"].(string); s == "" || strings.Contains(s, "db down") {
				t.Errorf("%s via %s: error = %q", c.name, via, s)
			}
			if c.want == 409 && (body["code"] != "confirmation_required" || body["downgrade"] != true || body["old_version"] != "1.3.0") {
				t.Errorf("409 body = %v", body)
			}
		}
	}
}

func TestThemeInstallREST_Registry(t *testing.T) {
	m := &fakeInstaller{active: "kumo"}
	h := installRouter("", m, ownerKeys())
	rec := doTheme(h, "POST", "/api/v1/themes/install", "k", `{"name":"kumo"}`)
	if rec.Code != 201 || len(m.registry) != 1 || m.registry[0] != "kumo" {
		t.Fatalf("install: %d %s %v", rec.Code, rec.Body, m.registry)
	}
	if body := decodeThemeBody(t, rec); body["active"] != true {
		t.Fatalf("body = %v", body)
	}
	if rec := doTheme(h, "POST", "/api/v1/themes/install?confirm=true", "k", `{"name":"kumo"}`); rec.Code != 201 || !m.installs[1].Confirm {
		t.Fatalf("confirm: %d %+v", rec.Code, m.installs)
	}
	for _, body := range []string{`{"name":"Kumo"}`, `{}`, ``, `{"name":"kumo","url":"https://example.com/x.hmp"}`} {
		if rec := doTheme(h, "POST", "/api/v1/themes/install", "k", body); rec.Code != 400 {
			t.Errorf("body %q: %d %s, want 400", body, rec.Code, rec.Body)
		}
	}
	if len(m.registry) != 2 {
		t.Fatalf("registry asked for a refused request: %v", m.registry)
	}
	m.installErr = fmt.Errorf("%w: kumo", packages.ErrNotListed)
	if rec := doTheme(h, "POST", "/api/v1/themes/install", "k", `{"name":"kumo"}`); rec.Code != 404 {
		t.Fatalf("not listed: %d %s", rec.Code, rec.Body)
	}
}

func TestThemeInstallREST_RegistryOff(t *testing.T) {
	m := &fakeInstaller{noRegistry: true}
	rec := doTheme(installRouter("", m, ownerKeys()), "POST", "/api/v1/themes/install", "k", `{"name":"kumo"}`)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "No registry is set up.") || len(m.registry) != 0 {
		t.Fatalf("registry off: %d %s %v", rec.Code, rec.Body, m.registry)
	}
}

func TestThemeInstallREST_Activate(t *testing.T) {
	m := &fakeInstaller{}
	h := installRouter("", m, ownerKeys())
	rec := doTheme(h, "POST", "/api/v1/themes/kumo/activate", "k", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"active":"kumo"}` || m.activated[0] != (activation{"kumo", false}) {
		t.Fatalf("no body: %d %s %+v", rec.Code, rec.Body, m.activated)
	}
	if rec := doTheme(h, "POST", "/api/v1/themes/kumo/activate", "k", `{"force":true}`); rec.Code != 200 || m.activated[1] != (activation{"kumo", true}) {
		t.Fatalf("force: %d %+v", rec.Code, m.activated)
	}
	if rec := doTheme(h, "POST", "/api/v1/themes/default/activate", "k", ""); rec.Code != 200 || m.activated[2].name != "default" {
		t.Fatalf("default: %d %+v", rec.Code, m.activated)
	}
	n := len(m.activated)
	for _, body := range []string{`{"force":"yes"}`, `{"force":true,"x":1}`, `nope`} {
		if rec := doTheme(h, "POST", "/api/v1/themes/kumo/activate", "k", body); rec.Code != 400 {
			t.Errorf("body %q: %d, want 400", body, rec.Code)
		}
	}
	if len(m.activated) != n {
		t.Fatalf("Activate ran for a bad body")
	}

	m.activateErr = &packages.MissingSectionsError{Missing: []packages.MissingSection{{Type: "hero-split", Uses: 3}}}
	rec = doTheme(h, "POST", "/api/v1/themes/kumo/activate", "k", "")
	body := decodeThemeBody(t, rec)
	missing, _ := body["missing"].([]any)
	if rec.Code != 409 || body["code"] != "missing_sections" || len(missing) != 1 {
		t.Fatalf("missing: %d %s", rec.Code, rec.Body)
	}
	if first, _ := missing[0].(map[string]any); first["type"] != "hero-split" || first["uses"] != float64(3) {
		t.Fatalf("missing[0] = %v", missing[0])
	}
	m.activateErr = packages.ErrNotFound
	if rec := doTheme(h, "POST", "/api/v1/themes/nope/activate", "k", ""); rec.Code != 404 {
		t.Fatalf("not found: %d", rec.Code)
	}
	m.activateErr = packages.ErrRevoked
	if rec := doTheme(h, "POST", "/api/v1/themes/kumo/activate", "k", ""); rec.Code != 422 {
		t.Fatalf("revoked: %d", rec.Code)
	}
}

func TestThemeInstallREST_NoManager(t *testing.T) {
	h := installRouter("", nil, ownerKeys())
	if rec := upload(h, "", octet, themePackage(t)); rec.Code != 503 {
		t.Errorf("upload: %d", rec.Code)
	}
	for _, path := range []string{"/api/v1/themes/install", "/api/v1/themes/kumo/activate"} {
		if rec := doTheme(h, "POST", path, "k", `{"name":"kumo"}`); rec.Code != 503 {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

func TestThemeInstallREST_KeyMatrix(t *testing.T) {
	editorKey := func(name string, scope auth.APIKeyScope) *auth.APIKey {
		k := seoKey(name, scope)
		k.CreatorRole = "editor"
		return k
	}
	keys := map[string]*auth.APIKey{
		"wt":    seoKey("wt", auth.ScopeWriteThemes),
		"all":   seoKey("all", auth.ScopeAll),
		"ws":    seoKey("ws", auth.ScopeWriteSettings),
		"rent":  seoKey("rent", auth.ScopeReadEntities),
		"wtEd":  editorKey("wtEd", auth.ScopeWriteThemes),
		"allEd": editorKey("allEd", auth.ScopeAll),
	}
	pkg := themePackage(t)
	for _, c := range []struct {
		name, role, key string
		want            int
	}{
		{"owner key write:themes", "", "wt", 201},
		{"owner key *", "", "all", 201},
		{"owner key write:settings", "", "ws", 403},
		{"read:entities", "", "rent", 403},
		{"editor key write:themes", "", "wtEd", 403},
		{"editor key *", "", "allEd", 403},
		{"editor session", "editor", "", 403},
	} {
		h := installRouter(c.role, &fakeInstaller{}, keys)
		for _, p := range []struct{ path, body string }{
			{"/api/v1/themes/upload", string(pkg)},
			{"/api/v1/themes/install", `{"name":"kumo"}`},
			{"/api/v1/themes/kumo/activate", ""},
		} {
			want := c.want
			if strings.HasSuffix(p.path, "activate") && want == 201 {
				want = 200
			}
			req := httptest.NewRequest("POST", p.path, strings.NewReader(p.body))
			req.Header.Set("Content-Type", octet)
			if c.key != "" {
				req.Header.Set("X-API-Key", c.key)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("%s: POST %s = %d, want %d (%s)", c.name, p.path, rec.Code, want, rec.Body)
			}
		}
	}
}

func TestRestPackageActor(t *testing.T) {
	var got packages.Actor
	var ok bool
	capture := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, ok = restPackageActor(r) })
	key := seoKey("ci", auth.ScopeWriteThemes)
	h := middleware.AuthOrAPIKey(seoKeyValidator{map[string]*auth.APIKey{"k": key}}, nil, injectRole(""))(capture)
	req := httptest.NewRequest("POST", "/api/v1/themes/upload", nil)
	req.Header.Set("X-API-Key", "k")
	h.ServeHTTP(httptest.NewRecorder(), req)
	want := packages.Actor{ID: *key.CreatedBy, Email: "api-key:ci", Kind: audit.KindAPIKey, KeyID: key.ID.String(), Via: "api"}
	got.IP, got.UserAgent, got.RequestID = "", "", ""
	if !ok || got != want {
		t.Fatalf("key actor = %+v (%v), want %+v", got, ok, want)
	}

	uid := uuid.New()
	req = httptest.NewRequest("POST", "/", nil)
	req = req.WithContext(middleware.ContextWithClaims(req.Context(), &auth.Claims{UserID: uid, Email: "owner@example.com", Role: "owner"}))
	got, ok = restPackageActor(req)
	if !ok || got.Kind != audit.KindUser || got.Email != "owner@example.com" || got.ID != uid || got.KeyID != "" || got.Via != "api" {
		t.Fatalf("session actor = %+v (%v)", got, ok)
	}
	if _, ok := restPackageActor(httptest.NewRequest("POST", "/", nil)); ok {
		t.Fatal("anonymous request has an actor")
	}
}
