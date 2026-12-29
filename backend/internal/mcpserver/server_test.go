package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/taxonomy"
)

// fakeKeys validates the bearer "good"; role is the creator's role.
type fakeKeys struct {
	scopes []hmauth.APIKeyScope
	role   string
}

var fakeKeyID, fakeOwner = uuid.New(), uuid.New()

func (f fakeKeys) ValidateKey(_ context.Context, plain string) (*hmauth.APIKey, error) {
	if plain != "good" {
		return nil, hmauth.ErrAPIKeyNotFound
	}
	owner := fakeOwner
	return &hmauth.APIKey{ID: fakeKeyID, Name: "t", Scopes: f.scopes, CreatedBy: &owner, CreatorRole: f.role, IsActive: true}, nil
}
func (fakeKeys) RecordUsage(context.Context, uuid.UUID, string) error { return nil }

type nopAudit struct{}

func (nopAudit) Record(context.Context, AuditEntry) {}

type countLimiter struct {
	n   atomic.Int32
	max int32
}

func (l *countLimiter) Allow(uuid.UUID, int) bool { return l.n.Add(1) <= l.max }

func newTestServer(t *testing.T, scopes []hmauth.APIKeyScope, d Deps) *httptest.Server {
	t.Helper()
	return newTestServerRole(t, "owner", scopes, d)
}

// newTestServerRole is newTestServer with the key's creator holding role.
func newTestServerRole(t *testing.T, role string, scopes []hmauth.APIKeyScope, d Deps) *httptest.Server {
	t.Helper()
	d.Keys = fakeKeys{scopes: scopes, role: role}
	if d.Audit == nil {
		d.Audit = nopAudit{}
	}
	ts := httptest.NewServer(New(d, "test"))
	t.Cleanup(ts.Close)
	return ts
}

const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func post(t *testing.T, url string, hdr map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(initBody))
	req.Header.Set("Authorization", "Bearer good")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// Behind Caddy/nginx on the same machine the connection is loopback but Host
// is the public name; that must work (the SDK's rebinding guard is off).
func TestPublicHostOverLoopback(t *testing.T) {
	ts := newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, Deps{})
	if r := post(t, ts.URL, map[string]string{"Host": "hatamoto.dev"}); r.StatusCode != http.StatusOK {
		t.Fatalf("Host hatamoto.dev over loopback: status %d, want 200", r.StatusCode)
	}
}

func TestOriginValidation(t *testing.T) {
	ts := newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, Deps{
		PublicOrigin: "https://hatamoto.dev", AllowedOrigins: []string{"https://admin.example"}})
	for origin, want := range map[string]int{
		"":                       http.StatusOK, // not a browser
		"https://hatamoto.dev":   http.StatusOK,
		"https://hatamoto.dev/":  http.StatusOK,
		"https://admin.example":  http.StatusOK,
		"https://evil.example":   http.StatusForbidden,
		"http://hatamoto.dev":    http.StatusForbidden,
		"https://hatamoto.dev.x": http.StatusForbidden,
		"null":                   http.StatusForbidden,
	} {
		hdr := map[string]string{"Host": "hatamoto.dev"}
		if origin != "" {
			hdr["Origin"] = origin
		}
		if r := post(t, ts.URL, hdr); r.StatusCode != want {
			t.Errorf("Origin %q: status %d, want %d", origin, r.StatusCode, want)
		}
	}
}

func TestOriginWithoutPublicOriginRefusesBrowsers(t *testing.T) {
	ts := newTestServer(t, nil, Deps{})
	if r := post(t, ts.URL, map[string]string{"Origin": "https://evil.example"}); r.StatusCode != http.StatusForbidden {
		t.Errorf("status %d, want 403", r.StatusCode)
	}
}

// Every HTTP request counts against the key's limit, not only tool calls.
func TestRateLimitPerRequest(t *testing.T) {
	ts := newTestServer(t, nil, Deps{Limiter: &countLimiter{max: 2}})
	var got []int
	for range 3 {
		got = append(got, post(t, ts.URL, nil).StatusCode)
	}
	if got[0] != 200 || got[1] != 200 || got[2] != http.StatusTooManyRequests {
		t.Errorf("statuses %v, want [200 200 429]", got)
	}
}

