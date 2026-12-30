package admin

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

func TestBranchStripOnEveryScreen(t *testing.T) {
	g, _, _ := branchRig(t)
	for _, p := range []string{"/admin/profile", "/admin/entities", "/admin/theme/menus", "/admin/media", "/admin/settings/general"} {
		rec := g.do(http.MethodGet, p, "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code >= http.StatusInternalServerError && rec.Code != http.StatusServiceUnavailable {
			t.Errorf("GET %s = %d", p, rec.Code) // the rig wires no content stores, so 503 is the screen's own notice
			continue
		}
		for _, want := range []string{"data-hm-branch-strip", "Editing branch QA branch", "Switch to Live", `id="hm-branchswitch"`, "Branch: QA branch"} {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s lacks %q", p, want)
			}
		}
	}
	rec := g.do(http.MethodGet, "/admin/settings/types", "owner-token", nil, nil)
	if !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
		t.Errorf("GET /settings/types on a branch lacks the live-only notice (code %d)", rec.Code)
	}
	if body := g.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Switch to Live to change this.") {
		t.Error("a screen that is not live-only shows the notice")
	}

	// On Live the strip is gone; the switcher stays for a user who may use branches.
	live := g.do(http.MethodGet, "/admin/profile", "editor-token", nil, nil).Body.String()
	if strings.Contains(live, "data-hm-branch-strip") || !strings.Contains(live, `id="hm-branchswitch"`) {
		t.Error("editor on Live: want the switcher without a strip")
	}
	// Branches off: neither.
	if body := newRig(t).do(http.MethodGet, "/admin/profile", "owner-token", nil, nil).Body.String(); strings.Contains(body, "hm-branch") {
		t.Error("branch chrome shown with branches off")
	}

	body := g.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil).Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/shell-branch.html", normalizePage(body))
}

func TestBranchStripViewSite(t *testing.T) {
	g, _, b := branchRig(t)
	body := g.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		`href="/-/branch?branch=` + b.ID.String() + `&amp;next=%2F"`,
		`target="_blank"`, `rel="noopener"`,
		`aria-label="View site on this branch (opens in a new tab)"`, "View site",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("strip lacks %q", want)
		}
	}

	fake, nb := newFakeBranches("No link")
	off := newRig(t, func(d *Deps) { d.Branches = fake })
	off.sessions.byToken["owner-token"].BranchID = &nb.ID
	if body := off.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-branch-strip") || strings.Contains(body, "View site") {
		t.Error("without BranchViewLink the strip must stay and hide View site")
	}
	if body := g.do(http.MethodGet, "/admin/profile", "editor-token", nil, nil).Body.String(); strings.Contains(body, "View site") {
		t.Error("View site shown on Live")
	}
}
