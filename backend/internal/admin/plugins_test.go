package admin

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/permtext"
)

type fakePlugins struct {
	list       []PluginInfo
	settings   map[string]map[string]any
	saved      []map[string]any
	secrets    map[string]map[string]bool
	unreadable map[string]map[string]bool
	quota      map[string]int
	quotaSet   []int
}

func (f *fakePlugins) MailQuota(name string) (int, int) {
	if n, ok := f.quota[name]; ok {
		return n, 7
	}
	return 360, 7
}
func (f *fakePlugins) SetMailQuota(_ context.Context, name string, n int) error {
	if f.quota == nil {
		f.quota = map[string]int{}
	}
	f.quota[name] = n
	f.quotaSet = append(f.quotaSet, n)
	return nil
}

func (f *fakePlugins) Plugins() []PluginInfo { return f.list }
func (f *fakePlugins) Grant(_ context.Context, name string, perms []string) error {
	for i := range f.list {
		if f.list[i].Name != name {
			continue
		}
		for _, p := range perms {
			if p == "site.scripts" {
				return ErrCommunityGrant
			}
			if !slices.Contains(f.list[i].Permissions, p) {
				return ErrBadGrant
			}
		}
		f.list[i].Granted = perms
		return nil
	}
	return ErrPluginNotFound
}
func (f *fakePlugins) Settings(_ context.Context, name string) (map[string]any, error) {
	return f.settings[name], nil
}
func (f *fakePlugins) StoredSecrets(_ context.Context, name string) (map[string]bool, map[string]bool, error) {
	return f.secrets[name], f.unreadable[name], nil
}
func (f *fakePlugins) SaveSettings(_ context.Context, name string, v map[string]any) (schemaform.Errors, error) {
	// The real one validates after restoring write-only values; the form
	// handler no longer pre-checks the schema, so "required" comes from here.
	if s, _ := v["site_id"].(string); s == "" {
		return schemaform.Errors{"site_id": {"This is required"}}, nil
	}
	if s, _ := v["api_key"].(string); s == "bad" {
		return schemaform.Errors{"api_key": {"This key is not valid"}}, nil
	}
	f.saved = append(f.saved, v)
	f.settings[name] = v
	return nil, nil
}

const hookSchema = `{"type":"object","required":["site_id"],"properties":{
 "site_id":{"type":"string","title":"Site ID"},
 "api_key":{"type":"string","title":"API key"},
 "enabled":{"type":"boolean","title":"Enabled"}}}`

func newPluginRig(t *testing.T) (*rig, *fakePlugins) {
	t.Helper()
	fp := &fakePlugins{settings: map[string]map[string]any{"hello": {"site_id": "abc"}}, list: []PluginInfo{
		{Name: "hello", Version: "1.2.0", SDK: "1", Description: "Says <hello>", Loaded: true, Hooks: []string{"on_entity_published"}, Permissions: []string{"kv", "mail.send"}, Granted: []string{"kv"},
			Routes: []string{"GET /p/hello/ping (public)"}, Cron: []string{"sync every 1h"}, AllowedHosts: []string{"api.example.com"}, RedirectPaths: []string{"/go", "/go/"}, RequestHeaders: []string{"stripe-signature"}, CSP: []permtext.CSPLine{{Name: "Scripts", Hosts: []string{"https://js.example.com"}}}, SettingsSchema: []byte(hookSchema)},
		{Name: "broken", Error: "wasm: bad module"},
	}}
	return newRig(t, func(d *Deps) { d.Growth.Plugins = fp }), fp
}

