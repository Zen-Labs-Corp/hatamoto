package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/previewsite"
)

const fakeSiteToken = "SITETOKEN0123456789abcdefghijklmnopqrstuvx7Kq"

// fakeSites keeps preview sites in memory with a fixed token.
type fakeSites struct {
	mu    sync.Mutex
	sites []previewsite.Site
	max   int
	in    []previewsite.CreateInput
}

func (f *fakeSites) Create(_ context.Context, in previewsite.CreateInput) (string, *previewsite.Site, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(in.Name) == "" {
		return "", nil, previewsite.ErrName
	}
	if f.max > 0 && len(f.sites) >= f.max {
		return "", nil, previewsite.ErrTooMany
	}
	f.in = append(f.in, in)
	s := previewsite.Site{
		ID: fid(70 + len(f.sites)), Name: in.Name, TokenTail: "x7Kq", CreatedByName: in.CreatedByName,
		ExpiresAt: t0.Add(in.TTL), HasPassword: in.Password != "", IncludeDrafts: in.IncludeDrafts,
	}
	f.sites = append(f.sites, s)
	return fakeSiteToken, &s, nil
}

func (f *fakeSites) List(context.Context) ([]previewsite.Site, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]previewsite.Site(nil), f.sites...), nil
}

func (f *fakeSites) Revoke(_ context.Context, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, s := range f.sites {
		if s.ID == id {
			f.sites = append(f.sites[:i], f.sites[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func sitesRig(t *testing.T, f *fakeSites) (*rig, *[]AuditEvent) {
	t.Helper()
	var mu sync.Mutex
	audits := &[]AuditEvent{}
	g := newRig(t, func(d *Deps) {
		d.PreviewSites = f
		d.Audit = func(_ context.Context, e AuditEvent) {
			mu.Lock()
			*audits = append(*audits, e)
			mu.Unlock()
		}
	})
	return g, audits
}

func TestPreviewSitesPage(t *testing.T) {
	t.Parallel()
	f := &fakeSites{sites: []previewsite.Site{
		{ID: fid(61), Name: "Board review", CreatedByName: "Owner Olga", ExpiresAt: t0.Add(48 * time.Hour), Opens: 3},
		{ID: fid(62), Name: "Agency draft", CreatedByName: "Ed Editor", ExpiresAt: t0.Add(24 * time.Hour)},
	}}
	g, _ := sitesRig(t, f)
	rec := g.do("GET", "/admin/preview-sites", "editor-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("editor: %d", rec.Code)
	}
	body := rec.Body.String()
	has(t, body, "Board review", "Agency draft", "Revoke", "Share a preview site", "Include drafts")
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/preview-sites.html", normalizePage(body))

	empty, _ := sitesRig(t, &fakeSites{})
	has(t, empty.do("GET", "/admin/preview-sites", "owner-token", nil, nil).Body.String(), "No preview sites")
}

func TestPreviewSitesNoStore(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	for _, c := range [][2]string{{"GET", "/admin/preview-sites"}, {"POST", "/admin/preview-sites"}, {"POST", "/admin/preview-sites/" + fid(61).String() + "/revoke"}} {
		if rec := g.do(c[0], c[1], "owner-token", url.Values{}, nil); rec.Code != 404 {
			t.Errorf("%s %s: %d", c[0], c[1], rec.Code)
		}
	}
}

func TestPreviewSiteCreateAndRevoke(t *testing.T) {
	t.Parallel()
	f := &fakeSites{}
	g, audits := sitesRig(t, f)
	rec := g.do("POST", "/admin/preview-sites", "owner-token", url.Values{
		"name": {"Board review"}, "lifetime": {"30d"}, "password": {"hunter2-secret"}, "include_drafts": {"1"},
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	has(t, body, "https://acme.example/preview/"+fakeSiteToken, "Your preview link", "Anyone with the link can see drafts until")
	if strings.Contains(body, "hunter2") {
		t.Error("password echoed")
	}
	if len(f.in) != 1 || f.in[0].TTL != 30*24*time.Hour || f.in[0].Password != "hunter2-secret" || !f.in[0].IncludeDrafts {
		t.Fatalf("input = %+v", f.in)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("page is cacheable")
	}
	if len(*audits) != 1 || (*audits)[0].Action != auditPreviewSiteCreate {
		t.Fatalf("audits = %+v", *audits)
	}
	b, _ := jsonx.Marshal((*audits)[0].Detail)
	if strings.Contains(string(b), "SITETOKEN") || strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), `"password":true`) {
		t.Errorf("audit detail = %s", b)
	}
	// A later view shows no secret.
	if strings.Contains(g.do("GET", "/admin/preview-sites", "owner-token", nil, nil).Body.String(), "SITETOKEN") {
		t.Error("token on the list")
	}

	// Drafts off, default lifetime.
	g.do("POST", "/admin/preview-sites", "owner-token", url.Values{"name": {"Second"}}, nil)
	if f.in[1].TTL != 7*24*time.Hour || f.in[1].IncludeDrafts {
		t.Errorf("defaults = %+v", f.in[1])
	}

	revoke := "/admin/preview-sites/" + f.sites[0].ID.String() + "/revoke"
	if rec := g.do("POST", revoke, "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if len(f.sites) != 1 || len(*audits) != 3 || (*audits)[2].Action != auditPreviewSiteRevoke {
		t.Errorf("sites=%d audits=%+v", len(f.sites), *audits)
	}
	if rec := g.do("POST", revoke, "owner-token", url.Values{}, nil); rec.Code != 303 || len(*audits) != 3 {
		t.Errorf("second revoke: %d, %d audits", rec.Code, len(*audits))
	}
}

func TestPreviewSiteCreateRefusals(t *testing.T) {
	t.Parallel()
	f := &fakeSites{max: 1}
	g, _ := sitesRig(t, f)
	post := func(v url.Values) (int, string) {
		rec := g.do("POST", "/admin/preview-sites", "owner-token", v, nil)
		return rec.Code, rec.Body.String()
	}
	if code, _ := post(url.Values{"name": {"One"}}); code != 200 {
		t.Fatalf("first: %d", code)
	}
	if code, body := post(url.Values{"name": {"Two"}}); code != 422 || !strings.Contains(body, "Revoke an old preview site first") {
		t.Errorf("cap: %d", code)
	}
	if code, _ := post(url.Values{"name": {"Two"}, "lifetime": {"999d"}}); code != 422 {
		t.Errorf("lifetime: %d", code)
	}
	if code, body := post(url.Values{"name": {"  "}}); code != 422 || !strings.Contains(body, "1 to 120 characters") {
		t.Errorf("name: %d", code)
	}
	if len(f.sites) != 1 {
		t.Errorf("%d sites made", len(f.sites))
	}
}

func TestPreviewSiteCreateAllowComments(t *testing.T) {
	t.Parallel()
	f := &fakeSites{}
	pins := newFakePins()
	var audits []AuditEvent
	g := newRig(t, func(d *Deps) {
		d.PreviewSites, d.PreviewPins = f, pins
		d.Audit = func(_ context.Context, e AuditEvent) { audits = append(audits, e) }
	})
	post := func(v url.Values) {
		t.Helper()
		if rec := g.do("POST", "/admin/preview-sites", "owner-token", v, nil); rec.Code != 200 {
			t.Fatalf("create: %d", rec.Code)
		}
	}
	post(url.Values{"name": {"With comments"}, "allow_comments": {"1"}})
	if len(pins.allowed) != 0 {
		t.Errorf("allow_comments=1 changed the site: %v", pins.allowed)
	}
	post(url.Values{"name": {"No comments"}})
	if len(pins.allowed) != 1 || pins.allowed[f.sites[1].ID] {
		t.Errorf("unchecked box: allowed = %v", pins.allowed)
	}
	b0, _ := jsonx.Marshal(audits[0].Detail)
	b1, _ := jsonx.Marshal(audits[1].Detail)
	if !strings.Contains(string(b0), `"comments":true`) || !strings.Contains(string(b1), `"comments":false`) {
		t.Errorf("audit details = %s %s", b0, b1)
	}
}

func TestPreviewSitesListCommentsAction(t *testing.T) {
	t.Parallel()
	f := &fakeSites{sites: []previewsite.Site{{ID: fid(61), Name: "Board review", ExpiresAt: t0.Add(48 * time.Hour)}}}
	g, _ := sitesRig(t, f)
	if strings.Contains(g.do("GET", "/admin/preview-sites", "owner-token", nil, nil).Body.String(), "/comments") {
		t.Error("Comments action without a pin store")
	}
	with := newRig(t, func(d *Deps) { d.PreviewSites, d.PreviewPins = f, newFakePins() })
	body := with.do("GET", "/admin/preview-sites", "owner-token", nil, nil).Body.String()
	has(t, body, "Comments", "/admin/preview-sites/"+fid(61).String()+"/comments", "Allow comments")
}

func TestPreviewSitesStaticHostingWarning(t *testing.T) {
	const note = "Regenerate your web server config once"
	for _, tc := range []struct {
		name    string
		hosting HostingService
		want    bool
	}{
		{"unconfigured", nil, false},
		{"served", &fakeHosting{view: HostingView{Mode: HostingServed}}, false},
		{"static", &fakeHosting{view: HostingView{Mode: HostingStatic}}, true},
		{"lookup error", &fakeHosting{viewErr: errors.New("unavailable")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t, func(d *Deps) { d.PreviewSites = &fakeSites{}; d.Hosting = tc.hosting })
			for _, method := range []string{"GET", "POST"} {
				rec := g.do(method, "/admin/preview-sites", "editor-token", nil, nil)
				if method == "GET" && rec.Code != 200 {
					t.Fatalf("status %d", rec.Code)
				}
				if method == "POST" && rec.Code != 422 {
					t.Fatalf("invalid form status %d", rec.Code)
				}
				if got := strings.Contains(rec.Body.String(), note); got != tc.want {
					t.Errorf("%s warning = %v, want %v", method, got, tc.want)
				}
			}
		})
	}
}