// write:entities does not grant media, menus, redirects or terms; each of
// those has its own scope. The check runs before any service is touched.
func TestSiteWriteScopesAreSeparate(t *testing.T) {
	tools := map[string]struct {
		scope hmauth.APIKeyScope
		args  map[string]any
	}{
		"media_upload":     {hmauth.ScopeWriteMedia, map[string]any{"filename": "a.png", "data_base64": "AA=="}},
		"terms_create":     {hmauth.ScopeWriteTerms, map[string]any{"kind": "tag", "name": "x"}},
		"menus_create":     {hmauth.ScopeWriteMenus, map[string]any{"name": "x"}},
		"menus_update":     {hmauth.ScopeWriteMenus, map[string]any{"id": uuid.NewString()}},
		"redirects_create": {hmauth.ScopeWriteRedirects, map[string]any{"source_path": "/a", "target_url": "/b"}},
		"redirects_delete": {hmauth.ScopeWriteRedirects, map[string]any{"id": uuid.NewString()}},
		"seo_update":       {hmauth.ScopeWriteSEO, map[string]any{"patch": map[string]any{}}},
		"seo_preview":      {hmauth.ScopeReadSEO, map[string]any{"entity_id": uuid.NewString()}},
		"comments_list":    {hmauth.ScopeReadComments, map[string]any{}},
		"comments_approve": {hmauth.ScopeWriteComments, map[string]any{"id": uuid.NewString()}},
		"comments_spam":    {hmauth.ScopeWriteComments, map[string]any{"id": uuid.NewString()}},
		"comments_reply":   {hmauth.ScopeWriteComments, map[string]any{"id": uuid.NewString(), "body": "hi"}},
	}
	// Keys holding every other scope (including write:entities) are refused.
	others := func(skip hmauth.APIKeyScope) []hmauth.APIKeyScope {
		var s []hmauth.APIKeyScope
		for _, sc := range hmauth.ValidScopes() {
			// write:seo implies read:seo, so it is skipped with its read scope.
			implied := (skip == hmauth.ScopeReadSEO && sc == hmauth.ScopeWriteSEO) ||
				(skip == hmauth.ScopeReadComments && sc == hmauth.ScopeWriteComments)
			if sc != skip && sc != hmauth.ScopeAll && !implied {
				s = append(s, sc)
			}
		}
		return s
	}
	for name, tc := range tools {
		ts := newTestServer(t, others(tc.scope), Deps{})
		c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
		sess, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
			Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearerRT{"good"}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: tc.args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		text := ""
		if len(res.Content) > 0 {
			text, _ = res.Content[0].(*mcp.TextContent).Text, true
		}
		if !res.IsError || !strings.Contains(text, "forbidden") || !strings.Contains(text, string(tc.scope)) {
			t.Errorf("%s with every scope but %s: isError=%v %q", name, tc.scope, res.IsError, text)
		}
		sess.Close()
	}
}

// menuCreateRepo implements only CreateMenu; slug "taken" already exists.
type menuCreateRepo struct{ menu.Repository }

func (menuCreateRepo) CreateMenu(_ context.Context, in *menu.CreateMenuInput) (*menu.Menu, error) {
	if in.Slug == "taken" {
		return nil, menu.ErrSlugAlreadyExists
	}
	return &menu.Menu{ID: uuid.New(), Name: in.Name, Slug: in.Slug}, nil
}

func TestMenusCreate(t *testing.T) {
	d := Deps{
		Menus:   menu.NewService(menuCreateRepo{}, slog.New(slog.NewTextHandler(io.Discard, nil))),
		Changed: func(context.Context) {},
	}
	sess := session(t, newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeWriteMenus}, d))
	text, isErr := call(t, sess, "menus_create", map[string]any{"name": "Footer links", "slug": "footer-links"})
	if isErr || !strings.Contains(text, `"slug":"footer-links"`) || !strings.Contains(text, `"id"`) {
		t.Errorf("create = %q, isErr %v", text, isErr)
	}
	text, isErr = call(t, sess, "menus_create", map[string]any{"name": "Dup", "slug": "taken"})
	if !isErr || !strings.Contains(text, "menu slug already exists") {
		t.Errorf("duplicate = %q, isErr %v; want the readable slug error", text, isErr)
	}
	text, isErr = call(t, sess, "menus_create", map[string]any{"name": " "})
	if !isErr || !strings.Contains(text, "name is required") {
		t.Errorf("empty name = %q, isErr %v", text, isErr)
	}
	for field, in := range map[string]map[string]any{
		"name": {"name": strings.Repeat("n", 101)},
		"slug": {"name": "ok", "slug": strings.Repeat("s", 101)},
	} {
		text, isErr = call(t, sess, "menus_create", in)
		if !isErr || !strings.Contains(text, field+" must be at most 100 characters") {
			t.Errorf("long %s = %q, isErr %v", field, text, isErr)
		}
	}
}