func TestPluginsPage(t *testing.T) {
	t.Parallel()

	g, _ := newPluginRig(t)
	rec := g.do("GET", "/admin/plugins", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{"hello", "Says &lt;hello&gt;", "Active", "Failed", `href="/admin/plugins/hello/settings"`, `aria-label="Settings for hello"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, gone := range []string{"hm-stats", "hm-plugin ", "on_entity_published", "api.example.com"} {
		if strings.Contains(body, gone) {
			t.Errorf("the list still carries %q", gone)
		}
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	if rec := g.do("GET", "/admin/plugins", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor: %d", rec.Code)
	}
}

// The old webhooks plugin row carries a notice and a Remove link to the owner-only
// uninstall confirmation; the wording differs per case and claims nothing it cannot know.
func TestPluginsPageLegacyWebhooksRow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		pkg     *PackageMeta
		want    []string
		notWant []string
	}{
		{"first-party signed, import recorded", &PackageMeta{Signed: true, Signer: "adea8e00f5ac74ca", LegacyFirstParty: true, WebhooksImported: true},
			[]string{"Webhooks are now built in under", `href="/admin/settings/webhooks">Settings &gt; Integrations &gt; Webhooks</a>`, "This old plugin is not needed any more. Until you remove it, both it and core may send each webhook."},
			[]string{"not moved over automatically", "were imported", "Until then both may send", "has not finished"}},
		{"first-party signed, import not proven", &PackageMeta{Signed: true, Signer: "adea8e00f5ac74ca", LegacyFirstParty: true},
			[]string{"has not finished. Restart the server to retry; remove the plugin only after its webhooks appear there.", `href="/admin/settings/webhooks">Settings &gt; Integrations &gt; Webhooks</a>`},
			[]string{"not needed any more", "not moved over automatically", "Until then both may send", ">Remove<", `href="/admin/plugins/webhooks/uninstall"`}},
		{"other package", &PackageMeta{Signed: true, Signer: "ffff0000ffff0000"},
			[]string{"A plugin named webhooks is still installed", "this plugin was not moved over automatically", `href="/admin/settings/webhooks">Settings &gt; Integrations &gt; Webhooks</a>`, "Until then both may send."},
			[]string{"This old plugin is not needed any more", "were imported"}},
		{"not a package", nil,
			[]string{"this plugin was not moved over automatically"},
			[]string{"This old plugin is not needed any more"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, fp := newPluginRig(t)
			fp.list = append(fp.list, PluginInfo{Name: "webhooks", Version: "1.0.0", Description: "Old webhooks", Loaded: true, Package: tc.pkg})
			rec := g.do("GET", "/admin/plugins", "owner-token", nil, nil)
			body := rec.Body.String()
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			common := []string{`id="plugin-webhooks-builtin"`, `<span class="hm-muted hm-mono">v1.0.0</span>`}
			if !strings.Contains(tc.name, "not proven") {
				common = append(common, `href="/admin/plugins/webhooks/uninstall"`, `aria-label="Remove the webhooks plugin"`)
			}
			for _, want := range append(tc.want, common...) {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q", want)
				}
			}
			for _, gone := range tc.notWant {
				if strings.Contains(body, gone) {
					t.Errorf("unexpected %q", gone)
				}
			}
			// Only the webhooks row is marked: one notice, one Remove; every row shows its version.
			if n := strings.Count(body, "hm-callout--warning"); n != 1 {
				t.Errorf("%d warning notices, want 1", n)
			}
			wantRemove := 1
			if strings.Contains(tc.name, "not proven") {
				wantRemove = 0
			}
			if n := strings.Count(body, ">Remove<"); n != wantRemove {
				t.Errorf("%d Remove links, want %d", n, wantRemove)
			}
			if !strings.Contains(body, `<span class="hm-muted hm-mono">v1.2.0</span>`) {
				t.Error("a normal row does not show its version")
			}
			if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
				t.Errorf("a11y: %v", issues)
			}
		})
	}
	// The uninstall confirmation the link points at exists for the owner only.
	g, _ := newPluginRig(t)
	if rec := g.do("GET", "/admin/plugins/hello/uninstall", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor on the uninstall page: %d", rec.Code)
	}
}

// A leftover gtm or google-analytics row says its feature is core now, points to
// Tracking, keeps Remove and offers no update even when the registry has one.
func TestPluginsPageRetiredTrackingRow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, label string }{{"gtm", "Google Tag Manager"}, {"google-analytics", "Google Analytics"}} {
		t.Run(tc.name, func(t *testing.T) {
			g, fp := newPluginRig(t)
			fp.list = append(fp.list, PluginInfo{Name: tc.name, Version: "0.2.0", Loaded: true,
				Package: &PackageMeta{Signed: true, Signer: "ffff0000ffff0000", Update: "0.3.0"}})
			rec := g.do("GET", "/admin/plugins", "owner-token", nil, nil)
			body := rec.Body.String()
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			for _, want := range []string{`id="plugin-` + tc.name + `-builtin"`, tc.label + " is built in now. Set it up in Settings &gt; Privacy &amp; tracking &gt; Tracking, then remove this plugin.", `href="/admin/settings/tracking"`, ">Open Tracking<", `href="/admin/plugins/` + tc.name + `/uninstall"`} {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q", want)
				}
			}
			if n := strings.Count(body, "hm-callout--warning"); n != 1 {
				t.Errorf("%d warning notices, want 1", n)
			}
			if n := strings.Count(body, ">Remove<"); n != 1 {
				t.Errorf("%d Remove links, want 1", n)
			}
			for _, gone := range []string{"settings moved", "Update to v", "Review update", "Up to date"} {
				if strings.Contains(body, gone) {
					t.Errorf("unexpected %q", gone)
				}
			}
			if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
				t.Errorf("a11y: %v", issues)
			}
		})
	}
}

// A leftover gtm row for a directory plugin (no package) keeps the notice but has
// no Remove link, as there is no package to uninstall.
func TestPluginsPageRetiredRowWithoutPackageHasNoRemove(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	fp.list = append(fp.list, PluginInfo{Name: "gtm", Version: "0.2.0", Loaded: true})
	body := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `id="plugin-gtm-builtin"`) || !strings.Contains(body, ">Open Tracking<") {
		t.Error("notice missing")
	}
	if strings.Contains(body, ">Remove<") || strings.Contains(body, "/plugins/gtm/uninstall") {
		t.Error("Remove offered for a plugin without a package")
	}
}

// Without a webhooks plugin the list has no notice at all.
func TestPluginsPageHasNoLegacyNoticeWithoutWebhooks(t *testing.T) {
	t.Parallel()

	g, _ := newPluginRig(t)
	body := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "plugin-webhooks-builtin") || strings.Contains(body, "hm-callout--warning") {
		t.Error("notice shown without a webhooks plugin")
	}
}

func TestPluginPermissionsPage(t *testing.T) {
	t.Parallel()

	g, _ := newPluginRig(t)
	rec := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{"on_entity_published", "api.example.com", "1 of 2 allowed", "GET /p/hello/ping (public)", "sync every 1h", `id="headers-card"`, `id="csp-card"`, `id="redirects-card"`, "Pages it may redirect", `hm-badge--mono">/go/</span>`, "Page security (CSP)", "https://js.example.com", "stripe-signature", "are never passed", `value="kv" checked`, `action="/admin/plugins/hello/grant"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, `value="mail.send" checked`) {
		t.Error("an ungranted permission must be unticked")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	if rec := g.do("GET", "/admin/plugins/nope/permissions", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown plugin: %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/plugins/hello/permissions", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor: %d", rec.Code)
	}
}

// A permission a community plugin may never hold shows unticked and disabled
// with a note, stays out of the "N of M allowed" count, and saving the form
// (which then omits it) still revokes a grant that was stored earlier.
func TestPluginPermissionsRefused(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	fp.list[0].Permissions = []string{"kv", "site.scripts"}
	fp.list[0].Granted = []string{"kv", "site.scripts"}
	fp.list[0].Refused = []string{"site.scripts"}
	body := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, `value="site.scripts" checked`) || !strings.Contains(body, `value="kv" checked`) {
		t.Errorf("refused row must be unticked and the other kept:\n%s", body)
	}
	if !strings.Contains(body, `value="site.scripts" disabled`) || !strings.Contains(body, "Not allowed for community plugins") {
		t.Error("refused row must be disabled and carry the note")
	}
	if !strings.Contains(body, "1 of 1 allowed") {
		t.Error("refused rows must not count towards the total")
	}
	// Every permission refused: no "0 of 0" gauge text.
	fp.list[0].Permissions = []string{"site.scripts"}
	fp.list[0].Refused = []string{"site.scripts"}
	all := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	if strings.Contains(all, "0 of 0") || strings.Contains(all, "until you tick it") || !strings.Contains(all, "Community plugins cannot use these permissions yet.") {
		t.Errorf("all refused: wrong foot note:\n%s", all)
	}
	fp.list[0].Permissions = []string{"kv", "site.scripts"}
	fp.list[0].Refused = []string{"site.scripts"}
	if rec := g.do("POST", "/admin/plugins/hello/grant", "owner-token", url.Values{"permission": {"kv"}}, nil); rec.Code != 303 || slices.Contains(fp.list[0].Granted, "site.scripts") {
		t.Errorf("saving must revoke the stored grant: %d %v", rec.Code, fp.list[0].Granted)
	}
}

