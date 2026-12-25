package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

const kumoSettingsSchema = `{"type":"object","properties":{
	"accent":{"type":"string","pattern":"^#[0-9a-fA-F]{6}$","default":"#115511"},
	"show_search":{"type":"boolean","default":true}}}`

// fakeThemeMgr validates with the same calls the package manager makes.
type fakeThemeMgr struct {
	rows    []packages.Row
	active  string
	schemas map[string]string
	stored  map[string]jsontext.Value
	saves   int
}

func themeRow(name, version, schema string) packages.Row {
	manifest := `{"name":"` + name + `"}`
	if schema != "" {
		manifest = `{"name":"` + name + `","settings_schema":` + schema + `}`
	}
	return packages.Row{Kind: packages.KindTheme, Name: name, Version: version, Manifest: jsontext.Value(manifest)}
}

func newFakeThemeMgr() *fakeThemeMgr {
	return &fakeThemeMgr{
		rows:    []packages.Row{themeRow("kumo", "1.2.0", kumoSettingsSchema), themeRow("plain", "0.1.0", "")},
		active:  "kumo",
		schemas: map[string]string{"kumo": kumoSettingsSchema},
		stored:  map[string]jsontext.Value{},
	}
}

func (f *fakeThemeMgr) Rows(context.Context) ([]packages.Row, error) { return f.rows, nil }
func (f *fakeThemeMgr) ActiveTheme() string                          { return f.active }

func (f *fakeThemeMgr) ThemeSettingsSchema(_ context.Context, name string) (jsontext.Value, error) {
	if name == packages.DefaultTheme {
		return nil, nil
	}
	for _, r := range f.rows {
		if r.Name == name {
			return jsontext.Value(f.schemas[name]), nil
		}
	}
	return nil, packages.ErrNotFound
}

func (f *fakeThemeMgr) ThemeSettings(ctx context.Context, name string) (map[string]any, error) {
	schema, err := f.ThemeSettingsSchema(ctx, name)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_ = jsonx.Unmarshal(pluginhost.MergeDefaults(schema, f.stored[name]), &out, jsonx.StoredLoose)
	return out, nil
}

func (f *fakeThemeMgr) SaveThemeSettings(ctx context.Context, name string, values map[string]any) ([]pluginhost.FieldError, error) {
	schema, _ := f.ThemeSettingsSchema(ctx, name)
	body, err := jsonx.Marshal(values)
	if err != nil {
		return nil, err
	}
	compiled, err := pluginhost.CompileSchema(schema)
	if err != nil {
		return nil, err
	}
	if fields := pluginhost.Validate(compiled, body); len(fields) > 0 {
		return fields, nil
	}
	f.stored[name] = body
	f.saves++
	return nil, nil
}

// themeRouter mounts the theme routes behind the server's key-or-session auth.
// A nil mgr models a server without a package manager.
func themeRouter(role string, mgr *fakeThemeMgr, keys map[string]*auth.APIKey, events *[]admin.AuditEvent) http.Handler {
	mux := http.NewServeMux()
	r := httpx.NewGroup(mux, "/api/v1", middleware.AuthOrAPIKey(seoKeyValidator{keys}, nil, injectRole(role)))
	mountThemeSettings(r, &themeSettingsHandlers{
		mgr: func() themeManager {
			if mgr == nil {
				return nil
			}
			return mgr
		},
		logger:     quietLogger(),
		invalidate: func(context.Context) {},
		audit: func(req *http.Request, action, target string, detail map[string]any) {
			if e, ok := restSettingsAuditEvent(req, action, target, detail); ok && events != nil {
				*events = append(*events, e)
			}
		},
	})
	return mux
}

func doTheme(h http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeThemeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out, jsonx.Stored); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return out
}

func themeValues(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	v, _ := decodeThemeBody(t, rec)["values"].(map[string]any)
	if v == nil {
		t.Fatalf("no values in %q", rec.Body.String())
	}
	return v
}

