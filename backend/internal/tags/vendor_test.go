package tags

import (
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
				if !slices.Contains(have, h) {
					t.Errorf("%s %s lacks %s", id, dir, h)
				}
			}
		}
	}
}

// TestTagManagerCoversGoogleTags keeps the Tag Manager row's hosts a superset of
// the GA4 and Google Ads rows, so Google tags inside a container work without
// turning those rows on (which would load a second copy).
func TestTagManagerCoversGoogleTags(t *testing.T) {
	t.Parallel()
	gtm, _ := ByID("gtm")
	for _, id := range []string{"ga4", "gads"} {
		v, _ := ByID(id)
		for _, h := range v.Script {
			if !slices.Contains(gtm.Script, h) {
				t.Errorf("gtm script lacks %s (from %s)", h, id)
			}
		}
		for _, h := range v.Connect {
			if !slices.Contains(gtm.Connect, h) {
				t.Errorf("gtm connect lacks %s (from %s)", h, id)
			}
		}
	}
}