func TestPluginPermissionsNoRedirectCardWithoutPaths(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	fp.list[0].RedirectPaths = nil
	body := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "redirects-card") || strings.Contains(body, "Pages it may redirect") {
		t.Errorf("the card shows for a plugin that declares no redirect paths:\n%s", body)
	}
}

func TestPluginPermissionsIdentityCard(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	body := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "identity-card") || strings.Contains(body, "Shares visitor identity") {
		t.Errorf("the card shows for a plugin that shares no identity:\n%s", body)
	}
	fp.list[0].SharesIdentity = true
	body = g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`id="identity-card"`, "Shares visitor identity with other plugins: yes"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPluginGrant(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	rec := g.do("POST", "/admin/plugins/hello/grant", "owner-token", url.Values{"permission": {"kv", "mail.send"}}, nil)
	if rec.Code != 303 || len(fp.list[0].Granted) != 2 {
		t.Fatalf("grant: %d %v", rec.Code, fp.list[0].Granted)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/plugins/hello/permissions" {
		t.Errorf("grant redirects to %q", loc)
	}
	if rec := g.do("POST", "/admin/plugins/hello/grant", "owner-token", url.Values{"permission": {"entities.write"}}, nil); rec.Code != 400 || len(fp.list[0].Granted) != 2 {
		t.Errorf("unrequested permission: %d", rec.Code)
	}
	rec = g.do("POST", "/admin/plugins/hello/grant", "owner-token", url.Values{"permission": {"site.scripts"}}, nil)
	if body := rec.Body.String(); rec.Code != 400 || !strings.Contains(body, "community registry") || strings.Contains(body, "does not ask") || strings.Contains(body, "Untick") || !strings.Contains(body, "/admin/plugins/hello/permissions") {
		t.Errorf("community grant: %d %s", rec.Code, body)
	}
	// an empty form revokes everything
	if rec := g.do("POST", "/admin/plugins/hello/grant", "owner-token", url.Values{}, nil); rec.Code != 303 || len(fp.list[0].Granted) != 0 {
		t.Errorf("revoke: %d %v", rec.Code, fp.list[0].Granted)
	}
	if rec := g.do("POST", "/admin/plugins/nope/grant", "owner-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("unknown plugin: %d", rec.Code)
	}
	if rec := g.do("POST", "/admin/plugins/hello/grant", "editor-token", url.Values{"permission": {"kv"}}, nil); rec.Code != 403 {
		t.Errorf("editor: %d", rec.Code)
	}
}