type createTerms struct{ taxonomy.Repository }

func (createTerms) CreateTerm(context.Context, *taxonomy.Term) error { return nil }

// The SEO and terms scopes hold only while the key's creator is an owner,
// also through "*".
func TestOwnerOnlyToolsNeedOwnerCreator(t *testing.T) {
	tools := map[string]map[string]any{
		"seo_update":   {"patch": map[string]any{}},
		"terms_create": {"kind": "tag", "name": "x"},
	}
	scopeSets := [][]hmauth.APIKeyScope{{hmauth.ScopeAll}, {hmauth.ScopeWriteSEO, hmauth.ScopeWriteTerms}}
	for _, role := range []string{"editor", "owner"} {
		for _, scopes := range scopeSets {
			for name, args := range tools {
				d := Deps{SEO: &fakeSEO{}, Changed: func(context.Context) {}, Taxonomy: taxonomy.NewService(createTerms{}, slog.New(slog.NewTextHandler(io.Discard, nil)))}
				ts := newTestServerRole(t, role, scopes, d)
				sess := session(t, ts)
				text, isErr := call(t, sess, name, args)
				sess.Close()
				if role == "editor" && (!isErr || !strings.Contains(text, "needs a key created by an owner")) {
					t.Errorf("%s, editor creator, scopes %v: isError=%v %q, want the owner-created key refusal", name, scopes, isErr, text)
				}
				if role == "owner" && isErr {
					t.Errorf("%s, owner creator, scopes %v: %s", name, scopes, text)
				}
			}
		}
	}
}

type bearerRT struct{ key string }

func (b bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

func TestDestructiveAnnotations(t *testing.T) {
	ts := newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeAll}, Deps{})
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	sess, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearerRT{"good"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	list, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"redirects_delete": true, "menus_update": true, "menus_create": false, "entities_update": true, "entities_unpublish": true, "entities_restore": true,
		"entities_versions": false, "entities_version_get": false,
		"entities_create": false, "entities_duplicate": false, "entities_reorder": false, "terms_reorder": false, "entities_publish": false, "media_upload": false, "terms_create": false, "redirects_create": false,
		"seo_update": false, "seo_get": false,
		"comments_spam": true, "comments_approve": false, "comments_reply": false}
	for _, tool := range list.Tools {
		if w, ok := want[tool.Name]; ok {
			got := tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint
			if got != w {
				t.Errorf("%s destructiveHint = %v, want %v", tool.Name, got, w)
			}
			delete(want, tool.Name)
		}
	}
	if len(want) > 0 {
		t.Errorf("tools missing: %v", want)
	}
}

func TestPublicError_PageDocErrorsKeepTheirText(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("%w: v must be 2", entity.ErrInvalidDoc),
		entity.ErrPageSectionsRemoved,
	} {
		if got := publicError(nil, "entities_update", err); got.Error() != err.Error() {
			t.Errorf("publicError(%v) = %q, want the message kept", err, got)
		}
	}
}

