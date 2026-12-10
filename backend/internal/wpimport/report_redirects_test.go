package wpimport

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func mockupRedirects() *RedirectRulesResult {
	return &RedirectRulesResult{
		Added: 42, Updated: 3, Unchanged: 120,
		ByOrigin:   map[string]int{OriginOldSite: 3, "Redirection file": 38},
		KeptDrafts: []KeptDraft{{Path: "/old-services/", Target: "/services/", EntityID: uuid.New()}},
		Skipped: []RedirectSkip{
			{Source: "^/blog/(\\d+)/.*$", Reason: "regex rule"},
			{Source: "/gone/", Reason: "410 action"},
			{Source: "/promo/?utm=x", Reason: "query match"},
			{Source: "/about/", Reason: KeptOwner},
			{Source: "/x\x1b[31m/", Reason: "query match"},
		},
		Probe: &ProbeResult{Checked: 61, Added: 3, Unreachable: 2},
	}
}

func TestReportRedirectsOnly(t *testing.T) {
	secs := ReportSections(&Result{RedirectRules: mockupRedirects()})
	if len(secs) != 2 || secs[0].Title != "Redirects" || secs[1].Title != "Pages kept as drafts (a redirect holds their URL)" {
		t.Fatalf("sections = %+v", secs)
	}
	for _, l := range secs[0].Lines {
		if l.Status == LineDraft || l.EntityID != "" {
			t.Errorf("draft line in the Redirects section: %+v", l)
		}
	}
	if secs[0].Summary != "Added 42, updated 3, unchanged 120, skipped 5" {
		t.Errorf("summary = %q", secs[0].Summary)
	}
	if secs[1].Lines[0].EntityID == "" {
		t.Error("kept draft line has no entity id")
	}
}

func TestReportRedirectsText(t *testing.T) {
	var b strings.Builder
	WriteReportText(&b, &Result{RedirectRules: mockupRedirects()})
	out := b.String()
	for _, want := range []string{
		"WordPress import report", "Added 42", "From: Redirection file 38, old site 3",
		"Pages kept as drafts (a redirect holds their URL)", "Draft", "/old-services/", "regex rule", "410 action", "kept: you wrote a rule for it",
		"Old site check: 61 links checked, 3 redirects added, 2 not reachable",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Imported") {
		t.Errorf("kept draft carries the Imported badge:\n%s", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Error("control characters leaked into the text report")
	}
}

func TestReportRedirectsExternalCapUnknown(t *testing.T) {
	rr := &RedirectRulesResult{
		OverLimit:    12,
		UnknownShape: map[string]int{OriginYoast: 1, OriginRankMath: 4},
	}
	for i := range redirectSkipsMax + 3 {
		rr.External = append(rr.External, RedirectTarget{Source: fmt.Sprintf("/e%d", i), Target: "https://other.example.org/x"})
	}
	lines := redirectsSection(rr).Lines
	var got []string
	for _, l := range lines {
		got = append(got, l.Label+"|"+l.Detail)
	}
	if want := `|53 redirects point to other sites (external targets), listed below as "external".`; got[0] != want {
		t.Errorf("first = %q", got[0])
	}
	if got[1] != "/e0|external -> https://other.example.org/x" {
		t.Errorf("second = %q", got[1])
	}
	rest := got[1+redirectSkipsMax:]
	for i, want := range []string{
		"|and 3 more external",
		"|12 rules over the 5000 limit were not imported.",
		"|Rank Math file: 4 rules of an unknown shape skipped.",
		"|Yoast Premium file: 1 rule of an unknown shape skipped.",
	} {
		if rest[i] != want {
			t.Errorf("rest[%d] = %q, want %q", i, rest[i], want)
		}
	}
	one := redirectsSection(&RedirectRulesResult{OverLimit: 1}).Lines
	if one[0].Detail != "1 rule over the 5000 limit was not imported." {
		t.Errorf("singular = %q", one[0].Detail)
	}
	if n := len(redirectsSection(&RedirectRulesResult{}).Lines); n != 0 {
		t.Errorf("empty result renders %d lines", n)
	}
}

func TestReportRedirectsSkipCap(t *testing.T) {
	rr := &RedirectRulesResult{}
	for i := range redirectSkipsMax + 7 {
		rr.Skipped = append(rr.Skipped, RedirectSkip{Source: fmt.Sprintf("/s%d/", i), Reason: "regex rule"})
	}
	lines := redirectsSection(rr).Lines
	if len(lines) != redirectSkipsMax+1 {
		t.Fatalf("lines = %d", len(lines))
	}
	if got := lines[len(lines)-1].Detail; got != "and 7 more skipped" {
		t.Errorf("last = %q", got)
	}
}

func TestReportSectionsWithoutRedirectsUnchanged(t *testing.T) {
	r := &Result{ACF: &ACFResult{Groups: 1}}
	secs := ReportSections(r)
	if len(secs) != 1 || secs[0].Title == "Redirects" {
		t.Fatalf("sections = %+v", secs)
	}
	if ReportSections(&Result{}) != nil {
		t.Error("empty result should have no sections")
	}
}