func TestPluginSettingsForm(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	rec := g.do("GET", "/admin/plugins/hello/settings", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `value="abc"`) || !strings.Contains(body, "Site ID") {
		t.Fatalf("form: %d %s", rec.Code, body)
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	rec = g.do("POST", "/admin/plugins/hello/settings", "owner-token", url.Values{"site_id": {"xyz"}, "api_key": {"k"}, "enabled": {"true"}}, nil)
	if rec.Code != 303 || len(fp.saved) != 1 || fp.saved[0]["site_id"] != "xyz" {
		t.Fatalf("save: %d %v", rec.Code, fp.saved)
	}
	// required field missing: reported by SaveSettings, nothing saved
	rec = g.do("POST", "/admin/plugins/hello/settings", "owner-token", url.Values{"site_id": {""}}, nil)
	if rec.Code != 422 || len(fp.saved) != 1 {
		t.Fatalf("required: %d", rec.Code)
	}
	if issues := a11y.Check(rec.Body.String(), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("error a11y: %v", issues)
	}
	// a rejection by the plugin runtime's own schema check
	rec = g.do("POST", "/admin/plugins/hello/settings", "owner-token", url.Values{"site_id": {"xyz"}, "api_key": {"bad"}}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "This key is not valid") || len(fp.saved) != 1 {
		t.Fatalf("runtime validation: %d", rec.Code)
	}
	// A plugin without a schema or UI still has a page, with the error shown.
	rec = g.do("GET", "/admin/plugins/broken/settings", "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "wasm: bad module") || !strings.Contains(rec.Body.String(), "This plugin failed to start") {
		t.Errorf("a plugin without settings: %d", rec.Code)
	}
	if rec := g.do("POST", "/admin/plugins/broken/settings", "owner-token", url.Values{"site_id": {"x"}}, nil); rec.Code != 404 {
		t.Errorf("saving a plugin without settings: %d", rec.Code)
	}
}

const secretSchema = `{"type":"object","properties":{
 "site_id":{"type":"string","title":"Site ID"},
 "api_key":{"type":"string","title":"API key","writeOnly":true}}}`

func TestPluginSettingsNeverEchoWriteOnlyValues(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	fp.list = append(fp.list, PluginInfo{Name: "vault", Version: "1.0.0", Loaded: true, SettingsSchema: []byte(secretSchema)})
	// Even a Settings() that handed back the stored secret must not reach the page.
	fp.settings["vault"] = map[string]any{"site_id": "abc", "api_key": "hunter2-secret"}
	fp.secrets = map[string]map[string]bool{"vault": {"api_key": true}}

	rec := g.do("GET", "/admin/plugins/vault/settings", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "hunter2-secret") {
		t.Fatalf("the secret reached the page (%d)", rec.Code)
	}
	for _, want := range []string{`type="password"`, `autocomplete="new-password"`, "Stored. Leave blank to keep it.", `name="api_key__clear"`} {
		if !strings.Contains(body, want) {
			t.Errorf("form missing %q", want)
		}
	}
	// A typed secret that fails validation is not echoed back either.
	rec = g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {""}, "api_key": {"typed-secret"}}, nil)
	if rec.Code != 422 || strings.Contains(rec.Body.String(), "typed-secret") {
		t.Fatalf("422 re-render echoed the typed secret (%d)", rec.Code)
	}
	// Blank keeps (the field arrives empty), the clear box sends null.
	fp.saved = nil
	g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {"x"}, "api_key": {""}}, nil)
	if v, ok := fp.saved[0]["api_key"]; ok {
		t.Errorf("an empty field sends nothing, so the stored value is kept: %v", v)
	}
	g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {"x"}, "api_key": {""}, "api_key__clear": {"1"}}, nil)
	if v, ok := fp.saved[1]["api_key"]; !ok || v != nil {
		t.Errorf("the clear box must send null: %v", fp.saved[1])
	}
}

