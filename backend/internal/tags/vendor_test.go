package tags

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/consent"
)

// samples holds one accepted id per vendor.
var samples = map[string]string{
	"ga4":       "G-ABC123XYZ9",
	"gtm":       "GTM-ABC123",
	"gads":      "AW-123456789",
	"meta":      "123456789012345",
	"clarity":   "k1a2b3c4d5",
	"uet":       "12345678",
	"linkedin":  "1234567",
	"tiktok":    "C1A2B3D4E5F6G7H8I9J0",
	"pinterest": "2612345678901",
	"tawk":      "5f0a1b2c3d4e5f6a7b8c9d0e/1abcdefgh",
	"crisp":     "12345678-1234-1234-1234-123456789abc",
	"hubspot":   "1234567",
	"adsense":   "ca-pub-1234567890123456",
}

func TestThirteenVendorsWithUniqueIDs(t *testing.T) {
	t.Parallel()
	if len(Vendors) != 13 {
		t.Fatalf("vendors = %d, want 13", len(Vendors))
	}
	seen := map[string]bool{}
	for _, v := range Vendors {
		if seen[v.ID] {
			t.Errorf("duplicate vendor id %s", v.ID)
		}
		seen[v.ID] = true
		if got, ok := ByID(v.ID); !ok || got.ID != v.ID {
			t.Errorf("ByID(%s) failed", v.ID)
		}
	}
}

func TestPatternsAcceptSamples(t *testing.T) {
	t.Parallel()
	for _, v := range Vendors {
		if v.Pattern == nil {
			t.Errorf("%s: no pattern", v.ID)
			continue
		}
		s, ok := samples[v.ID]
		if !ok {
			t.Errorf("%s: no sample", v.ID)
			continue
		}
		if !v.ValidID(v.NormalizeID(s)) {
			t.Errorf("%s: sample %q rejected", v.ID, s)
		}
		for _, bad := range []string{"", "x", "G-<script>", s + "\n", " " + s + " x"} {
			if v.ValidID(bad) && bad != s {
				t.Errorf("%s: %q accepted", v.ID, bad)
			}
		}
		if !strings.HasPrefix(v.Pattern.String(), "^") || !strings.HasSuffix(v.Pattern.String(), "$") {
			t.Errorf("%s: pattern %s not anchored", v.ID, v.Pattern)
		}
	}
}

