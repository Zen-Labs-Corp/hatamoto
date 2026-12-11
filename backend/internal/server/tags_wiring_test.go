package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/internal/consent"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/tags"
)

// docQuerier answers a settings read per table; fail makes every read error.
type docQuerier struct {
	tracking, privacy string
	fail              bool
}

func (q docQuerier) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if q.fail {
		return errRow{}
	}
	if strings.Contains(sql, "hatamoto_tracking_settings") {
		return consentRow{raw: []byte(q.tracking)}
	}
	return consentRow{raw: []byte(q.privacy)}
}
func (docQuerier) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, io.EOF }
func (docQuerier) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func tagsServer(q docQuerier) *Server {
	return &Server{
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		consentStore: consent.NewStore(q),
		tagsStore:    tags.NewStore(q),
	}
}

func tagsPage(t *testing.T, q docQuerier) (page, csp string) {
	t.Helper()
	s := tagsServer(q)
	s.installTagsRender()
	t.Cleanup(func() { render.SetTags(nil) })
	f := newRenderFixture(t)
	f.next = okPage("About")
	f.h.cspExtras = s.cspExtras
	w := f.get("/about")
	return w.Body.String(), w.Header().Get("Content-Security-Policy-Report-Only")
}

// The fixture page carries a fresh entity id per render.
var uuidRE = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

const (
	ga4Only  = `{"vendors":{"ga4":{"enabled":true,"id":"G-ABC123XYZ9"}}}`
	gtmOnly  = `{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"}}}`
	consentO = `{"enabled":true,"region":"all","categories":["analytics","marketing","functional"]}`

	ga4ViaGTM        = `{"vendors":{"ga4":{"enabled":true,"via_gtm":true}}}`
	gtmPlusGA4ViaGTM = `{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"ga4":{"enabled":true,"via_gtm":true}}}`
)

// tagsScriptBody is the tags script the page engine serves for tracking.
func tagsScriptBody(t *testing.T, tracking string) string {
	t.Helper()
	s := tagsServer(docQuerier{tracking: tracking, privacy: `{}`})
	s.installTagsRender()
	t.Cleanup(func() { render.SetTags(nil) })
	e, err := render.New(render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, render.AssetPrefix+render.TagsScriptName, nil))
	return rec.Body.String()
}

func TestTagsTagManagerAloneAllowsOnlyItsHosts(t *testing.T) {
	page, csp := tagsPage(t, docQuerier{tracking: gtmOnly, privacy: `{}`})
	if !strings.Contains(page, "hm-tags.js") {
		t.Fatal("no tag script for the Tag Manager row")
	}
	if !strings.Contains(csp, "https://www.googletagmanager.com") {
		t.Errorf("CSP lacks the Tag Manager host: %s", csp)
	}
	for _, not := range []string{"google-analytics.com", "googleadservices.com", "doubleclick.net", "www.gstatic.com", "https://*.google.com", "googlesyndication.com", "'unsafe-eval'"} {
		if strings.Contains(csp, not) {
			t.Errorf("CSP names %s with only Tag Manager on: %s", not, csp)
		}
	}
}

// The Tag Manager switches put their keywords into the strict script-src, and
// the extra hosts into script-src and connect-src.
func TestTagsTagManagerSwitchesAndExtraHostsReachStrictPolicy(t *testing.T) {
	const doc = `{"extra_hosts":["widget.example.com"],"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123","custom_html":true,"custom_js":true}}}`
	_, csp := tagsPage(t, docQuerier{tracking: doc, privacy: `{}`})
	script, connect := directive(csp, "script-src"), directive(csp, "connect-src")
	for _, want := range []string{"'unsafe-inline'", "'unsafe-eval'", "https://widget.example.com", "https://www.googletagmanager.com"} {
		if !strings.Contains(script, want) {
			t.Errorf("script-src lacks %s: %s", want, script)
		}
	}
	if !strings.Contains(connect, "https://widget.example.com") {
		t.Errorf("connect-src lacks the extra host: %s", connect)
	}

	// The same switches with the Tag Manager row off add nothing.
	const off = `{"vendors":{"gtm":{"enabled":false,"id":"GTM-ABC123","custom_html":true,"custom_js":true}}}`
	if _, csp := tagsPage(t, docQuerier{tracking: off, privacy: `{}`}); csp != renderCSPStrict {
		t.Errorf("switches of a Tag Manager row that is off changed the policy: %s", csp)
	}
}

// Without Tag Manager on, a row Through Tag Manager adds nothing: there is
// no container to load it.
func TestTagsViaGTMRowWithoutTagManagerAddsNothing(t *testing.T) {
	page, csp := tagsPage(t, docQuerier{tracking: ga4ViaGTM, privacy: `{}`})
	if csp != renderCSPStrict {
		t.Errorf("CSP changed without Tag Manager on: %s", csp)
	}
	for _, not := range []string{"hm-tags", "gtag/js"} {
		if strings.Contains(page, not) {
			t.Errorf("page has %q for a row Through Tag Manager", not)
		}
	}
}

