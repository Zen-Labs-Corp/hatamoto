package admin

import (
	"context"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"hatamoto.dev/core/internal/siteconfig"
)

func TestURLsSettingSaves(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ value, want string }{{"on", "true"}, {"off", "false"}} {
		site := newFakeSite("Acme")
		if tc.value == "off" {
			site.cfg.ThemeExtra = []byte(`{"trailingSlash":true}`)
		}
		var inval atomic.Int32
		g := newRig(t, func(d *Deps) {
			d.Site = site
			d.Invalidate = func(context.Context) { inval.Add(1) }
		})
		rec := g.do("POST", "/admin/settings/general/urls", "owner-token", url.Values{"trailing_slash": {tc.value}}, nil)
		if rec.Code != 303 {
			t.Fatalf("%s: %d", tc.value, rec.Code)
		}
		c, _ := site.Get(context.Background())
		if got := strings.Contains(string(c.ThemeExtra), `"`+siteconfig.TrailingSlashKey+`":`+tc.want); !got {
			t.Errorf("%s: theme extra %s", tc.value, c.ThemeExtra)
		}
		if inval.Load() != 1 {
			t.Errorf("%s: invalidate called %d times", tc.value, inval.Load())
		}
	}
}

func TestURLsSettingRejectsBadValueAndEditors(t *testing.T) {
	t.Parallel()

	site := newFakeSite("Acme")
	g := newRig(t, func(d *Deps) { d.Site = site })
	rec := g.do("POST", "/admin/settings/general/urls", "owner-token", url.Values{"trailing_slash": {"maybe"}}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Choose No slash or Slash.") {
		t.Fatalf("bad value: %d", rec.Code)
	}
	if len(site.cfg.ThemeExtra) != 0 {
		t.Errorf("a refused save stored %s", site.cfg.ThemeExtra)
	}
	if rec := g.do("POST", "/admin/settings/general/urls", "editor-token", url.Values{"trailing_slash": {"on"}}, nil); rec.Code != 403 {
		t.Errorf("editor: %d", rec.Code)
	}
}

func TestGeneralShowsURLsCardWithNoSlashDefault(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	body := g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `action="/admin/settings/general/urls"`) {
		t.Error("the URLs form is missing")
	}
	if !strings.Contains(body, `id="trailing_slash-0" name="trailing_slash" value="off" checked`) {
		t.Error("No slash should be checked by default")
	}
}

// The URLs card has the switch for legacy_wp_redirects, which had no control
// in the admin: an owner who moved from WordPress turns it on, or off, here.
func TestURLsSettingSavesWordPressRedirects(t *testing.T) {
	t.Parallel()

	site := newFakeSite("Acme")
	g := newRig(t, func(d *Deps) { d.Site = site })
	body := g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `name="legacy_wp_redirects" value="on"`) || strings.Contains(body, `name="legacy_wp_redirects" value="on" checked`) {
		t.Fatal("the URLs card has no switch for old WordPress addresses, or it is on by default")
	}
	for _, tc := range []struct {
		form []string
		want bool
	}{{[]string{"on", "off"}, true}, {[]string{"off"}, false}} {
		rec := g.do("POST", "/admin/settings/general/urls", "owner-token", url.Values{"trailing_slash": {"off"}, "legacy_wp_redirects": tc.form}, nil)
		if rec.Code != 303 {
			t.Fatalf("%v: %d", tc.form, rec.Code)
		}
		if c, _ := site.Get(context.Background()); c.LegacyWPRedirects != tc.want {
			t.Errorf("%v: stored %v, want %v", tc.form, c.LegacyWPRedirects, tc.want)
		}
	}
	site.cfg.LegacyWPRedirects = true
	if rec := g.do("POST", "/admin/settings/general/urls", "owner-token", url.Values{"trailing_slash": {"off"}}, nil); rec.Code != 303 {
		t.Fatalf("without the switch: %d", rec.Code)
	}
	if c, _ := site.Get(context.Background()); !c.LegacyWPRedirects {
		t.Error("a form without the switch turned it off")
	}
	if body := g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String(); !strings.Contains(body, `name="legacy_wp_redirects" value="on" checked`) {
		t.Error("the switch does not show the saved setting")
	}
}
