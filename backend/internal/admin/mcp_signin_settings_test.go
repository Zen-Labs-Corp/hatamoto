package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/mcpoauth"
)

// fakeMCPSignIn is an MCPSignInSettings that records the saves.
type fakeMCPSignIn struct {
	on    bool
	saved []bool
}

func (f *fakeMCPSignIn) Enabled(context.Context) bool { return f.on }
func (f *fakeMCPSignIn) SetEnabled(_ context.Context, on bool) error {
	f.saved = append(f.saved, on)
	f.on = on
	return nil
}

const connectedAppsURL = "/admin/settings/connected-apps"

func newConnectedAppsRig(t *testing.T, svc *fakeMCPSignIn) *perfRig {
	t.Helper()
	p := newPerfRig(t, nil)
	if svc != nil {
		p.a.deps.MCPSignIn = svc
	}
	return p
}

func TestConnectedAppsPage(t *testing.T) {
	t.Parallel()

	p := newConnectedAppsRig(t, &fakeMCPSignIn{on: true})
	rec := p.do("GET", connectedAppsURL, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{`name="mcp_oauth"`, `role="switch"`, ` checked`, "Let people connect MCP clients by signing in"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if n := strings.Count(body, `role="switch"`); n != 1 {
		t.Errorf("switches = %d, want 1", n)
	}
}

func TestConnectedAppsNoAddressNote(t *testing.T) {
	t.Parallel()

	const marker = `id="mcp-signin-no-address"`
	svc := &fakeMCPSignIn{}
	p := newConnectedAppsRig(t, svc)
	if body := p.do("GET", connectedAppsURL, "owner-token", nil, nil).Body.String(); strings.Contains(body, marker) {
		t.Error("callout shown although an address is set")
	}

	p.a.deps.MCPSignInNoAddress = true
	rec := p.do("GET", connectedAppsURL, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, marker) || !strings.Contains(body, "PUBLIC_BASE_URL") {
		t.Error("callout missing without a public address")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}

	// The switch stays savable.
	rec = p.do("POST", connectedAppsURL, "owner-token", url.Values{"mcp_oauth": {"1"}}, nil)
	if rec.Code != 303 || len(svc.saved) != 1 || !svc.saved[0] {
		t.Errorf("save without address = %d, saved %v", rec.Code, svc.saved)
	}
}

func TestConnectedAppsSave(t *testing.T) {
	t.Parallel()

	svc := &fakeMCPSignIn{}
	p := newConnectedAppsRig(t, svc)
	rec := p.do("POST", connectedAppsURL, "owner-token", url.Values{"mcp_oauth": {"1"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != connectedAppsURL {
		t.Fatalf("save = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(svc.saved) != 1 || !svc.saved[0] {
		t.Fatalf("saved = %v", svc.saved)
	}
	if len(p.events) != 1 || p.events[0].Action != "settings.mcp_oauth" || len(p.events[0].Detail) != 1 || p.events[0].Detail["enabled"] != true {
		t.Fatalf("audit = %+v", p.events)
	}

	// The off value posted by the switch turns it off again.
	if rec := p.do("POST", connectedAppsURL, "owner-token", url.Values{"mcp_oauth": {"0"}}, nil); rec.Code != 303 {
		t.Fatalf("off = %d", rec.Code)
	}
	if len(svc.saved) != 2 || svc.saved[1] {
		t.Errorf("saved = %v, want on then off", svc.saved)
	}
	if len(p.events) != 2 || p.events[1].Detail["enabled"] != false {
		t.Errorf("audit = %+v", p.events)
	}
}

func TestConnectedAppsOwnerOnly(t *testing.T) {
	t.Parallel()

	svc := &fakeMCPSignIn{}
	p := newConnectedAppsRig(t, svc)
	if rec := p.do("GET", connectedAppsURL, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	if rec := p.do("POST", connectedAppsURL, "editor-token", url.Values{"mcp_oauth": {"1"}}, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if len(svc.saved) != 0 || len(p.events) != 0 {
		t.Error("a refused request reached the service")
	}
}

func TestConnectedAppsUnavailable(t *testing.T) {
	t.Parallel()

	p := newConnectedAppsRig(t, nil)
	if rec := p.do("GET", connectedAppsURL, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("GET without service = %d", rec.Code)
	}
}

func TestConnectedAppsPageGolden(t *testing.T) {
	c := reviewGoldenRig(t)
	c.a.deps.MCPSignIn = &fakeMCPSignIn{}
	used := time.Date(2026, 1, 3, 9, 0, 0, 0, time.UTC)
	created := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	c.a.deps.MCPGrants = &fakeGrants{rows: []mcpoauth.GrantView{
		{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), ClientName: "Example MCP client", PersonName: "Edie", Scopes: []string{"write:entities"}, CreatedAt: created},
		{ID: uuid.MustParse("00000000-0000-4000-8000-000000000002"), ClientName: "Reader MCP client", PersonName: "Olive", Scopes: []string{"read:entities"}, CreatedAt: created, LastUsedAt: &used},
	}}
	compareGolden(t, "pages/settings-connected-apps.html", normalizePage(c.get(t, "owner-token", "/admin/settings/connected-apps", "")))
}

func TestConnectedAppsOwnerList(t *testing.T) {
	t.Parallel()

	rows := sampleGrants()
	for name, tc := range map[string]struct {
		st      *fakeGrants
		on      bool
		want    []string
		notWant []string
	}{
		"rows, on":  {&fakeGrants{rows: rows}, true, []string{"Edie", "Olive", "Read only", "Read and edit", "/admin/settings/connected-apps/" + rows[0].ID.String() + "/disconnect", `data-hm-confirm="Example MCP client can no longer act as Edie.`}, []string{"MCP sign-in is off"}},
		"rows, off": {&fakeGrants{rows: rows}, false, []string{"Edie", "MCP sign-in is off, so these apps cannot act"}, nil},
		"empty":     {&fakeGrants{}, true, []string{"No MCP clients are connected"}, nil},
		"empty off": {&fakeGrants{}, false, []string{"No MCP clients are connected"}, []string{"MCP sign-in is off, so"}},
		"error":     {&fakeGrants{listErr: errors.New("db down")}, true, []string{"Connected apps could not be loaded. Try again in a moment.", ">Retry<"}, nil},
		"no store":  {nil, true, nil, []string{"connected-apps-list-card"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newConnectedAppsRig(t, &fakeMCPSignIn{on: tc.on})
			if tc.st != nil {
				p.a.deps.MCPGrants = tc.st
			}
			rec := p.do("GET", connectedAppsURL, "owner-token", nil, nil)
			if rec.Code != 200 {
				t.Fatalf("GET = %d", rec.Code)
			}
			body := rec.Body.String()
			if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
				t.Errorf("a11y: %v", issues)
			}
			for _, w := range tc.want {
				if !strings.Contains(body, w) {
					t.Errorf("page lacks %q", w)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(body, w) {
					t.Errorf("page has %q", w)
				}
			}
		})
	}
}
