package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/tags"
)

type fakeTracking struct {
	set   tags.Settings
	saves int
}

func (f *fakeTracking) Get(context.Context) (tags.Settings, error) { return f.set, nil }
func (f *fakeTracking) Save(_ context.Context, s tags.Settings) error {
	s = s.Normalize()
	if errs := s.Validate(); len(errs) > 0 {
		return &tags.ValidationError{Errors: errs}
	}
	f.set = s
	f.saves++
	return nil
}

func newTrackingRig(t *testing.T) (*seoRig, *fakeTracking) {
	t.Helper()
	s := newSEORig(t, newFakeSEO())
	f := &fakeTracking{set: tags.Defaults()}
	s.a.deps.Tracking = f
	return s, f
}

func TestTrackingPageGoldenDefault(t *testing.T) {
	s, _ := newTrackingRig(t)
	body := s.get(t, "/admin/settings/tracking")
	for _, v := range tags.Vendors {
		if !strings.Contains(body, `id="tracking-`+v.ID+`"`) || !strings.Contains(body, `href="/admin/settings/tracking/tags/`+v.ID+`"`) || !strings.Contains(body, `id="tracking-`+v.ID+`-id"`) {
			t.Errorf("vendor %s has no card, tag page link or drawer field", v.ID)
		}
	}
	if !strings.Contains(body, "Skip tags for signed-in users") || !strings.Contains(body, `href="/admin/settings/privacy">Cookie consent</a>`) || strings.Contains(body, "Moved into core") {
		t.Error("All tags card wrong or a notice shows by default")
	}
	compareGolden(t, "pages/settings-tracking.html", normalizePage(body))
}

// Ad platform tags that wait for analytics consent are still filed under ads.
func TestTrackingGroupsByKindOfTag(t *testing.T) {
	s, _ := newTrackingRig(t)
	body := s.get(t, "/admin/settings/tracking")
	ads := strings.Index(body, ">Ads and marketing<")
	chat := strings.Index(body, ">Chat and support<")
	if ads < 0 || chat < 0 {
		t.Fatal("group headings missing")
	}
	for _, id := range []string{"uet", "linkedin"} {
		if i := strings.Index(body, `id="tracking-`+id+`"`); i < ads || i > chat {
			t.Errorf("%s is not under Ads and marketing", id)
		}
	}
	if i := strings.Index(body, `id="tracking-clarity"`); i > ads {
		t.Error("clarity left Analytics")
	}
}

