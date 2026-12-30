package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/jsonx"
)

// linkRig is a rig with branches and preview sites on, the fakes behind them and the audit rows.
func linkRig(t *testing.T, mut ...func(*Deps)) (*rig, *fakeBranches, *branch.Branch, *fakeSites, *[]AuditEvent) {
	t.Helper()
	fake, b := newFakeBranches("Spring sale")
	sites := &fakeSites{}
	var mu sync.Mutex
	audits := &[]AuditEvent{}
	g := newRig(t, func(d *Deps) {
		d.Branches = fake
		d.PreviewSites = sites
		d.Audit = func(_ context.Context, e AuditEvent) {
			mu.Lock()
			*audits = append(*audits, e)
			mu.Unlock()
		}
		for _, m := range mut {
			m(d)
		}
	})
	return g, fake, b, sites, audits
}

func TestBranchPreviewLinkCreate(t *testing.T) {
	g, _, b, sites, audits := linkRig(t)
	rec := g.do(http.MethodPost, "/admin/branches/"+b.ID.String()+"/preview-link", "owner-token", url.Values{"name": {"Board"}, "password": {"hunter2-secret"}}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	has(t, rec.Body.String(), "https://acme.example/preview/"+fakeSiteToken, "Link ready", "Expires ")
	if strings.Contains(rec.Body.String(), "hunter2") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("password echoed or the page is cacheable")
	}
	if len(sites.in) != 1 {
		t.Fatalf("creates = %d", len(sites.in))
	}
	in := sites.in[0]
	if in.BranchID == nil || *in.BranchID != b.ID || in.IncludeDrafts || in.TTL != 7*24*60*60*1e9 || in.Name != "Board" {
		t.Errorf("input = %+v", in)
	}
	if len(*audits) != 1 || (*audits)[0].Action != auditPreviewSiteCreate {
		t.Fatalf("audits = %+v", *audits)
	}
	d, _ := jsonx.Marshal((*audits)[0].Detail)
	if !strings.Contains(string(d), `"branch_id":"`+b.ID.String()+`"`) || strings.Contains(string(d), "hunter2") || strings.Contains(string(d), "SITETOKEN") {
		t.Errorf("audit detail = %s", d)
	}
}

func TestBranchPreviewLinkWho(t *testing.T) {
	g, fake, b, sites, _ := linkRig(t)
	path := "/admin/branches/" + b.ID.String() + "/preview-link"
	editor := *g.sessions.byToken["editor-token"].UserID

	// An editor who does not own the branch: refused, and no button on the page.
	if rec := g.do(http.MethodPost, path, "editor-token", url.Values{"name": {"x"}}, nil); rec.Code != http.StatusForbidden || len(sites.in) != 0 {
		t.Errorf("non-owner editor = %d, %d creates", rec.Code, len(sites.in))
	}
	if body := g.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "editor-token", nil, nil).Body.String(); strings.Contains(body, "Share preview link") {
		t.Error("button shown to an editor who may not share")
	}

	// The same editor owning the branch may.
	b.OwnerID = &editor
	if rec := g.do(http.MethodPost, path, "editor-token", url.Values{"name": {"x"}, "lifetime": {"1d"}}, nil); rec.Code != http.StatusOK || len(sites.in) != 1 {
		t.Fatalf("owning editor = %d, %d creates", rec.Code, len(sites.in))
	}
	if body := g.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "editor-token", nil, nil).Body.String(); !strings.Contains(body, "Share preview link") || !strings.Contains(body, `id="branch-preview-link"`) {
		t.Error("no button for the branch owner")
	}

	// A closed branch: no create, no button.
	fake.branches[b.ID].Status = branch.StatusMerged
	n := len(sites.in)
	if rec := g.do(http.MethodPost, path, "owner-token", url.Values{"name": {"x"}}, nil); rec.Code != http.StatusSeeOther || len(sites.in) != n {
		t.Errorf("closed branch = %d, %d creates", rec.Code, len(sites.in))
	}
	if body := g.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil).Body.String(); strings.Contains(body, "Share preview link") {
		t.Error("button on a closed branch")
	}

	// Preview sites off: no button.
	off, _ := newFakeBranches("Spring sale")
	g2 := newRig(t, func(d *Deps) { d.Branches = off })
	if body := g2.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil).Body.String(); strings.Contains(body, "Share preview link") {
		t.Error("button with preview sites off")
	}
}

func TestBranchPreviewLinkRefusals(t *testing.T) {
	g, _, b, sites, _ := linkRig(t)
	sites.max = 1
	path := "/admin/branches/" + b.ID.String() + "/preview-link"
	post := func(v url.Values) (int, string) {
		rec := g.do(http.MethodPost, path, "owner-token", v, nil)
		return rec.Code, rec.Body.String()
	}
	if code, _ := post(url.Values{"name": {"One"}}); code != http.StatusOK {
		t.Fatalf("first = %d", code)
	}
	if code, body := post(url.Values{"name": {"Two"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Revoke an old preview site first.") {
		t.Errorf("cap = %d", code)
	}
	if code, body := post(url.Values{"name": {"  "}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "1 to 120 characters") {
		t.Errorf("name = %d", code)
	}
	if code, _ := post(url.Values{"name": {"x"}, "lifetime": {"999d"}}); code != http.StatusUnprocessableEntity {
		t.Errorf("lifetime = %d", code)
	}
	if len(sites.sites) != 1 {
		t.Errorf("%d links made", len(sites.sites))
	}
}

func TestBranchPreviewLinkOnABranchSession(t *testing.T) {
	g, _, b, sites, _ := linkRig(t)
	g.sessions.byToken["owner-token"].BranchID = &b.ID
	rec := g.do(http.MethodPost, "/admin/branches/"+b.ID.String()+"/preview-link", "owner-token", url.Values{"name": {"x"}}, nil)
	if rec.Code != http.StatusOK || len(sites.in) != 1 {
		t.Errorf("on a branch session = %d, %d creates (the guard must allow the route)", rec.Code, len(sites.in))
	}
}