func TestPluginSettingsUnreadableSecret(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	fp.list = append(fp.list, PluginInfo{Name: "vault", Version: "1.0.0", Loaded: true, SettingsSchema: []byte(secretSchema)})
	fp.settings["vault"] = map[string]any{"site_id": "abc"}
	fp.unreadable = map[string]map[string]bool{"vault": {"api_key": true}}

	check := func(what, body string) {
		t.Helper()
		for _, want := range []string{"Enter this value again", "cannot be read", `name="api_key__clear"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: form missing %q", what, want)
			}
		}
		if strings.Contains(body, "Stored. Leave blank") {
			t.Errorf("%s: an unreadable value must not say it is stored", what)
		}
	}
	rec := g.do("GET", "/admin/plugins/vault/settings", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET: %d", rec.Code)
	}
	check("GET", rec.Body.String())
	rec = g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {""}, "api_key": {""}}, nil)
	if rec.Code != 422 {
		t.Fatalf("invalid save: %d", rec.Code)
	}
	check("422", rec.Body.String())

	fp.saved = nil
	g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {"x"}, "api_key": {""}}, nil)
	if v, ok := fp.saved[0]["api_key"]; ok {
		t.Errorf("a blank save while unreadable must keep nothing: %v", v)
	}
	g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {"x"}, "api_key": {"new-key"}}, nil)
	if fp.saved[1]["api_key"] != "new-key" {
		t.Errorf("a new value replaces it: %v", fp.saved[1])
	}
	g.do("POST", "/admin/plugins/vault/settings", "owner-token", url.Values{"site_id": {"x"}, "api_key": {""}, "api_key__clear": {"1"}}, nil)
	if v, ok := fp.saved[2]["api_key"]; !ok || v != nil {
		t.Errorf("the clear box must send null: %v", fp.saved[2])
	}
}

func TestPluginsPageTabsFilterAndEmpty(t *testing.T) {
	t.Parallel()

	g, pk, _ := newPackageRig(t)
	get := func(q string) string {
		return g.do("GET", "/admin/plugins"+q, "owner-token", nil, nil).Body.String()
	}
	all := get("")
	for _, want := range []string{"Needs attention", `href="/admin/plugins?view=updates"`, `href="/admin/plugins?view=disabled"`, "ready to install.", `id="updates-strip"`, "Check for updates", "Package security", `href="/admin/plugins/security"`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, gone := range []string{"Available plugins", "/plugins#unsigned", "unsigned-banner"} {
		if strings.Contains(all, gone) {
			t.Errorf("unexpected %q", gone)
		}
	}
	dis := get("?view=disabled")
	if !strings.Contains(dis, "<strong>quiet</strong>") || strings.Contains(dis, "<strong>hello</strong>") {
		t.Error("?view=disabled must list only disabled plugins")
	}
	if upd := get("?view=updates"); !strings.Contains(upd, "<strong>hello</strong>") || strings.Contains(upd, "<strong>quiet</strong>") {
		t.Error("?view=updates must list only plugins with an update")
	}
	if q := get("?q=QUIE"); !strings.Contains(q, "<strong>quiet</strong>") || strings.Contains(q, "<strong>hello</strong>") {
		t.Error("?q= must filter case-insensitively")
	}
	if none := get("?q=zzzz"); !strings.Contains(none, "No plugins match") {
		t.Error("a search with no hit needs its empty state")
	} else if !strings.Contains(none, `class="hm-empty hm-empty--compact"`) {
		t.Error("the no-match empty state sits inside the card and must be Compact")
	}
	pk.unsigned = true
	if on := get(""); !strings.Contains(on, "unsigned-banner") || !strings.Contains(on, "Unsigned packages are allowed until you turn it off.") {
		t.Error("banner missing while the opt-in is on")
	} else if !strings.Contains(on, `name="return" value="plugins"`) {
		t.Error("the banner's Turn off now does not ask to come back to the list")
	}
}

// TestPluginsEmptyStateOnlyExplains pins the API-keys pattern: the header
// keeps Upload and Browse, the empty state has no button and the page has no
// "Browse the plugin registry" footer link.
func TestPluginsEmptyStateOnlyExplains(t *testing.T) {
	t.Parallel()

	g, _, fp := newPackageRig(t)
	fp.list = nil
	body := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `class="hm-empty`)
	if i < 0 || !strings.Contains(body, "No plugins installed") {
		t.Fatalf("no empty state")
	}
	empty := body[i:]
	if j := strings.Index(empty, "</div>"); j > 0 {
		empty = empty[:j]
	}
	if strings.Contains(empty, "hm-btn") || strings.Contains(empty, "<a ") {
		t.Errorf("the empty state has an action: %s", empty)
	}
	if strings.Contains(body, "Browse the plugin registry") {
		t.Error("the footer link is back")
	}
	if !strings.Contains(body, ">Upload<") || !strings.Contains(body, ">Browse plugins<") {
		t.Error("the header lost Upload or Browse")
	}
}

// A package the registry revoked is a Disabled row with the revocation text,
// not a generic Blocked one, on the list and on the plugin's pages.
func TestRevokedPluginShowsRevocation(t *testing.T) {
	t.Parallel()

	g, _, fp := newPackageRig(t)
	fp.list = append(fp.list,
		PluginInfo{Name: "revoked", Version: "1.0.0", Package: &PackageMeta{Enabled: false, Blocked: "key leaked", Revoked: "key leaked"}},
		PluginInfo{Name: "revoked-bare", Version: "1.0.0", Package: &PackageMeta{Enabled: false, Blocked: "revoked by the registry", Revoked: "revoked by the registry"}},
	)
	if st := pluginStatus(fp.list[len(fp.list)-2]); st.Badge.Label != "Disabled" || st.Marker != "Off" {
		t.Errorf("revoked status = %+v", st)
	}
	list := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Disabled: revoked by the registry (key leaked)", "Disabled: revoked by the registry."} {
		if !strings.Contains(list, want) {
			t.Errorf("list lacks %q", want)
		}
	}
	if strings.Contains(list, "Blocked") || strings.Contains(list, "()") {
		t.Error("a revoked row is shown as Blocked, or with empty parentheses")
	}
	if disabled := g.do("GET", "/admin/plugins?view=disabled", "owner-token", nil, nil).Body.String(); !strings.Contains(disabled, "Disabled: revoked by the registry (key leaked)") {
		t.Error("a revoked plugin is not in the Disabled tab")
	}
	for _, page := range []string{"settings", "permissions"} {
		body := g.do("GET", "/admin/plugins/revoked/"+page, "owner-token", nil, nil).Body.String()
		if !strings.Contains(body, "Disabled: revoked by the registry (key leaked)") || strings.Contains(body, "Policy blocks this plugin") {
			t.Errorf("%s page: %.300s", page, body)
		}
	}
}

// Turning a revoked plugin back on answers with the refusal, not "not found".
func TestEnableRevokedPluginExplainsRefusal(t *testing.T) {
	t.Parallel()

	g, _, _ := newPackageRig(t)
	rec := g.do("POST", "/admin/plugins/revoked/enable", "owner-token", url.Values{}, nil)
	body := rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, "Not turned on") || !strings.Contains(body, "revoked by the registry (key leaked)") || strings.Contains(body, "Plugin not found") {
		t.Fatalf("status %d: %.300s", rec.Code, body)
	}
	if rec := g.do("POST", "/admin/plugins/nope/enable", "owner-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("unknown plugin: status %d", rec.Code)
	}
}