func TestTrackingPageGoldenGA4OnWithNotice(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["ga4"] = tags.VendorState{Enabled: true, ID: "G-ABC123XYZ9"}
	f.set.MovedFrom = []string{"gtm", "google-analytics"}
	s.a.deps.LegacyTrackingPlugins = func(context.Context) []string { return []string{"gtm"} }
	body := s.get(t, "/admin/settings/tracking")
	for _, want := range []string{"Moved into core", "Google Tag Manager and Google Analytics plugins were replaced", "An old tracking plugin is still installed", `value="G-ABC123XYZ9"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	compareGolden(t, "pages/settings-tracking-ga4-notice.html", normalizePage(body))
}

func TestTrackingSaveAuditsIdsOnlyAndClearsCache(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["gtm"] = tags.VendorState{Enabled: true, ID: "GTM-OLD123"}
	form := url.Values{
		"exclude_signed_in": {"false"},
		"ga4_present":       {"1"}, "ga4_enabled": {"true"}, "ga4_id": {" g-abc123xyz9 "},
		"gtm_present": {"1"}, "gtm_enabled": {"true"}, "gtm_id": {"GTM-NEW456"},
		"meta_present": {"1"}, "meta_enabled": {"false"}, "meta_id": {""},
	}
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", form, nil)
	if rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	if f.set.ExcludeSignedIn || f.set.Vendors["ga4"].ID != "G-ABC123XYZ9" || !f.set.Vendors["ga4"].Enabled || f.set.Vendors["gtm"].ID != "GTM-NEW456" {
		t.Errorf("saved = %+v", f.set)
	}
	if s.flushed != 1 {
		t.Errorf("page cache cleared %d times, want 1", s.flushed)
	}
	if len(s.events) != 1 || s.events[0].Action != "tracking.settings" || s.events[0].Target != "tracking" {
		t.Fatalf("audit = %+v", s.events)
	}
	raw, _ := jsonx.Marshal(s.events[0].Detail)
	if got := string(raw); got != `{"changed":["gtm"],"disabled":[],"enabled":["ga4"],"exclude_signed_in":false}` {
		t.Errorf("audit detail = %s", got)
	}
	if strings.Contains(string(raw), "G-ABC") || strings.Contains(string(raw), "GTM-") {
		t.Error("audit detail carries an id")
	}
}

func TestTrackingPostKeepsVendorsNotCarried(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["ga4"] = tags.VendorState{Enabled: true, ID: "G-ABC123XYZ9"}
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{"exclude_signed_in": {"true"}}, nil)
	if rec.Code != 303 || !f.set.Vendors["ga4"].Enabled {
		t.Fatalf("status %d, ga4 = %+v", rec.Code, f.set.Vendors["ga4"])
	}
}

func TestTrackingSaveRejectsInvalidIDNothingSaved(t *testing.T) {
	s, f := newTrackingRig(t)
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{
		"ga4_present": {"1"}, "ga4_enabled": {"true"}, "ga4_id": {"UA-123"},
	}, nil)
	if rec.Code != 422 {
		t.Fatalf("status %d, want 422", rec.Code)
	}
	if f.saves != 0 || s.flushed != 0 || len(s.events) != 0 {
		t.Error("an invalid post saved, audited or cleared the cache")
	}
	body := rec.Body.String()
	for _, want := range []string{`href="#tracking-ga4-id"`, `id="tracking-ga4-id-error"`, `aria-invalid="true"`, `value="UA-123"`, ">Turn on<"} {
		if !strings.Contains(body, want) {
			t.Errorf("response lacks %q", want)
		}
	}
	if strings.Contains(body, ">Save<") {
		t.Error("a tag that was off offers Save instead of Turn on after a bad id")
	}
}

// The error page is the failing tag's own page and lists only its fields.
func TestTrackingSaveErrorShowsTheFailingTagOnly(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["gads"] = tags.VendorState{Enabled: true, ID: "AW-123456789"}
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{
		"gads_present": {"1"}, "gads_enabled": {"true"}, "gads_id": {"AW-123456789"}, "gads_aux": {"bad label"},
	}, nil)
	body := rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, `href="#tracking-gads-aux"`) || !strings.Contains(body, ">Save<") {
		t.Fatalf("status %d; want the Google Ads page with the label error and Save", rec.Code)
	}
	if strings.Contains(body, `id="tracking-ga4-id"`) {
		t.Error("the error page shows other tags")
	}
}

func TestTrackingTagPage(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["meta"] = tags.VendorState{ID: "123456789012345"}
	body := s.get(t, "/admin/settings/tracking/tags/meta")
	for _, want := range []string{"Meta Pixel", `value="123456789012345"`, "connect.facebook.net", ">Turn on<", `href="/admin/settings/tracking"`} {
		if !strings.Contains(body, want) {
			t.Errorf("tag page lacks %q", want)
		}
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("tag page a11y: %v", issues)
	}
	if rec := s.do("GET", "/admin/settings/tracking/tags/nope", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown tag = %d, want 404", rec.Code)
	}
	if rec := s.do("GET", "/admin/settings/tracking/tags/meta", "editor-token", nil, nil); rec.Code == 200 {
		t.Error("an editor can open a tag page")
	}
}

// A card's one-click toggle posts no id; the stored id stays.
func TestTrackingToggleKeepsTheID(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["meta"] = tags.VendorState{Enabled: true, ID: "123456789012345"}
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{"meta_present": {"1"}, "meta_enabled": {"false"}}, nil)
	if rec.Code != 303 {
		t.Fatalf("status %d", rec.Code)
	}
	if st := f.set.Vendors["meta"]; st.Enabled || st.ID != "123456789012345" {
		t.Errorf("meta = %+v, want off with its id kept", st)
	}
	s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{"meta_present": {"1"}, "meta_enabled": {"true"}}, nil)
	if st := f.set.Vendors["meta"]; !st.Enabled || st.ID != "123456789012345" {
		t.Errorf("meta = %+v, want on with its id kept", st)
	}
}

// The switch posts a checkbox then a hidden "false": the first value wins.
func TestTrackingViaGTMSaveWithoutID(t *testing.T) {
	s, f := newTrackingRig(t)
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{
		"ga4_present": {"1"}, "ga4_enabled": {"true"}, "ga4_id": {""}, "ga4_via_gtm": {"true", "false"},
	}, nil)
	if rec.Code != 303 {
		t.Fatalf("status %d", rec.Code)
	}
	if st := f.set.Vendors["ga4"]; st != (tags.VendorState{Enabled: true, ViaGTM: true}) {
		t.Errorf("ga4 = %+v, want on Through Tag Manager with no id", st)
	}
}

// A card's one-click toggle posts no switch, so the stored one stays; the
// drawer post with the switch unchecked clears it.
func TestTrackingToggleKeepsViaGTM(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["ga4"] = tags.VendorState{Enabled: true, ViaGTM: true}
	s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{"ga4_present": {"1"}, "ga4_enabled": {"false"}}, nil)
	if st := f.set.Vendors["ga4"]; st.Enabled || !st.ViaGTM {
		t.Errorf("ga4 = %+v, want off with the switch kept", st)
	}
	s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{"ga4_present": {"1"}, "ga4_enabled": {"true"}}, nil)
	if st := f.set.Vendors["ga4"]; !st.Enabled || !st.ViaGTM {
		t.Errorf("ga4 = %+v, want on with the switch kept", st)
	}
	s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{
		"ga4_present": {"1"}, "ga4_enabled": {"true"}, "ga4_id": {"G-ABC123XYZ9"}, "ga4_via_gtm": {"false"},
	}, nil)
	if st := f.set.Vendors["ga4"]; st != (tags.VendorState{Enabled: true, ID: "G-ABC123XYZ9"}) {
		t.Errorf("ga4 = %+v, want the switch cleared", st)
	}
}

// A migrated row is on Through Tag Manager with no ID: its card must still
// show the state and offer Turn off, not Set up.
func TestTrackingCardOnThroughTagManagerWithoutID(t *testing.T) {
	card := func(body string) string {
		start := strings.Index(body, `id="tracking-ga4"`)
		if start < 0 {
			t.Fatal("no ga4 card")
		}
		end := strings.Index(body[start:], "</article>")
		if end < 0 {
			t.Fatal("ga4 card not closed")
		}
		return body[start : start+end]
	}
	for _, c := range []struct {
		enabled     bool
		has, hasNot []string
	}{
		{true, []string{">On<", "Runs in Tag Manager</span></p>", "Turn off Google Analytics 4"}, []string{"Set up Google Analytics 4"}},
		{false, []string{">Off<", "Runs in Tag Manager</span></p>", "Turn on Google Analytics 4"}, []string{"Set up Google Analytics 4"}},
	} {
		s, f := newTrackingRig(t)
		f.set.Vendors["ga4"] = tags.VendorState{Enabled: c.enabled, ViaGTM: true}
		got := card(s.get(t, "/admin/settings/tracking"))
		for _, w := range c.has {
			if !strings.Contains(got, w) {
				t.Errorf("enabled=%v: ga4 card lacks %q:\n%s", c.enabled, w, got)
			}
		}
		for _, w := range c.hasNot {
			if strings.Contains(got, w) {
				t.Errorf("enabled=%v: ga4 card has %q", c.enabled, w)
			}
		}
	}
}

func TestTrackingViaGTMIgnoredForTagManager(t *testing.T) {
	s, f := newTrackingRig(t)
	s.do("POST", "/admin/settings/tracking", "owner-token", url.Values{
		"gtm_present": {"1"}, "gtm_enabled": {"true"}, "gtm_id": {"GTM-ABC123"}, "gtm_via_gtm": {"true", "false"},
	}, nil)
	if st := f.set.Vendors["gtm"]; st != (tags.VendorState{Enabled: true, ID: "GTM-ABC123"}) {
		t.Errorf("gtm = %+v, want no via_gtm", st)
	}
}

func TestTrackingDiffCountsTheSwitch(t *testing.T) {
	before := tags.Settings{Vendors: map[string]tags.VendorState{"ga4": {Enabled: true, ID: "G-ABC123XYZ9"}}}
	after := tags.Settings{Vendors: map[string]tags.VendorState{"ga4": {Enabled: true, ID: "G-ABC123XYZ9", ViaGTM: true}}}
	if en, dis, ch := trackingDiff(before, after); len(en)+len(dis) != 0 || len(ch) != 1 || ch[0] != "ga4" {
		t.Errorf("diff = %v %v %v, want ga4 changed", en, dis, ch)
	}
}

func TestTrackingSavedFlash(t *testing.T) {
	for _, c := range []struct {
		en, dis, ch []string
		next        tags.Settings
		want        string
	}{
		{[]string{"ga4"}, nil, nil, tags.Settings{}, "Google Analytics 4 is on. It loads after a visitor accepts cookies."},
		{[]string{"ga4"}, nil, nil, tags.Settings{Vendors: map[string]tags.VendorState{"ga4": {Enabled: true, ViaGTM: true}}}, "Google Analytics 4 is on through Tag Manager. Its hosts are allowed; your container loads it."},
		{nil, []string{"meta"}, nil, tags.Settings{}, "Meta Pixel is off."},
		{nil, nil, []string{"gtm"}, tags.Settings{}, "Google Tag Manager saved."},
		{[]string{"ga4"}, []string{"meta"}, nil, tags.Settings{}, "Tracking settings saved."},
		{nil, nil, nil, tags.Settings{}, "Tracking settings saved."},
	} {
		if got := trackingSavedFlash(c.en, c.dis, c.ch, c.next); got != c.want {
			t.Errorf("flash(%v,%v,%v) = %q, want %q", c.en, c.dis, c.ch, got, c.want)
		}
	}
}

func TestTrackingDismissNoticeAudits(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.MovedFrom = []string{"gtm"}
	rec := s.do("POST", "/admin/settings/tracking/notice", "owner-token", url.Values{}, nil)
	if rec.Code != 303 || !f.set.NoticeDismissed {
		t.Fatalf("status %d, dismissed %v", rec.Code, f.set.NoticeDismissed)
	}
	// The redirect must not activate a copy of the page prerendered (on hover)
	// before the dismissal, which still shows the notice.
	if got := rec.Header().Get("Clear-Site-Data"); got != `"prefetchCache", "prerenderCache"` {
		t.Errorf("Clear-Site-Data = %q", got)
	}
	if len(s.events) != 1 || s.events[0].Action != "tracking.notice_dismiss" {
		t.Errorf("audit = %+v", s.events)
	}
	if body := s.get(t, "/admin/settings/tracking"); strings.Contains(body, "Moved into core") {
		t.Error("dismissed notice still shows")
	}
	// A second dismissal is a quiet no-op.
	s.do("POST", "/admin/settings/tracking/notice", "owner-token", url.Values{}, nil)
	if len(s.events) != 1 {
		t.Errorf("second dismissal audited: %+v", s.events)
	}
}

func TestTrackingOwnerOnlyAndUnavailable(t *testing.T) {
	s, _ := newTrackingRig(t)
	for _, m := range []string{"GET", "POST"} {
		if rec := s.do(m, "/admin/settings/tracking", "editor-token", url.Values{}, nil); rec.Code == 200 || rec.Code == 303 {
			t.Errorf("an editor can %s the tracking page: %d", m, rec.Code)
		}
	}
	s.a.deps.Tracking = nil
	if rec := s.do("GET", "/admin/settings/tracking", "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("no service: status %d, want 503", rec.Code)
	}
}

func TestTrackingAdSenseLinksToTheAdsTxtTab(t *testing.T) {
	s, f := newTrackingRig(t)
	if body := s.get(t, "/admin/settings/tracking"); !strings.Contains(body, `href="/admin/settings/seo/ads-txt"`) {
		t.Error("no plain ads.txt link without a saved AdSense id")
	}
	f.set.Vendors["adsense"] = tags.VendorState{Enabled: true, ID: "ca-pub-1234567890"}
	if body := s.get(t, "/admin/settings/tracking"); !strings.Contains(body, `href="/admin/settings/seo/ads-txt?add=pub-1234567890"`) {
		t.Error("the ads.txt link does not carry the publisher id")
	}
}

func TestTrackingWarnsWhenAnEnabledTagsCategoryIsNotAsked(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["gtm"] = tags.VendorState{Enabled: true, ID: "GTM-ABC123"}
	f.set.Vendors["ga4"] = tags.VendorState{Enabled: true, ID: "G-ABC123XYZ9"}
	s.a.deps.TrackingNeverLoads = func(context.Context) func(string) bool {
		return func(category string) bool { return category == "marketing" }
	}
	body := s.get(t, "/admin/settings/tracking")
	if !strings.Contains(body, "Some tags will never load") || !strings.Contains(body, "Google Tag Manager") {
		t.Errorf("no warning for the unasked marketing tag")
	}
	s.a.deps.TrackingNeverLoads = func(context.Context) func(string) bool { return func(string) bool { return false } }
	if strings.Contains(s.get(t, "/admin/settings/tracking"), "Some tags will never load") {
		t.Errorf("warned although every category is asked")
	}
}

// The Tag Manager form carries the Custom HTML and Custom JavaScript switches;
// no other tag's form does, and a save stores them on the Tag Manager row.
func TestTrackingTagManagerSwitchesSave(t *testing.T) {
	s, f := newTrackingRig(t)
	body := s.get(t, "/admin/settings/tracking/tags/gtm")
	for _, want := range []string{`name="gtm_custom_html"`, `name="gtm_custom_js"`, "Allow Custom HTML tags", "Allow Custom JavaScript variables"} {
		if !strings.Contains(body, want) {
			t.Errorf("Tag Manager page lacks %q", want)
		}
	}
	if ga4 := s.get(t, "/admin/settings/tracking/tags/ga4"); strings.Contains(ga4, "custom_html") {
		t.Error("the GA4 page offers the Custom HTML switch")
	}
	form := url.Values{
		"gtm_present": {"1"}, "gtm_enabled": {"true"}, "gtm_id": {"GTM-ABC123"},
		"gtm_custom_html": {"true", "false"}, "gtm_custom_js": {"false"},
		"ga4_present": {"1"}, "ga4_enabled": {"true"}, "ga4_id": {"G-ABC123XYZ9"}, "ga4_custom_html": {"true"},
	}
	if rec := s.do("POST", "/admin/settings/tracking", "owner-token", form, nil); rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	if gtm := f.set.Vendors["gtm"]; !gtm.CustomHTML || gtm.CustomJS {
		t.Errorf("gtm = %+v, want Custom HTML on and Custom JavaScript off", gtm)
	}
	if f.set.Vendors["ga4"].CustomHTML {
		t.Error("a GA4 row stored the Tag Manager switch")
	}
	if page := s.get(t, "/admin/settings/tracking/tags/gtm"); !strings.Contains(page, "unsafe-inline") {
		t.Error("the Tag Manager page does not list 'unsafe-inline' under Allows")
	}
}

func TestTrackingExtraHostsSaveAndError(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["gtm"] = tags.VendorState{Enabled: true, ID: "GTM-ABC123"}
	form := url.Values{"gtm_present": {"1"}, "gtm_enabled": {"true"}, "extra_hosts": {"Widget.Example.com\n https://*.cdn.example.net/ "}}
	if rec := s.do("POST", "/admin/settings/tracking", "owner-token", form, nil); rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(f.set.ExtraHosts, ","); got != "widget.example.com,*.cdn.example.net" {
		t.Errorf("extra hosts = %q", got)
	}
	if body := s.get(t, "/admin/settings/tracking/tags/gtm"); !strings.Contains(body, "widget.example.com\n*.cdn.example.net</textarea>") {
		t.Error("the Tag Manager page does not show the stored extra hosts")
	}

	form.Set("extra_hosts", "example.com/path")
	rec := s.do("POST", "/admin/settings/tracking", "owner-token", form, nil)
	if rec.Code != 422 {
		t.Fatalf("bad host = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `href="#tracking-extra-hosts"`) || !strings.Contains(body, "is not a host") || !strings.Contains(body, `name="gtm_runs"`) {
		t.Error("the error is not shown on the Tag Manager form, linked to Extra hosts")
	}
	if got := strings.Join(f.set.ExtraHosts, ","); got != "widget.example.com,*.cdn.example.net" {
		t.Errorf("a refused save changed the stored hosts: %q", got)
	}
}

// Before Tag Manager is first set up, its form ticks Google Analytics 4,
// Google Ads and Custom HTML tags; afterwards it shows what is stored.
func TestTrackingTagManagerFormDefaults(t *testing.T) {
	s, f := newTrackingRig(t)
	body := s.get(t, "/admin/settings/tracking/tags/gtm")
	for _, id := range []string{"tracking-gtm-runs-ga4", "tracking-gtm-runs-gads", "tracking-gtm-custom-html"} {
		if !checked(body, id) {
			t.Errorf("fresh form: %s not ticked", id)
		}
	}
	for _, id := range []string{"tracking-gtm-runs-meta", "tracking-gtm-custom-js"} {
		if checked(body, id) {
			t.Errorf("fresh form: %s ticked", id)
		}
	}
	if strings.Contains(body, "tracking-gtm-runs-gtm") {
		t.Error("Tag Manager lists itself")
	}

	f.set.Vendors["gtm"] = tags.VendorState{Enabled: true, ID: "GTM-ABC123"}
	f.set.Vendors["meta"] = tags.VendorState{Enabled: true, ViaGTM: true}
	body = s.get(t, "/admin/settings/tracking/tags/gtm")
	if !checked(body, "tracking-gtm-runs-meta") || checked(body, "tracking-gtm-runs-ga4") || checked(body, "tracking-gtm-custom-html") {
		t.Error("a set-up Tag Manager form does not show the stored choices")
	}
}

// checked reports whether the input with this id carries the checked attribute.
func checked(body, id string) bool {
	i := strings.Index(body, `id="`+id+`"`)
	if i < 0 {
		return false
	}
	start := strings.LastIndex(body[:i], "<input")
	end := i + strings.Index(body[i:], ">")
	return strings.Contains(body[start:end], " checked")
}

// The Tag Manager form's list turns ticked tags on Through Tag Manager (also
// one that loaded directly), turns unticked ones it ran off, and leaves tags
// loaded directly and not ticked alone.
func TestTrackingTagManagerRunsSave(t *testing.T) {
	s, f := newTrackingRig(t)
	f.set.Vendors["ga4"] = tags.VendorState{Enabled: true, ID: "G-ABC123XYZ9"}
	f.set.Vendors["meta"] = tags.VendorState{Enabled: true, ViaGTM: true}
	f.set.Vendors["clarity"] = tags.VendorState{Enabled: true, ID: "k1a2b3c4d5"}
	form := url.Values{"gtm_present": {"1"}, "gtm_enabled": {"true"}, "gtm_id": {"GTM-ABC123"},
		"gtm_runs_present": {"1"}, "gtm_runs": {"ga4", "gads"}}
	if rec := s.do("POST", "/admin/settings/tracking", "owner-token", form, nil); rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	v := f.set.Vendors
	if !v["ga4"].Enabled || !v["ga4"].ViaGTM || v["ga4"].ID != "G-ABC123XYZ9" {
		t.Errorf("ga4 = %+v, want on Through Tag Manager with its id kept", v["ga4"])
	}
	if !v["gads"].Enabled || !v["gads"].ViaGTM {
		t.Errorf("gads = %+v, want on Through Tag Manager", v["gads"])
	}
	if v["meta"].Enabled || v["meta"].ViaGTM {
		t.Errorf("meta = %+v, want off", v["meta"])
	}
	if !v["clarity"].Enabled || v["clarity"].ViaGTM {
		t.Errorf("clarity = %+v, want still loaded directly", v["clarity"])
	}
	card := s.get(t, "/admin/settings/tracking/tags/gads")
	if strings.Contains(card, `id="tracking-gads-id"`) || !strings.Contains(card, "Runs in your Tag Manager container") {
		t.Error("a tag the container runs still shows its ID field")
	}
}