func TestThemeSettingsREST_GetPut(t *testing.T) {
	mgr := newFakeThemeMgr()
	var events []admin.AuditEvent
	key := seoKey("deploy", auth.ScopeWriteThemes)
	h := themeRouter("", mgr, map[string]*auth.APIKey{"k": key}, &events)
	const path = "/api/v1/themes/kumo/settings"

	rec := doTheme(h, "GET", path, "k", "")
	if rec.Code != 200 {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if v := themeValues(t, rec); v["accent"] != "#115511" || v["show_search"] != true {
		t.Fatalf("defaults = %v", v)
	}

	rec = doTheme(h, "PUT", path, "k", `{"values":{"accent":"#cc3333"}}`)
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if v := themeValues(t, rec); v["accent"] != "#cc3333" || v["show_search"] != true {
		t.Fatalf("saved values = %v", v)
	}
	var stored map[string]any
	if err := jsonx.Unmarshal(mgr.stored["kumo"], &stored, jsonx.Stored); err != nil || len(stored) != 2 {
		t.Fatalf("stored = %s (%v)", mgr.stored["kumo"], err)
	}

	if len(events) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(events))
	}
	e := events[0]
	changed, _ := e.Detail["changed"].([]string)
	if e.Action != admin.AuditSettingsUpdated || e.Target != "theme:kumo" || strings.Join(changed, ",") != "accent" || e.Detail["via"] != "api" {
		t.Fatalf("audit row = %+v", e)
	}
	if e.ActorKind != audit.KindAPIKey || e.KeyID != key.ID.String() {
		t.Fatalf("actor = %q key %q", e.ActorKind, e.KeyID)
	}
	if raw, err := jsonx.Marshal(e.Detail); err != nil || strings.Contains(string(raw), "cc3333") {
		t.Fatalf("a value reached the audit detail %s (%v)", raw, err)
	}

	saves := mgr.saves
	rec = doTheme(h, "PUT", path, "k", `{"values":{"accent":"red"}}`)
	if rec.Code != 422 {
		t.Fatalf("invalid put: %d %s", rec.Code, rec.Body)
	}
	body := decodeThemeBody(t, rec)
	fields, _ := body["fields"].(map[string]any)
	if body["error"] != "invalid settings" || len(fields["accent"].([]any)) == 0 {
		t.Fatalf("422 body = %v", body)
	}
	if mgr.saves != saves || len(events) != 1 {
		t.Fatalf("an invalid put saved or audited (saves %d, rows %d)", mgr.saves, len(events))
	}

	for _, bad := range []string{`{}`, `{"values":[]}`, `{"values":null}`, `nope`} {
		if rec := doTheme(h, "PUT", path, "k", bad); rec.Code != 400 || !strings.Contains(rec.Body.String(), "invalid request body") {
			t.Errorf("put %s: %d %s", bad, rec.Code, rec.Body)
		}
	}

	for _, method := range []string{"GET", "PUT"} {
		rec := doTheme(h, method, "/api/v1/themes/ghost/settings", "k", `{"values":{}}`)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "theme not found") {
			t.Errorf("%s unknown: %d %s", method, rec.Code, rec.Body)
		}
		for _, name := range []string{"default", "plain"} {
			rec = doTheme(h, method, "/api/v1/themes/"+name+"/settings", "k", `{"values":{}}`)
			if rec.Code != 404 || !strings.Contains(rec.Body.String(), "theme has no settings") {
				t.Errorf("%s %s: %d %s", method, name, rec.Code, rec.Body)
			}
		}
	}
}

func TestThemesREST_List(t *testing.T) {
	h := themeRouter("", newFakeThemeMgr(), map[string]*auth.APIKey{"k": seoKey("k", auth.ScopeWriteThemes)}, nil)
	rec := doTheme(h, "GET", "/api/v1/themes/", "k", "")
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	themes, _ := decodeThemeBody(t, rec)["themes"].([]any)
	if len(themes) != 3 {
		t.Fatalf("themes = %v", themes)
	}
	row := func(i int) map[string]any { return themes[i].(map[string]any) }
	if row(0)["name"] != "default" || row(0)["builtin"] != true || row(0)["active"] != false || row(0)["has_settings"] != false {
		t.Errorf("default row = %v", row(0))
	}
	if row(1)["name"] != "kumo" || row(1)["version"] != "1.2.0" || row(1)["active"] != true || row(1)["has_settings"] != true {
		t.Errorf("kumo row = %v", row(1))
	}
	if row(2)["name"] != "plain" || row(2)["active"] != false || row(2)["has_settings"] != false {
		t.Errorf("plain row = %v", row(2))
	}
}