var hostRE = regexp.MustCompile(`^(https|wss)://(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

func TestHostsAreWellFormed(t *testing.T) {
	t.Parallel()
	for _, v := range Vendors {
		for name, list := range map[string][]string{"script": v.Script, "connect": v.Connect, "style": v.Style, "font": v.Font} {
			for _, h := range list {
				if !hostRE.MatchString(h) {
					t.Errorf("%s %s: bad host %q", v.ID, name, h)
				}
				if (name == "script" || name == "style" || name == "font") && strings.HasPrefix(h, "wss://") {
					t.Errorf("%s %s: wss host %q", v.ID, name, h)
				}
			}
		}
		if len(v.Script) == 0 && v.Src != "" {
			t.Errorf("%s: loads a script but allows no script host", v.ID)
		}
	}
}

func TestCategoriesAndTemplates(t *testing.T) {
	t.Parallel()
	ph := regexp.MustCompile(`\{[^}]*\}`)
	for _, v := range Vendors {
		ok := false
		for _, c := range consent.Categories {
			ok = ok || c == v.Category
		}
		if !ok {
			t.Errorf("%s: category %q not in consent.Categories", v.ID, v.Category)
		}
		if v.Boot == "" || v.Label == "" || v.IDLabel == "" {
			t.Errorf("%s: missing boot, label or id label", v.ID)
		}
		for _, tmpl := range []string{v.Src, v.Noscript} {
			for _, m := range ph.FindAllString(tmpl, -1) {
				if m != "{id}" {
					t.Errorf("%s: placeholder %s", v.ID, m)
				}
			}
		}
		if v.Src != "" && !strings.HasPrefix(v.Src, "https://") {
			t.Errorf("%s: Src not https", v.ID)
		}
	}
}

func TestExpandKeepsSlashEscapesRest(t *testing.T) {
	t.Parallel()
	if got := Expand("https://e/{id}", "abc/def"); got != "https://e/abc/def" {
		t.Errorf("got %s", got)
	}
	if got := Expand("https://e/?id={id}", "a b&c"); strings.ContainsAny(got[len("https://e/?id="):], " &") {
		t.Errorf("not escaped: %s", got)
	}
}

// TestGoogleHostsFollowGoogleGuide pins the hosts Google's CSP guide lists for
// its tags (https://developers.google.com/tag-platform/security/guides/csp):
// a Google Analytics hit can go to analytics.google.com itself, which
// *.analytics.google.com does not cover, and the Ads tag loads scripts from
// www.google.com. www.gstatic.com is not in the guide: Ads website call
// conversions (phone number swap) load their scripts from it.
func TestGoogleHostsFollowGoogleGuide(t *testing.T) {
	t.Parallel()
	want := map[string]map[string][]string{
		"ga4": {"connect": {"https://www.googletagmanager.com", "https://*.google-analytics.com", "https://*.google.com"}},
		"gads": {
			"script":  {"https://www.googletagmanager.com", "https://www.googleadservices.com", "https://www.google.com", "https://www.gstatic.com"},
			"connect": {"https://www.googletagmanager.com", "https://www.googleadservices.com", "https://www.google.com", "https://*.doubleclick.net", "https://pagead2.googlesyndication.com"},
		},
	}
	for id, dirs := range want {
		v, ok := ByID(id)
		if !ok {
			t.Fatalf("no vendor %s", id)
		}
		for dir, hosts := range dirs {
			have := v.Script
			if dir == "connect" {
				have = v.Connect
			}
			for _, h := range hosts {
				if !covered(h, have) {
					t.Errorf("%s %s lacks %s", id, dir, h)
				}
			}
		}
	}
}

// TestTagManagerAllowsContainerAndPreviewHosts keeps the Tag Manager row to the
// container and Preview mode hosts of Google's CSP guide: tags inside a
// container get their hosts from their own row, Through Tag Manager.
func TestTagManagerAllowsContainerAndPreviewHosts(t *testing.T) {
	t.Parallel()
	s := Settings{Vendors: map[string]VendorState{"gtm": {Enabled: true, ID: "GTM-ABC123"}}}
	h := s.Hosts()
	want := Hosts{
		Script:  []string{"https://tagmanager.google.com", "https://www.googletagmanager.com"},
		Connect: []string{"https://www.google.com", "https://www.googletagmanager.com"},
		Style:   []string{"https://fonts.googleapis.com", "https://tagmanager.google.com", "https://www.googletagmanager.com"},
		Font:    []string{"https://fonts.gstatic.com"},
	}
	if !slices.Equal(h.Script, want.Script) || !slices.Equal(h.Connect, want.Connect) || !slices.Equal(h.Style, want.Style) ||
		!slices.Equal(h.Font, want.Font) || len(h.ScriptKeywords) != 0 {
		t.Errorf("hosts = %+v, want %+v", h, want)
	}
	for _, not := range []string{"google-analytics.com", "doubleclick.net", "googleadservices.com"} {
		if slices.ContainsFunc(h.Connect, func(o string) bool { return strings.Contains(o, not) }) {
			t.Errorf("Tag Manager alone allows %s", not)
		}
	}
}

// The Custom HTML and Custom JavaScript switches add their keyword only while
// the Tag Manager row is on, and only on that row.
func TestTagManagerSwitchesAddKeywords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		set  Settings
		want []string
	}{
		{"both on", Settings{Vendors: map[string]VendorState{"gtm": {Enabled: true, ID: "GTM-ABC123", CustomHTML: true, CustomJS: true}}},
			[]string{KeywordUnsafeEval, KeywordUnsafeInline}},
		{"html only", Settings{Vendors: map[string]VendorState{"gtm": {Enabled: true, ID: "GTM-ABC123", CustomHTML: true}}},
			[]string{KeywordUnsafeInline}},
		{"row off", Settings{Vendors: map[string]VendorState{"gtm": {ID: "GTM-ABC123", CustomHTML: true, CustomJS: true}}}, nil},
		{"row without id", Settings{Vendors: map[string]VendorState{"gtm": {Enabled: true, CustomJS: true}}}, nil},
		{"other row", Settings{Vendors: map[string]VendorState{"ga4": {Enabled: true, ID: "G-ABC123XYZ9", CustomHTML: true, CustomJS: true}}}, nil},
	} {
		got := tc.set.Hosts().ScriptKeywords
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: keywords = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestExtraHostsNormalizeValidateAndAllow(t *testing.T) {
	t.Parallel()
	s := Settings{ExtraHosts: []string{" HTTPS://Widget.Example.com/ ", "*.cdn.example.net", "widget.example.com", ""},
		Vendors: map[string]VendorState{"gtm": {Enabled: true, ID: "GTM-ABC123"}}}
	if got, want := s.Normalize().ExtraHosts, []string{"widget.example.com", "*.cdn.example.net"}; !slices.Equal(got, want) {
		t.Fatalf("normalized = %v, want %v", got, want)
	}
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("valid hosts refused: %v", errs)
	}
	h := s.Hosts()
	for _, o := range []string{"https://widget.example.com", "https://*.cdn.example.net"} {
		if !slices.Contains(h.Script, o) || !slices.Contains(h.Connect, o) {
			t.Errorf("extra host %s not in script and connect: %+v", o, h)
		}
	}
	off := Settings{ExtraHosts: s.ExtraHosts, Vendors: map[string]VendorState{"gtm": {ID: "GTM-ABC123"}}}
	if h := off.Hosts(); slices.Contains(h.Script, "https://widget.example.com") {
		t.Error("extra hosts reach the policy while Tag Manager is off")
	}
	for _, bad := range [][]string{{"*"}, {"*.com"}, {"example.com/path"}, {"'unsafe-inline'"}, {"http://example.com"}} {
		errs := Settings{ExtraHosts: bad}.Validate()
		if len(errs) != 1 || errs[0].Field != ExtraHostsField {
			t.Errorf("%v: errs = %v, want one extra_hosts error", bad, errs)
		}
		if h := (Settings{ExtraHosts: bad}).Hosts(); len(h.Script)+len(h.Connect) != 0 {
			t.Errorf("%v: invalid host reached the policy: %+v", bad, h)
		}
	}
	many := make([]string, MaxExtraHosts+1)
	for i := range many {
		many[i] = fmt.Sprintf("h%d.example.com", i)
	}
	if errs := (Settings{ExtraHosts: many}).Validate(); len(errs) != 1 {
		t.Errorf("too many hosts: errs = %v", errs)
	}
}

// covered reports whether origin ("https://host" or "https://*.name") is
// allowed by one of origins, under the same scheme: an exact match, or a
// wildcard origin that covers it (CSP: "*.a.b" covers any subdomain of a.b).
func covered(origin string, origins []string) bool {
	scheme, host, _ := strings.Cut(origin, "://")
	for _, o := range origins {
		s, h, _ := strings.Cut(o, "://")
		if s != scheme {
			continue
		}
		if h == host {
			return true
		}
		if suffix, ok := strings.CutPrefix(h, "*"); ok && strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return true
		}
	}
	return false
}

// TestVendorHostsNotRedundant keeps each directive's host list free of
// entries another entry in the same list already covers (www.google.com next
// to *.google.com), so the policy and the admin host list stay short. It
// covers the Google rows; other rows still carry a few such entries.
func TestVendorHostsNotRedundant(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"ga4", "gtm", "gads"} {
		v, _ := ByID(id)
		for dir, list := range map[string][]string{"script": v.Script, "connect": v.Connect} {
			for i, h := range list {
				rest := slices.Delete(slices.Clone(list), i, i+1)
				if covered(h, rest) {
					t.Errorf("%s %s: %s is covered by another entry", v.ID, dir, h)
				}
			}
		}
	}
}
