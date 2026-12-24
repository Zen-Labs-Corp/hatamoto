package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/siteaccess"
)

// The Site address row warns when the saved address is not the one the admin
// was opened on: a moved site that still names its test copy to search engines.
func TestLaunchSiteAddress(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		address, openedOn string
		pinned            bool
		state, detail     string
		action            bool
	}{
		"same":             {"https://example.com", "example.com", false, launchDone, "Set to https://example.com.", false},
		"www and a port":   {"https://www.example.com", "Example.com:443", false, launchDone, "", false},
		"test copy saved":  {"https://new.example.com", "example.com", false, launchWarn, "opened this site on example.com", true},
		"pinned":           {"https://new.example.com", "example.com", true, launchWarn, "PUBLIC_BASE_URL", false},
		"opened by tunnel": {"https://example.com", "localhost:8080", false, launchDone, "", false},
		"opened by IP":     {"https://example.com", "203.0.113.9:8080", false, launchDone, "", false},
		"proxy host":       {"https://example.com", "backend:8080", false, launchDone, "", false},
		"not set":          {"", "example.com", false, launchTodo, "Not set.", true},
	} {
		g := newRig(t, func(d *Deps) {
			d.BaseURL = func(*http.Request) string { return c.address }
			if c.pinned {
				d.PinnedBaseURL = func() string { return c.address }
			}
		})
		g.a.deps.Site.(*fakeSite).cfg.PublicBaseURL = c.address
		r := httptest.NewRequest(http.MethodGet, "/admin", nil)
		r.Host = c.openedOn
		s, _ := g.a.readLaunchState(withAdminHost(context.Background(), r))
		it, ok := launchByTitle(launchItems("/admin", s))["Site address"]
		if !ok || it.State != c.state || !strings.Contains(it.Detail, c.detail) || (it.Action != nil) != c.action {
			t.Errorf("%s: row %+v, want state %q, detail %q, action %v", name, it, c.state, c.detail, c.action)
		}
	}
}

// Search engines is not done while Site access keeps them out.
func TestLaunchSearchEnginesFollowSiteAccess(t *testing.T) {
	t.Parallel()
	for _, m := range []siteaccess.Mode{siteaccess.ModeComingSoon, siteaccess.ModeMaintenance, siteaccess.ModePassword} {
		s := freshLaunch()
		s.Access = m
		it := launchByTitle(launchItems("/admin", s))["Search engines"]
		if it.State != launchTodo || !strings.HasPrefix(it.Detail, "Kept out") || it.Action == nil || it.Action.Href != "/admin"+siteAccessPath {
			t.Errorf("%s: %+v", m, it)
		}
	}
	g := newRig(t, func(d *Deps) {
		d.SiteAccess = &fakeSiteAccess{settings: siteaccess.Settings{Mode: siteaccess.ModeOpen}}
	})
	if s, _ := g.a.readLaunchState(context.Background()); s.Access != "" {
		t.Errorf("open site read as %q", s.Access)
	}
}