func TestTagsViaGTMRowNotInScriptPayload(t *testing.T) {
	body := tagsScriptBody(t, gtmPlusGA4ViaGTM)
	if !strings.Contains(body, `"id":"gtm"`) || strings.Contains(body, `"id":"ga4"`) || strings.Contains(body, "gtag/js") {
		t.Errorf("payload must list only gtm: %.400s", body)
	}
	_, csp := tagsPage(t, docQuerier{tracking: gtmPlusGA4ViaGTM, privacy: `{}`})
	if !strings.Contains(csp, "https://*.google-analytics.com") {
		t.Errorf("CSP lacks the GA4 hosts: %s", csp)
	}
}

func TestTagsPackViaGTMHostsNoScript(t *testing.T) {
	publishPack(t)
	state := `{"vendors":{"gtm":{"enabled":true,"id":"GTM-ABC123"},"acme-pack.acme":{"enabled":true,"via_gtm":true}}}`
	page, csp := tagsPage(t, docQuerier{tracking: state, privacy: `{}`})
	for _, want := range []string{"https://*.acme.example", "wss://*.acme.example"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	for _, not := range []string{"acme-pack", "acme.example/"} {
		if strings.Contains(page, not) {
			t.Errorf("page has %q for a pack row Through Tag Manager", not)
		}
	}
	if body := tagsScriptBody(t, state); strings.Contains(body, "acme") {
		t.Errorf("tags script loads a pack row Through Tag Manager: %.400s", body)
	}
}

func TestTagsGA4PageAndCSPNameOnlyGA4Hosts(t *testing.T) {
	page, csp := tagsPage(t, docQuerier{tracking: ga4Only, privacy: `{}`})
	if !strings.Contains(page, "/theme/assets/hm-tags.js?v=") {
		t.Fatalf("no tag script in page")
	}
	for _, want := range []string{"https://www.googletagmanager.com", "https://*.google-analytics.com", "https://*.google.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	for _, not := range []string{"facebook", "clarity", "tiktok", "hubspot", "crisp", "tawk"} {
		if strings.Contains(csp, not) {
			t.Errorf("CSP names a vendor that is off (%s): %s", not, csp)
		}
	}
	if !strings.Contains(csp, "script-src 'self' 'inline-speculation-rules' https://www.googletagmanager.com") {
		t.Errorf("strict script-src not extended in place: %s", csp)
	}
}

func TestTagsNoneEnabledPageAndCSPEqualBaseline(t *testing.T) {
	basePage, baseCSP := tagsPage(t, docQuerier{tracking: `{}`, privacy: `{}`})
	if strings.Contains(basePage, "hm-tags") || baseCSP != renderCSPStrict {
		t.Fatalf("baseline carries tag output (csp %q)", baseCSP)
	}
	page, csp := tagsPage(t, docQuerier{tracking: `{"vendors":{"ga4":{"enabled":false,"id":"G-ABC123XYZ9"}}}`, privacy: `{}`})
	if uuidRE.ReplaceAllString(page, "ID") != uuidRE.ReplaceAllString(basePage, "ID") || csp != baseCSP {
		t.Errorf("a vendor that is off changed the page (%v) or the CSP (%v)", page != basePage, csp != baseCSP)
	}
}

func TestTagsNoscriptFollowsConsent(t *testing.T) {
	cases := map[string]struct {
		privacy string
		want    bool
	}{
		"banner off":                     {`{}`, true},
		"banner on, marketing asked":     {consentO, false},
		"banner on, marketing not asked": {`{"enabled":true,"categories":["analytics"]}`, false},
	}
	for name, c := range cases {
		page, _ := tagsPage(t, docQuerier{tracking: gtmOnly, privacy: c.privacy})
		got := strings.Contains(page, "<noscript><iframe src=\"https://www.googletagmanager.com/ns.html?id=GTM-ABC123\"")
		if got != c.want {
			t.Errorf("%s: noscript = %v, want %v", name, got, c.want)
		}
		if !strings.Contains(page, "hm-tags.js") {
			t.Errorf("%s: no script tag", name)
		}
	}
}

func TestTagsUnreadableStoreEmitsNothing(t *testing.T) {
	page, csp := tagsPage(t, docQuerier{fail: true})
	if strings.Contains(page, "hm-tags") || csp != renderCSPStrict {
		t.Errorf("unreadable store emitted tag output (csp %q)", csp)
	}
}

func TestTagsRenderHookServesScriptAndNilStoreIsOff(t *testing.T) {
	s := tagsServer(docQuerier{tracking: ga4Only, privacy: `{}`})
	s.installTagsRender()
	t.Cleanup(func() { render.SetTags(nil) })
	e, err := render.New(render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	serve := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, render.AssetPrefix+render.TagsScriptName, nil))
		return rec
	}
	if rec := serve(); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"src":"https://www.googletagmanager.com/gtag/js?id=G-ABC123XYZ9"`) ||
		!strings.Contains(rec.Body.String(), `"member":"hm_member"`) {
		t.Errorf("status %d body %.300s", rec.Code, rec.Body.String())
	}
	(&Server{logger: s.logger}).installTagsRender()
	if rec := serve(); rec.Code != http.StatusNotFound {
		t.Errorf("nil store: status %d, want 404", rec.Code)
	}
}

func TestTagsHashChangesWithSettings(t *testing.T) {
	tagOf := func(raw, privacy string) string {
		page, _ := tagsPage(t, docQuerier{tracking: raw, privacy: privacy})
		i := strings.Index(page, "hm-tags.js?v=")
		return page[i : i+len("hm-tags.js?v=")+12]
	}
	before := tagOf(ga4Only, `{}`)
	if again := tagOf(ga4Only, `{}`); again != before {
		t.Errorf("same settings gave a different hash: %q then %q", before, again)
	}
	if after := tagOf(gtmOnly, `{}`); after == before {
		t.Errorf("hash %q did not change when the tracking IDs changed", before)
	}
	if after := tagOf(ga4Only, consentO); after == before {
		t.Errorf("hash %q did not change when the consent banner was turned on", before)
	}
}

func TestTagsScriptKnowsWhetherTheBannerIsOn(t *testing.T) {
	scriptFor := func(privacy string) string {
		s := tagsServer(docQuerier{tracking: ga4Only, privacy: privacy})
		s.installTagsRender()
		t.Cleanup(func() { render.SetTags(nil) })
		e, err := render.New(render.Options{})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, render.AssetPrefix+render.TagsScriptName, nil))
		return rec.Body.String()
	}
	if got := scriptFor(consentO); !strings.Contains(got, `"consent":true`) {
		t.Errorf("banner on: script lacks consent flag: %.300s", got)
	}
	if got := scriptFor(`{}`); !strings.Contains(got, `"consent":false`) {
		t.Errorf("banner off: script lacks consent=false: %.300s", got)
	}
}

const packDecl = `{"name":"Acme","id":{"label":"Site ID","pattern":"^[0-9]{6,9}$"},"script":"https://static.acme.example/c/acme-{id}.js","hosts":["*.acme.example"],"websockets":true,"category":"analytics"}`

func publishPack(t *testing.T) string {
	t.Helper()
	v, err := tags.ParseDecl("acme-pack", "acme", []byte(packDecl))
	if err != nil {
		t.Fatal(err)
	}
	tags.SetPacks([]tags.PackVendor{{Vendor: v, PluginVersion: "1.0.0"}})
	t.Cleanup(func() { tags.SetPacks(nil) })
	return `{"vendors":{"` + v.ID + `":{"enabled":true,"id":"1234567"}}}`
}

func TestTagsPackHostsOnlyWhileInstalledAndEnabled(t *testing.T) {
	state := publishPack(t)
	page, csp := tagsPage(t, docQuerier{tracking: state, privacy: `{}`})
	if !strings.Contains(page, "hm-tags.js") {
		t.Fatal("no tag script for an enabled pack tag")
	}
	for _, want := range []string{"https://*.acme.example", "wss://*.acme.example"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	e, err := render.New(render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, render.AssetPrefix+render.TagsScriptName, nil))
	if body := rec.Body.String(); !strings.Contains(body, `"boot":"generic"`) || !strings.Contains(body, `"src":"https://static.acme.example/c/acme-1234567.js"`) {
		t.Errorf("config lacks the generic boot or expanded src: %.300s", body)
	}

	// Disabled in settings: hosts gone, page equals baseline.
	off := strings.Replace(state, `"enabled":true`, `"enabled":false`, 1)
	if page, csp := tagsPage(t, docQuerier{tracking: off, privacy: `{}`}); strings.Contains(page, "hm-tags") || csp != renderCSPStrict {
		t.Errorf("a pack tag that is off changed the page or CSP: %s", csp)
	}

	// Uninstalled or blocked pack: the leftover enabled key adds nothing.
	tags.SetPacks(nil)
	if page, csp := tagsPage(t, docQuerier{tracking: state, privacy: `{}`}); strings.Contains(page, "hm-tags") || csp != renderCSPStrict {
		t.Errorf("a removed pack still shapes the page or CSP: %s", csp)
	}
}

func TestTagsPackNoscriptOnlyWithoutBanner(t *testing.T) {
	v, err := tags.ParseDecl("acme-pack", "acme", []byte(strings.Replace(packDecl, `"category"`, `"noscript":"https://static.acme.example/ns.gif?id={id}","category"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	tags.SetPacks([]tags.PackVendor{{Vendor: v, PluginVersion: "1.0.0"}})
	t.Cleanup(func() { tags.SetPacks(nil) })
	state := `{"vendors":{"` + v.ID + `":{"enabled":true,"id":"1234567"}}}`
	if page, _ := tagsPage(t, docQuerier{tracking: state, privacy: `{}`}); !strings.Contains(page, "static.acme.example/ns.gif?id=1234567") {
		t.Error("no noscript image with the banner off")
	}
	if page, _ := tagsPage(t, docQuerier{tracking: state, privacy: consentO}); strings.Contains(page, "ns.gif") {
		t.Error("noscript image shown with the banner on")
	}
}