// While developer packages are allowed the Plugins page says so and offers
// Turn off, which returns to the page; while off there is no notice.
func TestPluginsPageDeveloperBanner(t *testing.T) {
	t.Parallel()

	g, pk, _ := newPackageRig(t)
	if body := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Developer packages are allowed") {
		t.Fatal("banner shown while developer packages are off")
	}
	pk.developerOn = true
	body := g.do("GET", "/admin/plugins", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`id="developer-banner"`, "Developer packages are allowed.", `action="/admin/plugins/developer/off"`, `name="return" value="plugins"`, ">Turn off<"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	a11yOK(t, body)
	rec := g.do("POST", "/admin/plugins/developer/off", "owner-token", url.Values{"return": {"plugins"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/plugins" || pk.developerOn {
		t.Fatalf("turn off: status %d, location %q, on %v", rec.Code, rec.Header().Get("Location"), pk.developerOn)
	}
}

func TestPluginMailQuotaSave(t *testing.T) {
	t.Parallel()

	var events []AuditEvent
	g, fp := newPluginRig(t)
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) { events = append(events, e) }
	rec := g.do("POST", "/admin/plugins/hello/mail", "owner-token", url.Values{"mail-per-hour": {"3600"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/plugins/hello/permissions" || fp.quota["hello"] != 3600 {
		t.Fatalf("save: %d %q %v", rec.Code, rec.Header().Get("Location"), fp.quota)
	}
	if len(events) != 1 {
		t.Fatalf("audit = %+v", events)
	}
	e := events[0]
	if e.Action != "plugin.mail_quota" || e.Target != "plugin:hello" || e.Detail["from"] != 360 || e.Detail["to"] != 3600 {
		t.Errorf("audit event = %+v", e)
	}
}

func TestPluginMailQuotaRefusesBadValues(t *testing.T) {
	t.Parallel()

	for _, v := range []string{"0", "3601", "-5", "abc", ""} {
		var events []AuditEvent
		g, fp := newPluginRig(t)
		g.a.deps.Audit = func(_ context.Context, e AuditEvent) { events = append(events, e) }
		rec := g.do("POST", "/admin/plugins/hello/mail", "owner-token", url.Values{"mail-per-hour": {v}}, nil)
		body := rec.Body.String()
		if rec.Code != 422 || !strings.Contains(body, "Enter a whole number from 1 to 3600.") || !strings.Contains(body, `value="`+v+`"`) {
			t.Errorf("%q: %d, want 422 with the field error and the typed value", v, rec.Code)
		}
		if len(fp.quotaSet) != 0 || len(events) != 0 {
			t.Errorf("%q: writes=%v audit=%v, want none", v, fp.quotaSet, events)
		}
	}
}

func TestPluginMailQuotaOwnerOnly(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	if rec := g.do("POST", "/admin/plugins/hello/mail", "editor-token", url.Values{"mail-per-hour": {"100"}}, nil); rec.Code != 403 || len(fp.quotaSet) != 0 {
		t.Errorf("editor: %d, writes %v", rec.Code, fp.quotaSet)
	}
}

func TestPluginMailCardOnlyWithMailSend(t *testing.T) {
	t.Parallel()

	g, fp := newPluginRig(t)
	body := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `id="mail-card"`) || !strings.Contains(body, "Sent this hour: 7") || !strings.Contains(body, `value="360"`) {
		t.Error("a plugin declaring mail.send must show the Mail card with the quota and the sent count")
	}
	fp.list[0].Permissions = []string{"kv"}
	if body := g.do("GET", "/admin/plugins/hello/permissions", "owner-token", nil, nil).Body.String(); strings.Contains(body, "mail-card") {
		t.Error("a plugin without mail.send must not show the Mail card")
	}
	if rec := g.do("POST", "/admin/plugins/hello/mail", "owner-token", url.Values{"mail-per-hour": {"10"}}, nil); rec.Code != 404 || len(fp.quotaSet) != 0 {
		t.Errorf("save without mail.send: %d", rec.Code)
	}
}
