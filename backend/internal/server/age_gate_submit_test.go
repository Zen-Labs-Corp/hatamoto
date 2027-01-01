package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteaccess"
)

func (p *ageProbe) post(form url.Values) *httptest.ResponseRecorder {
	p.gated, p.confirmed = nil, false
	r := httptest.NewRequest(http.MethodPost, siteaccess.AgeSubmitPath, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	return w
}

// dobForm is a date of birth that many years before the gate's clock.
func dobForm(p *ageProbe, years int, country, next string) url.Values {
	d := p.x.gate.now().UTC().AddDate(-years, 0, -1)
	return url.Values{
		"dob_day": {strconv.Itoa(d.Day())}, "dob_month": {strconv.Itoa(int(d.Month()))}, "dob_year": {strconv.Itoa(d.Year())},
		"country": {country}, "next": {next},
	}
}

func TestAgeSubmitQualifyingDOB(t *testing.T) {
	p := newAgeProbe(t)
	p.age.Days = 7
	w := p.post(dobForm(p, 30, "AU", "/about?x=1"))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/about?x=1" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != siteaccess.AgeCookieName {
		t.Fatalf("cookies %v", cs)
	}
	c := cs[0]
	if c.MaxAge != 7*86400 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Errorf("cookie attributes %+v", c)
	}
	if !siteaccess.VerifyAge(p.x.gate.ageKey, c.Value, p.age.Epoch, time.Now()) {
		t.Errorf("cookie does not verify: %q", c.Value)
	}
	// The cookie is a1.<until>.<epoch>.<mac>. The MAC is base64 and can contain
	// the letters "AU" by chance, so only the signed payload is searched.
	parts := strings.Split(c.Value, ".")
	if len(parts) != 4 || parts[0] != "a1" {
		t.Fatalf("cookie format %q", c.Value)
	}
	signed := strings.Join(parts[:3], ".")
	for _, leak := range []string{"AU", "dob"} {
		if strings.Contains(signed, leak) || strings.Contains(w.Header().Get("Location"), leak) {
			t.Errorf("answer leaked: %q", leak)
		}
	}
	// The follow-up request is confirmed and sees no form.
	p.get("/about", func(r *http.Request) { r.AddCookie(c) })
	if !p.confirmed || p.gated != nil {
		t.Errorf("follow-up: confirmed %v gated %v", p.confirmed, p.gated != nil)
	}
}

func TestAgeSubmitCountryMinimums(t *testing.T) {
	p := newAgeProbe(t) // 18 everywhere, 21 in the United States
	us := dobForm(p, 19, "US", "/about")
	w := p.post(us)
	if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 0 {
		t.Fatalf("19 in US: %d cookies %v", w.Code, w.Result().Cookies())
	}
	if p.reached != 1 || p.gated == nil || p.gated.Err != ageErrYoung || p.gated.ErrMin != 21 || p.gated.Country != "US" {
		t.Fatalf("re-dispatch: reached %d gated %+v", p.reached, p.gated)
	}
	if cc := w.Header().Get("Cache-Control"); cc != cachePrivate {
		t.Errorf("Cache-Control = %q", cc)
	}
	if w := p.post(dobForm(p, 19, "AU", "/about")); w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
		t.Fatalf("19 in AU: %d", w.Code)
	}
}

func TestAgeSubmitRefusals(t *testing.T) {
	p := newAgeProbe(t)
	for name, f := range map[string]url.Values{
		"invalid date": {"dob_day": {"31"}, "dob_month": {"2"}, "dob_year": {"2000"}, "country": {"AU"}, "next": {"/about"}},
		"no date":      {"next": {"/about"}},
	} {
		w := p.post(f)
		if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 0 || p.gated == nil || p.gated.Err != ageErrDate {
			t.Errorf("%s: %d cookies %v gated %+v", name, w.Code, w.Result().Cookies(), p.gated)
		}
	}
	p.age.Method = siteaccess.AgeMethodYesNo
	for answer, ok := range map[string]bool{"yes": true, "no": false, "": false} {
		w := p.post(url.Values{"answer": {answer}, "next": {"/about"}})
		if ok != (w.Code == http.StatusSeeOther) || ok != (len(w.Result().Cookies()) == 1) {
			t.Errorf("answer %q: %d cookies %v", answer, w.Code, w.Result().Cookies())
		}
		if !ok && (p.gated == nil || p.gated.Err != ageErrYoung) {
			t.Errorf("answer %q: gated %+v", answer, p.gated)
		}
	}
}

func TestAgeSubmitNext(t *testing.T) {
	p := newAgeProbe(t)
	for next, want := range map[string]string{
		"//evil.example/x":     "/",
		"https://evil.example": "/",
		"/-/age-confirm":       "/",
		"/about?a=b":           "/about?a=b",
		"":                     "/",
	} {
		w := p.post(dobForm(p, 30, "AU", next))
		if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != want {
			t.Errorf("next %q: %d Location %q, want %q", next, w.Code, got, want)
		}
	}
	// A wrong answer for a page the layer never asks on just goes there.
	p.age.Exempt = []string{"/privacy"}
	w := p.post(dobForm(p, 3, "AU", "/privacy"))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/privacy" || len(w.Result().Cookies()) != 0 {
		t.Errorf("exempt next: %d %v", w.Code, w.Header())
	}
}

type captureHandler struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (c *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (c *captureHandler) Handle(_ context.Context, r slog.Record) error {
	c.mu.Lock()
	c.recs = append(c.recs, r)
	c.mu.Unlock()
	return nil
}
func (c *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *captureHandler) WithGroup(string) slog.Handler      { return c }

func TestAgeSubmitWritesNoLogRecord(t *testing.T) {
	p := newAgeProbe(t)
	cap := &captureHandler{}
	h := quietAgeConfirm(middleware.RequestLogger(slog.New(cap), nil)(p.h))

	post := httptest.NewRequest(http.MethodPost, siteaccess.AgeSubmitPath, strings.NewReader(dobForm(p, 30, "AU", "/").Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(httptest.NewRecorder(), post)
	if len(cap.recs) != 0 {
		t.Fatalf("POST wrote %d log records", len(cap.recs))
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/about", nil))
	if len(cap.recs) != 1 {
		t.Fatalf("GET wrote %d log records, want 1", len(cap.recs))
	}
}
