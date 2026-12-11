package tags

import (
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestDefaultsAreOffAndValid(t *testing.T) {
	t.Parallel()
	d := Defaults()
	if !d.ExcludeSignedIn || len(d.Enabled()) != 0 || len(d.Validate()) != 0 {
		t.Fatalf("defaults = %+v", d)
	}
}

func TestDecodeOlderRows(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "{}", `{"vendors":null}`} {
		s, err := Decode([]byte(raw))
		if err != nil || !s.ExcludeSignedIn || s.Vendors == nil {
			t.Errorf("Decode(%q) = %+v, %v", raw, s, err)
		}
	}
	s, _ := Decode([]byte(`{"exclude_signed_in":false,"vendors":{"ga4":{"enabled":true,"id":"G-ABC123XYZ9"}}}`))
	if s.ExcludeSignedIn || len(s.Enabled()) != 1 {
		t.Errorf("decoded = %+v", s)
	}
	if _, err := Decode([]byte("{")); err == nil {
		t.Error("bad json accepted")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	cases := map[string]Settings{
		"ga4":      {Vendors: map[string]VendorState{"ga4": {Enabled: true, ID: "UA-1"}}},
		"gtm":      {Vendors: map[string]VendorState{"gtm": {Enabled: true}}},
		"gads.aux": {Vendors: map[string]VendorState{"gads": {Enabled: true, ID: "AW-123456789", Aux: "a b"}}},
		"nope":     {Vendors: map[string]VendorState{"nope": {Enabled: true, ID: "1"}}},
		"meta":     {Vendors: map[string]VendorState{"meta": {ID: "abc"}}}, // disabled but malformed
	}
	for field, s := range cases {
		errs := s.Validate()
		if len(errs) != 1 || errs[0].Field != field {
			t.Errorf("%s: errs = %v", field, errs)
		}
	}
	ok := Settings{Vendors: map[string]VendorState{
		"ga4":      {Enabled: true, ID: " g-abc123xyz9 "},
		"gtm":      {ID: ""},
		"linkedin": {Enabled: true, ID: "12345", Aux: "1234"},
		"meta":     {Enabled: true, ViaGTM: true}, // Through Tag Manager: no ID needed
		"gads":     {Enabled: true, ViaGTM: true, ID: "AW-123456789"},
	}}
	if errs := ok.Validate(); len(errs) != 0 {
		t.Errorf("valid settings rejected: %v", errs)
	}
}

func TestViaGTMIgnoredOnTagManagerRow(t *testing.T) {
	t.Parallel()
	s := Settings{Vendors: map[string]VendorState{"gtm": {Enabled: true, ViaGTM: true}}}
	if got := s.Normalize().Vendors["gtm"].ViaGTM; got {
		t.Errorf("Normalize kept via_gtm on the Tag Manager row")
	}
	if errs := s.Validate(); len(errs) != 1 || errs[0].Field != "gtm" {
		t.Errorf("errs = %v, want the missing container id", errs)
	}
	if ViaGTMAllowed("gtm") || !ViaGTMAllowed("ga4") {
		t.Errorf("ViaGTMAllowed wrong")
	}
}

func TestViaGTMOmittedWhenOff(t *testing.T) {
	t.Parallel()
	raw, err := jsonx.Marshal(VendorState{Enabled: true, ID: "G-ABC123XYZ9"})
	if err != nil || strings.Contains(string(raw), "via_gtm") {
		t.Fatalf("marshal = %s, %v", raw, err)
	}
	s, err := Decode([]byte(`{"vendors":{"ga4":{"enabled":true,"id":"","via_gtm":true}}}`))
	if err != nil || s.Vendors["ga4"] != (VendorState{Enabled: true, ViaGTM: true}) {
		t.Fatalf("decode = %+v, %v", s, err)
	}
	out, err := jsonx.Marshal(s.Vendors["ga4"])
	if err != nil || string(out) != `{"enabled":true,"id":"","via_gtm":true}` {
		t.Errorf("round trip = %s, %v", out, err)
	}
}

func TestEnabledOrderAndNormalizedIDs(t *testing.T) {
	t.Parallel()
	s := Settings{Vendors: map[string]VendorState{
		"meta": {Enabled: true, ID: "123456789012345"},
		"ga4":  {Enabled: true, ID: " g-abc123xyz9"},
		"gtm":  {Enabled: false, ID: "GTM-ABC123"},
		"uet":  {Enabled: true},
	}}
	en := s.Enabled()
	if len(en) != 2 || en[0].ID != "ga4" || en[1].ID != "meta" || en[0].ValueID != "G-ABC123XYZ9" {
		t.Fatalf("enabled = %+v", en)
	}
}

func TestHostsMergeOnlyEnabled(t *testing.T) {
	t.Parallel()
	s := Settings{Vendors: map[string]VendorState{
		"ga4":  {Enabled: true, ID: "G-ABC123XYZ9"},
		"gads": {Enabled: true, ID: "AW-123456789"},
		"meta": {Enabled: false, ID: "123456789012345"},
	}}
	h := s.Hosts()
	n := 0
	for _, x := range h.Script {
		if x == "https://www.googletagmanager.com" {
			n++
		}
		if x == "https://connect.facebook.net" {
			t.Error("disabled vendor host present")
		}
	}
	if n != 1 {
		t.Errorf("gtm host listed %d times: %v", n, h.Script)
	}
	if got := (Defaults()).Hosts(); len(got.Script)+len(got.Connect) != 0 {
		t.Errorf("defaults hosts = %+v", got)
	}
}

// A stored key of a pack that is not live (off, blocked, unreadable, not yet
// reconciled) must not block saving the page and must survive it, so its id
// and switch are still there when the pack comes back. A dot-free unknown key
// is still an error.
func TestNotLivePackKeyIsKeptNotRejected(t *testing.T) {
	s := Settings{Vendors: map[string]VendorState{
		"gone.pack": {Enabled: true, ID: "123456"},
		"ga4":       {Enabled: true, ID: "G-ABC123XYZ9"},
	}}
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("pack key rejected: %v", errs)
	}
	n := s.Normalize()
	if got := n.Vendors["gone.pack"]; got != (VendorState{Enabled: true, ID: "123456"}) || len(n.Vendors) != 2 {
		t.Fatalf("normalized = %+v", n.Vendors)
	}
	if len(s.Enabled()) != 1 {
		t.Fatalf("enabled = %+v", s.Enabled())
	}
	bad := Settings{Vendors: map[string]VendorState{"nope": {ID: "1"}}}
	if errs := bad.Validate(); len(errs) != 1 || errs[0].Field != "nope" {
		t.Fatalf("unknown key errs = %v", errs)
	}
}

