package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/statichost"
)

// ageProbe runs the gate in front of a handler that records the age state it
// sees, so a test can tell what the layer did.
type ageProbe struct {
	x         *gateFixture
	age       siteaccess.AgeSettings
	h         http.Handler
	gated     *ageGateReq
	confirmed bool
	reached   int
}

func newAgeProbe(t *testing.T) *ageProbe {
	t.Helper()
	p := &ageProbe{x: newGateFixture(t), age: siteaccess.AgeDefaults()}
	p.age.On = true
	p.age.Epoch = 2
	p.x.gate.age = func(context.Context) siteaccess.AgeSettings { return p.age }
	p.x.gate.ageKey = []byte("age-key")
	p.x.gate.pluginKnown = func(name string) bool { return name == "capa" }
	p.x.gate.typeFeed = func(_ context.Context, path string) bool { return path == "/blog/feed.xml" }
	p.x.gate.apiPrefix = "/api/v1/public"
	p.h = p.x.gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.reached++
		p.gated = ageGateFrom(r.Context())
		p.confirmed = ageConfirmed(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	return p
}

func (p *ageProbe) get(target string, mut ...func(*http.Request)) *httptest.ResponseRecorder {
	p.gated, p.confirmed = nil, false
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for _, m := range mut {
		m(r)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	return w
}

func TestAgeGateBypass(t *testing.T) {
	p := newAgeProbe(t)
	p.age.Exempt = []string{"/privacy"}
	for _, c := range []struct {
		path string
		gate bool
	}{
		{"/", true},
		{"/about", true},
		{"/p/unknown", true},
		{"/p/unknown/x", true},
		{"/feed.xml", false},
		{"/atom.xml", false},
		{"/blog/feed.xml", false},
		{"/media/x.jpg", false},
		{"/p/capa/hook", false},
		{"/p/capa/assets/plugin.css", false},
		{"/api/v1/entities", false},
		{"/api/v1/public/pages", false},
		{"/sitemap.xml", false},
		{"/sitemap-1.xml", false},
		{"/sitemap-of-things", true},
		{"/sitemap-.xml", true},
		{"/sitemap-a/b.xml", true},
		{"/sitemap-of-things.xml/", true},
		{"/robots.txt", false},
		{"/health", false},
		{"/ready", false},
		{"/llms.txt", false},
		{"/privacy", false},
		{"/privacy/", false},
		{"/privacy-policy", true},
	} {
		w := p.get(c.path)
		if p.reached == 0 || w.Code != http.StatusNoContent {
			t.Fatalf("%s: did not reach the site (%d)", c.path, w.Code)
		}
		if (p.gated != nil) != c.gate {
			t.Errorf("%s: gated = %v, want %v", c.path, p.gated != nil, c.gate)
		}
		if p.confirmed {
			t.Errorf("%s: confirmed without a cookie", c.path)
		}
		if got := w.Header().Get("Cache-Control"); got != "" {
			t.Errorf("%s: gate changed Cache-Control to %q", c.path, got)
		}
	}
}

func TestAgeGateOffTouchesNothing(t *testing.T) {
	p := newAgeProbe(t)
	p.age.On = false
	w := p.get("/about")
	if p.gated != nil || p.confirmed || w.Header().Get("Cache-Control") != "" {
		t.Fatalf("age off: gated %v confirmed %v headers %v", p.gated, p.confirmed, w.Header())
	}
}

func TestAgeGateSkipsExport(t *testing.T) {
	p := newAgeProbe(t)
	p.get("/about", func(r *http.Request) { *r = *r.WithContext(statichost.WithExport(r.Context())) })
	if p.reached != 1 || p.gated != nil {
		t.Fatalf("export request was gated: reached %d gated %v", p.reached, p.gated)
	}
	p.get("/about")
	if p.gated == nil {
		t.Fatal("served request was not gated")
	}
}

func TestAgeGateCookie(t *testing.T) {
	p := newAgeProbe(t)
	key := p.x.gate.ageKey
	now := time.Now()
	cookie := func(v string) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: siteaccess.AgeCookieName, Value: v}) }
	}

	w := p.get("/about", cookie(siteaccess.SignAge(key, 2, now.Add(time.Hour))))
	if !p.confirmed || p.gated != nil {
		t.Fatalf("valid cookie: confirmed %v gated %v", p.confirmed, p.gated)
	}
	if got := w.Header().Get("Cache-Control"); got != cachePrivate {
		t.Errorf("confirmed Cache-Control = %q", got)
	}
	if !varyHasCookie(w.Header()) {
		t.Errorf("confirmed Vary = %v", w.Header().Values("Vary"))
	}

	for name, v := range map[string]string{
		"expired":     siteaccess.SignAge(key, 2, now.Add(-time.Hour)),
		"wrong epoch": siteaccess.SignAge(key, 1, now.Add(time.Hour)),
		"wrong key":   siteaccess.SignAge([]byte("other"), 2, now.Add(time.Hour)),
		"site access": siteaccess.Sign(key, 2, now),
	} {
		w := p.get("/about", cookie(v))
		if p.confirmed || p.gated == nil {
			t.Errorf("%s cookie: confirmed %v gated %v", name, p.confirmed, p.gated != nil)
		}
		if w.Header().Get("Cache-Control") != "" {
			t.Errorf("%s cookie: anonymous response got Cache-Control %q from the gate", name, w.Header().Get("Cache-Control"))
		}
	}
}

func TestAgeGateCountryPreselect(t *testing.T) {
	p := newAgeProbe(t)
	p.get("/", func(r *http.Request) { r.Header.Set("Accept-Language", "en-AU,en;q=0.8") })
	if p.gated == nil || p.gated.Country != "AU" {
		t.Fatalf("gated = %+v", p.gated)
	}
	p.age.Method = siteaccess.AgeMethodYesNo
	p.get("/", func(r *http.Request) { r.Header.Set("Accept-Language", "en-AU") })
	if p.gated == nil || p.gated.Country != "" {
		t.Fatalf("yes/no mode preselected a country: %+v", p.gated)
	}
}

func TestAgeGateSubmitPathMethods(t *testing.T) {
	p := newAgeProbe(t)
	w := p.get(siteaccess.AgeSubmitPath)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodPost || p.reached != 0 {
		t.Fatalf("GET: %d allow %q reached %d", w.Code, w.Header().Get("Allow"), p.reached)
	}
	// With the setting off the path is just another address.
	p.age.On = false
	if w := p.get(siteaccess.AgeSubmitPath); w.Code != http.StatusNoContent {
		t.Fatalf("off: %d", w.Code)
	}
}

func TestAgeGateErrorLocalized(t *testing.T) {
	p := newAgeProbe(t)
	l := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {"core.error.method": "[nl] Method"}}).For("nl")
	p.x.gate.text = func(context.Context, string) i18n.Localizer { return l }
	if w := p.get(siteaccess.AgeSubmitPath); w.Code != http.StatusMethodNotAllowed || w.Body.String() != "[nl] Method\n" {
		t.Fatalf("localized: %d %q", w.Code, w.Body.String())
	}
	p.x.gate.text = nil
	if w := p.get(siteaccess.AgeSubmitPath); w.Body.String() != "Method not allowed\n" {
		t.Fatalf("English: %q", w.Body.String())
	}
}

func TestAgeGateInPasswordMode(t *testing.T) {
	p := newAgeProbe(t)
	p.x.set.Mode = siteaccess.ModePassword
	p.x.signed = true
	w := p.get("/about")
	if p.gated == nil {
		t.Fatal("a signed-in visitor skipped the age layer")
	}
	if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}
