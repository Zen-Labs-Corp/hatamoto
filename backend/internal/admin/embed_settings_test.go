package admin

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/siteconfig"
)

// newEmbedsRig is the SEO rig with a site store; it restores the embed
// providers the entity package holds when the test ends. Tests that use it
// do not run in parallel, because that state is process-wide.
func newEmbedsRig(t *testing.T) (*seoRig, *fakeSite) {
	t.Helper()
	prev := entity.EmbedProviders()
	t.Cleanup(func() { entity.SetEmbedProviders(prev) })
	s := newSEORig(t, newFakeSEO())
	site := newFakeSite("Acme Site")
	s.a.deps.Site = themeSite{site}
	return s, site
}

// embedForm posts the given providers as the repeater rows do.
func embedForm(list []entity.EmbedProvider) url.Values {
	f := url.Values{"_present.providers": {"1"}}
	for i, p := range list {
		k := "providers." + strconv.Itoa(i) + "."
		f.Set(k+"name", p.Name)
		f.Set(k+"link", p.Link)
		f.Set(k+"player", p.Player)
		f.Set("_present."+k+"enabled", "1")
		if p.Enabled {
			f.Set(k+"enabled", "true")
		}
	}
	return f
}

func TestEmbedSettings_List(t *testing.T) {
	s, _ := newEmbedsRig(t)
	body := s.get(t, "/admin/settings/embeds")
	has(t, body, "Embeds", "Link pattern", "Player address", "HATAMOTO_EMBED_HOSTS")
	compareGolden(t, "pages/settings-embeds.html", normalizePage(body))
}

func TestEmbedSettings_DefaultsPresent(t *testing.T) {
	s, _ := newEmbedsRig(t)
	body := s.get(t, "/admin/settings/embeds")
	for _, p := range entity.DefaultEmbedProviders() {
		has(t, body, `value="`+p.Name+`"`, `value="`+p.Player+`"`)
	}
	if n := strings.Count(body, `role="switch"`); n != len(entity.DefaultEmbedProviders()) {
		t.Errorf("%d switches, want one per provider", n)
	}
}

func TestEmbedSettings_AddProvider(t *testing.T) {
	s, site := newEmbedsRig(t)
	stock := len(entity.DefaultEmbedProviders())
	list := append(entity.DefaultEmbedProviders(), entity.EmbedProvider{Name: "Charts", Link: "https://charts.example.org/c/{id}", Player: "https://charts.example.org/embed/{id}", Enabled: true})
	rec := s.do("POST", "/admin/settings/embeds", "owner-token", embedForm(list), nil)
	if rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	got := siteconfig.ParseEmbedProviders(site.cfg.ThemeExtra)
	if len(got) != stock+1 || got[stock].Name != "Charts" || !got[stock].Enabled {
		t.Errorf("stored = %+v", got)
	}
	if !entity.IframeSrcAllowed("https://charts.example.org/embed/1") {
		t.Error("the new provider is not live in this process")
	}
	if s.flushed != 1 {
		t.Errorf("page cache cleared %d times, want 1", s.flushed)
	}
	if len(s.events) != 1 || s.events[0].Action != AuditSettingsUpdated || !strings.Contains(toJSON(t, s.events[0]), "Charts") {
		t.Fatalf("audit = %+v", s.events)
	}
}

func TestEmbedSettings_OwnerOnly(t *testing.T) {
	s, site := newEmbedsRig(t)
	before := string(site.cfg.ThemeExtra)
	if rec := s.do("GET", "/admin/settings/embeds", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d, want 403", rec.Code)
	}
	if rec := s.do("POST", "/admin/settings/embeds", "editor-token", embedForm(entity.DefaultEmbedProviders()), nil); rec.Code != 403 {
		t.Errorf("editor POST = %d, want 403", rec.Code)
	}
	if string(site.cfg.ThemeExtra) != before {
		t.Error("an editor changed the providers")
	}
}

func TestEmbedSettings_InvalidRule(t *testing.T) {
	s, site := newEmbedsRig(t)
	before := string(site.cfg.ThemeExtra)
	stock := len(entity.DefaultEmbedProviders())
	list := append(entity.DefaultEmbedProviders(), entity.EmbedProvider{Name: "Plain", Link: "http://x.example/a/{id}", Player: "http://x.example/a/{id}", Enabled: true})
	rec := s.do("POST", "/admin/settings/embeds", "owner-token", embedForm(list), nil)
	if rec.Code != 422 {
		t.Fatalf("status %d, want 422", rec.Code)
	}
	has(t, rec.Body.String(), fmt.Sprintf(`id="sf-providers-%d-player-error"`, stock), "https")
	if string(site.cfg.ThemeExtra) != before || s.flushed != 0 || len(s.events) != 0 {
		t.Error("an invalid post saved, audited or cleared the cache")
	}
	if entity.IframeSrcAllowed("http://x.example/a/1") {
		t.Error("an invalid rule went live")
	}
}

func TestEmbedSettings_AddRowNoJS(t *testing.T) {
	s, site := newEmbedsRig(t)
	before := string(site.cfg.ThemeExtra)
	f := embedForm(entity.DefaultEmbedProviders())
	f.Set("_add.providers", "1")
	rec := s.do("POST", "/admin/settings/embeds", "owner-token", f, nil)
	if rec.Code != 200 {
		t.Fatalf("add row = %d: %s", rec.Code, rec.Body.String())
	}
	if n := strings.Count(rec.Body.String(), `name="providers.`+"8.name"+`"`); n != 1 {
		t.Errorf("new row fields: %d, want 1", n)
	}
	if string(site.cfg.ThemeExtra) != before || len(s.events) != 0 {
		t.Error("adding a row saved")
	}
}