// A stored id the live declaration's pattern refuses never loads.
func TestEnabledSkipsStoredPackIDFailingPattern(t *testing.T) {
	t.Cleanup(func() { SetPacks(nil) })
	v, err := ParseDecl("acme", "stats", []byte(goodDecl))
	if err != nil {
		t.Fatal(err)
	}
	SetPacks([]PackVendor{{Vendor: v, PluginVersion: "1.0.0"}})
	s := Settings{Vendors: map[string]VendorState{"acme.stats": {Enabled: true, ID: "not-an-id"}}}
	if len(s.Enabled()) != 0 || len(s.Hosts().Script) != 0 {
		t.Fatalf("invalid stored id is live: %+v", s.Enabled())
	}
}

func TestPackVendorValidatedEnabledAndHosts(t *testing.T) {
	t.Cleanup(func() { SetPacks(nil) })
	v, err := ParseDecl("acme", "stats", []byte(goodDecl))
	if err != nil {
		t.Fatal(err)
	}
	SetPacks([]PackVendor{{Vendor: v, PluginVersion: "1.0.0"}})
	on := Settings{Vendors: map[string]VendorState{"acme.stats": {Enabled: true, ID: "123456"}}}
	if errs := on.Validate(); len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
	if e := on.Enabled(); len(e) != 1 || e[0].ID != "acme.stats" || e[0].ValueID != "123456" {
		t.Fatalf("enabled = %+v", e)
	}
	if h := on.Hosts(); len(h.Script) != 2 || len(h.Connect) != 4 {
		t.Fatalf("hosts = %+v", h)
	}
	bad := Settings{Vendors: map[string]VendorState{"acme.stats": {Enabled: true, ID: "x"}}}
	if errs := bad.Validate(); len(errs) != 1 || errs[0].Field != "acme.stats" {
		t.Fatalf("errs = %v", errs)
	}
	// Disabled again: no enabled vendor, no hosts.
	SetPacks(nil)
	if len(on.Enabled()) != 0 || len(on.Hosts().Script) != 0 {
		t.Fatal("pack vendor still enabled after SetPacks(nil)")
	}
}

// gtmOn is the Tag Manager row on, which rows Through Tag Manager need.
var gtmOn = VendorState{Enabled: true, ID: "GTM-ABC123"}

func TestViaGTMRowHostsButNotLoaded(t *testing.T) {
	t.Parallel()
	on := Settings{Vendors: map[string]VendorState{"gtm": gtmOn, "ga4": {Enabled: true, ViaGTM: true}}}
	if e := on.Enabled(); len(e) != 1 || e[0].ID != "gtm" {
		t.Fatalf("enabled = %+v, want only Tag Manager", e)
	}
	if !slices.Contains(on.Hosts().Connect, "https://*.google-analytics.com") {
		t.Errorf("hosts = %+v, want the GA4 hosts", on.Hosts())
	}
	off := Settings{Vendors: map[string]VendorState{"gtm": gtmOn, "ga4": {ViaGTM: true}}}
	if h := off.Hosts(); slices.Contains(h.Connect, "https://*.google-analytics.com") {
		t.Errorf("off row has hosts: %+v", h)
	}
	// Without Tag Manager on, a row Through Tag Manager adds nothing.
	noGTM := Settings{Vendors: map[string]VendorState{"gtm": {ID: "GTM-ABC123"}, "ga4": {Enabled: true, ViaGTM: true}}}
	if h := noGTM.Hosts(); len(h.Script)+len(h.Connect) != 0 {
		t.Errorf("row Through Tag Manager with Tag Manager off has hosts: %+v", h)
	}
}

func TestPackViaGTMRowHostsButNotLoaded(t *testing.T) {
	t.Cleanup(func() { SetPacks(nil) })
	v, err := ParseDecl("acme", "stats", []byte(goodDecl))
	if err != nil {
		t.Fatal(err)
	}
	SetPacks([]PackVendor{{Vendor: v, PluginVersion: "1.0.0"}})
	s := Settings{Vendors: map[string]VendorState{"gtm": gtmOn, "acme.stats": {Enabled: true, ViaGTM: true}}}
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
	if e := s.Enabled(); len(e) != 1 || e[0].ID != "gtm" {
		t.Errorf("enabled = %+v, want only Tag Manager", e)
	}
	h := s.Hosts()
	for _, d := range [][]string{h.Script, h.Connect} {
		if !slices.ContainsFunc(d, func(o string) bool { return strings.Contains(o, "acme") || strings.Contains(o, "example") }) {
			t.Errorf("hosts = %+v, want the pack hosts", h)
		}
	}
}