func TestEntitySummaryCarriesLocale(t *testing.T) {
	e := &entity.Entity{ID: uuid.New(), Name: "About", Slug: "about", Locale: "fr", Status: entity.StatusDraft}
	raw, err := jsonx.Marshal((&Server{}).summary(context.Background(), e, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"locale":"fr"`) {
		t.Errorf("summary JSON = %s, want locale fr", raw)
	}
}

func TestEntitySummaryOmitsFalseBylineOrg(t *testing.T) {
	e := &entity.Entity{ID: uuid.New(), Name: "About", Slug: "about", Status: entity.StatusDraft}
	raw, err := jsonx.Marshal((&Server{}).summary(context.Background(), e, false))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "byline_org") {
		t.Errorf("summary JSON = %s, want no byline_org when false", raw)
	}
	e.BylineOrg = true
	raw, _ = jsonx.Marshal((&Server{}).summary(context.Background(), e, false))
	if !strings.Contains(string(raw), `"byline_org":true`) {
		t.Errorf("summary JSON = %s, want byline_org true", raw)
	}
}

func TestEmptyListOutputIsArray(t *testing.T) {
	var items []string
	raw, err := jsonx.Marshal(object{"items": items})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"items":[]}` {
		t.Errorf("output = %s, want an empty array", raw)
	}
}

func TestPublicError_BadLocaleKeepsItsText(t *testing.T) {
	_, err := entity.NormalizeLocale("x")
	if !errors.Is(err, entity.ErrValidationFailed) {
		t.Fatalf("NormalizeLocale(x) = %v", err)
	}
	if got := publicError(nil, "entities_create", err); got.Error() != err.Error() {
		t.Errorf("publicError = %q, want %q", got, err)
	}
}

func TestPlanMenuItemsNoneAndSettings(t *testing.T) {
	got, _, err := planMenuItems([]menuItemIn{
		{Label: "Product", LinkType: "none"},
		{Label: "Page", LinkType: "entity"}, // no target: stored, renders as text
		{Label: "Go", LinkType: "external", URL: "/go", CSSClasses: "footer-cta  extra",
			Attrs: &menu.MenuItemAttrs{Style: "button", ShowOn: "all", Rel: []string{"nofollow"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].LinkType != "none" || got[1].EntityID != nil {
		t.Errorf("none and empty entity: %+v %+v", got[0], got[1])
	}
	if got[2].CSSClasses == nil || *got[2].CSSClasses != "footer-cta extra" || got[2].Attrs.Style != "button" || got[2].Attrs.ShowOn != "" {
		t.Errorf("settings not mapped: %+v", got[2])
	}
	// Old payloads carry none of the new keys and keep their meaning.
	old, _, err := planMenuItems([]menuItemIn{{Label: "A", LinkType: "custom", URL: "/a"}})
	if err != nil || old[0].CSSClasses != nil || old[0].Attrs.Style != "" || len(old[0].Attrs.Rel) != 0 {
		t.Errorf("old payload changed: %+v %v", old, err)
	}
	for name, bad := range map[string]menuItemIn{
		"external needs url": {Label: "X", LinkType: "external"},
		"bad class":          {Label: "X", LinkType: "none", CSSClasses: `a"b`},
		"bad rel":            {Label: "X", LinkType: "none", Attrs: &menu.MenuItemAttrs{Rel: []string{"evil"}}},
		"bad type":           {Label: "X", LinkType: "nope"},
	} {
		if _, _, err := planMenuItems([]menuItemIn{bad}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestPlanMenuItemsWarnings(t *testing.T) {
	_, w, err := planMenuItems([]menuItemIn{
		{Label: "Plain", LinkType: "none"},
		{Label: "Page", LinkType: "entity"},
		{Label: "Arch", LinkType: "archive"},
		{Label: "Arch ok", LinkType: "archive", SchemaSlug: "post"},
		{Label: "Cust", LinkType: "custom"},
		{Label: "Cust ok", LinkType: "custom", URL: "/x"},
		{Label: "Ext", LinkType: "external", URL: "https://example.test/"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`items[1] "Page": no target, it renders as plain text`,
		`items[2] "Arch": no target, it renders as plain text`,
		`items[4] "Cust": no target, it renders as plain text`,
	}
	if len(w) != len(want) {
		t.Fatalf("warnings = %q, want %q", w, want)
	}
	for i := range want {
		if w[i] != want[i] {
			t.Errorf("warning %d = %q, want %q", i, w[i], want[i])
		}
	}
	for name, in := range map[string][]menuItemIn{"nil": nil, "empty": {}, "clean": {{Label: "A", LinkType: "none"}}} {
		if _, w, err := planMenuItems(in); err != nil || w == nil || len(w) != 0 {
			t.Errorf("%s: warnings %#v, err %v", name, w, err)
		}
	}
}

func TestMenuUpdateOutIsFlat(t *testing.T) {
	b, err := jsonx.Marshal(menuUpdateOut{Menu: &menu.Menu{Name: "Main"}, Warnings: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := jsonx.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["name"] != "Main" || m["warnings"] == nil {
		t.Errorf("shape not flat: %s", b)
	}
}

func TestPublicErrorKeepsMediaRefusalReasons(t *testing.T) {
	for _, err := range []error{&media.SVGError{Reason: "it is nested too deeply", Line: 4}, media.ErrInvalidFolder} {
		if got := publicError(nil, "media_upload", err); got.Error() != err.Error() {
			t.Errorf("publicError(%v) = %q", err, got)
		}
	}
}

// A second menu for a held location does not take it over; the tool says so.
func TestMenusCreateDescriptionWarnsAboutHeldLocation(t *testing.T) {
	ts := newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeAll}, Deps{})
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	sess, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearerRT{"good"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	list, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "menus_create" {
			if !strings.Contains(tool.Description, "older one keeps it") {
				t.Errorf("description = %q, want the held-location caveat", tool.Description)
			}
			return
		}
	}
	t.Error("menus_create not listed")
}