func TestThemesREST_NoManager(t *testing.T) {
	h := themeRouter("", nil, map[string]*auth.APIKey{"k": seoKey("k", auth.ScopeWriteThemes)}, nil)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/themes/"},
		{"GET", "/api/v1/themes/kumo/settings"},
		{"PUT", "/api/v1/themes/kumo/settings"},
	} {
		rec := doTheme(h, c.method, c.path, "k", `{"values":{}}`)
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), "theme packages are not available") {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestThemesREST_KeyMatrix(t *testing.T) {
	editorKey := func(name string, scope auth.APIKeyScope) *auth.APIKey {
		k := seoKey(name, scope)
		k.CreatorRole = "editor"
		return k
	}
	keys := map[string]*auth.APIKey{
		"wt":    seoKey("wt", auth.ScopeWriteThemes),
		"all":   seoKey("all", auth.ScopeAll),
		"ws":    seoKey("ws", auth.ScopeWriteSettings),
		"went":  seoKey("went", auth.ScopeWriteEntities),
		"rent":  seoKey("rent", auth.ScopeReadEntities),
		"wtEd":  editorKey("wtEd", auth.ScopeWriteThemes),
		"allEd": editorKey("allEd", auth.ScopeAll),
	}
	routes := []struct{ method, path, body string }{
		{"GET", "/api/v1/themes/", ""},
		{"GET", "/api/v1/themes/kumo/settings", ""},
		{"PUT", "/api/v1/themes/kumo/settings", `{"values":{"show_search":false}}`},
	}
	for _, c := range []struct {
		name, role, key string
		want            int
	}{
		{"owner key write:themes", "", "wt", 200},
		{"owner key *", "", "all", 200},
		{"owner key write:settings", "", "ws", 403},
		{"owner key write:entities", "", "went", 403},
		{"read:entities", "", "rent", 403},
		{"editor key write:themes", "", "wtEd", 403},
		{"editor key *", "", "allEd", 403},
		{"editor session", "editor", "", 403},
		{"owner session", "owner", "", 200},
	} {
		h := themeRouter(c.role, newFakeThemeMgr(), keys, nil)
		for _, rt := range routes {
			if rec := doTheme(h, rt.method, rt.path, c.key, rt.body); rec.Code != c.want {
				t.Errorf("%s: %s %s = %d, want %d (%s)", c.name, rt.method, rt.path, rec.Code, c.want, rec.Body)
			}
		}
	}
}

// requiredSettingsSchema has an optional enum without a default and a required
// accent without one.
const requiredSettingsSchema = `{"type":"object","required":["accent"],"properties":{
	"accent":{"type":"string","pattern":"^#[0-9a-fA-F]{6}$"},
	"layout":{"type":"string","enum":["wide","narrow"]}}}`

func TestThemeSettingsREST_NullRemoves(t *testing.T) {
	mgr := newFakeThemeMgr()
	mgr.schemas["kumo"] = requiredSettingsSchema
	var events []admin.AuditEvent
	h := themeRouter("", mgr, map[string]*auth.APIKey{"k": seoKey("deploy", auth.ScopeWriteThemes)}, &events)
	const path = "/api/v1/themes/kumo/settings"

	if rec := doTheme(h, "PUT", path, "k", `{"values":{"accent":"#112233","layout":"wide"}}`); rec.Code != 200 {
		t.Fatalf("seed: %d %s", rec.Code, rec.Body)
	}
	rec := doTheme(h, "PUT", path, "k", `{"values":{"layout":null}}`)
	if rec.Code != 200 {
		t.Fatalf("null layout: %d %s", rec.Code, rec.Body)
	}
	if v := themeValues(t, rec); v["accent"] != "#112233" || v["layout"] != nil {
		t.Fatalf("values after null = %v", v)
	}
	if v := themeValues(t, doTheme(h, "GET", path, "k", "")); v["layout"] != nil {
		t.Fatalf("GET still has layout: %v", v)
	}
	changed, _ := events[len(events)-1].Detail["changed"].([]string)
	if strings.Join(changed, ",") != "layout" {
		t.Fatalf("changed = %v, want [layout]", changed)
	}

	saves, rows := mgr.saves, len(events)
	rec = doTheme(h, "PUT", path, "k", `{"values":{"accent":null}}`)
	body := decodeThemeBody(t, rec)
	if fields, _ := body["fields"].(map[string]any); rec.Code != 422 || len(fields) == 0 {
		t.Fatalf("required removal: %d %s", rec.Code, rec.Body)
	}
	if mgr.saves != saves || len(events) != rows {
		t.Fatalf("a refused removal saved or audited")
	}
	var stored map[string]any
	if err := jsonx.Unmarshal(mgr.stored["kumo"], &stored, jsonx.Stored); err != nil || stored["accent"] != "#112233" {
		t.Fatalf("stored = %s (%v)", mgr.stored["kumo"], err)
	}
}
