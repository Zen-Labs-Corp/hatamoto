package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/previewpin"
	"hatamoto.dev/core/internal/spam"
)

type fakePinStore struct {
	created []previewpin.NewPin
	err     error
	pins    []previewpin.Pin
}

func (f *fakePinStore) Create(_ context.Context, p previewpin.NewPin, _ bool) (*previewpin.Pin, *previewpin.Mail, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	f.created = append(f.created, p)
	return &previewpin.Pin{ID: uuid.New(), SiteID: p.SiteID, Seq: len(f.created)}, nil, nil
}

func (f *fakePinStore) ListPage(context.Context, uuid.UUID, string) ([]previewpin.Pin, error) {
	return f.pins, nil
}

func (f *fakePinStore) Get(context.Context, uuid.UUID) (*previewpin.Pin, error) {
	return nil, previewpin.ErrNotFound
}

func (f *fakePinStore) Site(context.Context, uuid.UUID) (string, bool, time.Time, error) {
	return "", false, time.Time{}, previewpin.ErrNotFound
}

func (f *fakePinStore) MarkPending(context.Context, uuid.UUID, *time.Time) error { return nil }

type pinRig struct {
	s      *Server
	store  *fakePinStore
	gate   *previewSiteGate
	siteID uuid.UUID
}

func newPinRig(t *testing.T) *pinRig {
	t.Helper()
	g := newTestPreviewSiteGate(&fakePreviewSites{})
	st := &fakePinStore{}
	return &pinRig{
		s: &Server{
			logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
			previewSiteGate: g,
			previewPins:     st,
			asOf:            newTestAsOfGate(nil),
			spam: &spam.Pipeline{
				Settings:  fixedSettings{spam.Settings{Provider: spam.ProviderNone, MaxLinks: 2, BlockedWords: []string{"casino"}, Action: spam.ActionSpam}},
				TimingKey: []byte("k"),
			},
		},
		store: st, gate: g, siteID: uuid.New(),
	}
}

func (p *pinRig) cookie() *http.Cookie {
	return &http.Cookie{Name: previewSiteCookie, Value: p.gate.sign(p.siteID, previewSiteTestNow.Add(time.Hour))}
}

func pinForm() url.Values {
	return url.Values{
		"path": {"/services"}, "selector": {"body > main:nth-child(2)"}, "x": {"0.5"}, "y": {"1.5"},
		"vw": {"1200"}, "name": {"Maria"}, "body": {"Move this button left"},
	}
}

func (p *pinRig) post(v url.Values, mod func(*http.Request), cs ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/-/preview/pin", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cs {
		r.AddCookie(c)
	}
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	p.s.handlePreviewPinPost(w, r)
	return w
}

func TestPreviewPinPost(t *testing.T) {
	rig := newPinRig(t)

	w := rig.post(pinForm(), nil, rig.cookie())
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"seq":1`) {
		t.Fatalf("happy path = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("no-store missing")
	}
	got := rig.store.created[0]
	if got.SiteID != rig.siteID || got.OffsetY != 1 || got.PagePath != "/services" || got.Email != nil {
		t.Errorf("stored %+v", got)
	}

	cases := []struct {
		name string
		mod  func(url.Values)
		want int
	}{
		{"honeypot", func(v url.Values) { v.Set("website", "x") }, 422},
		{"blocked word", func(v url.Values) { v.Set("body", "best casino") }, 422},
		{"long body", func(v url.Values) { v.Set("body", strings.Repeat("é", 2001)) }, 400},
		{"nul in body", func(v url.Values) { v.Set("body", "Move this\x00button") }, 400},
		{"invalid utf-8 body", func(v url.Values) { v.Set("body", "Move this \xff button") }, 400},
		{"escape in body", func(v url.Values) { v.Set("body", "Move this\x1bbutton") }, 400},
		{"empty name", func(v url.Values) { v.Set("name", "  ") }, 400},
		{"bad email", func(v url.Values) { v.Set("email", "nope") }, 400},
		{"protocol-relative path", func(v url.Values) { v.Set("path", "//evil.example") }, 400},
		{"backslash path", func(v url.Values) { v.Set("path", `/a\b`) }, 400},
		{"nan offset", func(v url.Values) { v.Set("x", "NaN") }, 400},
	}
	for _, c := range cases {
		v := pinForm()
		c.mod(v)
		if w := rig.post(v, nil, rig.cookie()); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
	if n := len(rig.store.created); n != 1 {
		t.Errorf("rejected posts were stored: %d pins", n)
	}
}

func TestPreviewPinPostKeepsMultilineBody(t *testing.T) {
	rig := newPinRig(t)
	v := pinForm()
	v.Set("body", "Move this button left\n\tand align it\r\nwith the title")
	if w := rig.post(v, nil, rig.cookie()); w.Code != http.StatusCreated {
		t.Fatalf("multiline body = %d %q", w.Code, w.Body.String())
	}
}

func TestPreviewPinPostRefusals(t *testing.T) {
	rig := newPinRig(t)

	if w := rig.post(pinForm(), nil); w.Code != 404 {
		t.Errorf("no cookie = %d", w.Code)
	}
	bad := &http.Cookie{Name: previewSiteCookie, Value: "garbage"}
	if w := rig.post(pinForm(), nil, bad); w.Code != 404 {
		t.Errorf("bad cookie = %d", w.Code)
	}
	cross := func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }
	if w := rig.post(pinForm(), cross, rig.cookie()); w.Code != 403 {
		t.Errorf("cross-site = %d", w.Code)
	}

	uid := uuid.New()
	rig.s.asOf = newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: uid, Role: "owner"}})
	asOf := &http.Cookie{Name: asOfCookie, Value: rig.s.asOf.sign(asOfTestNow.Add(-48*time.Hour), uid, asOfTestNow.Add(time.Hour))}
	sess := &http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
	if w := rig.post(pinForm(), nil, rig.cookie(), asOf, sess); w.Code != 409 {
		t.Errorf("as-of = %d", w.Code)
	}

	for err, want := range map[error]int{
		previewpin.ErrTooMany: 409, previewpin.ErrClosed: 404, previewpin.ErrNotFound: 404,
	} {
		rig.store.err = err
		if w := rig.post(pinForm(), nil, rig.cookie()); w.Code != want {
			t.Errorf("%v = %d, want %d", err, w.Code, want)
		}
	}
}

func TestPreviewPinsList(t *testing.T) {
	rig := newPinRig(t)
	mail := "secret@example.com"
	rig.store.pins = []previewpin.Pin{{ID: uuid.New(), Seq: 1, Selector: "#a", OffsetX: .5, Name: "Maria", Email: &mail, Body: "Hi"}}
	get := func(path string, cs ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/-/preview/pins?path="+url.QueryEscape(path), nil)
		for _, c := range cs {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		rig.s.handlePreviewPins(w, r)
		return w
	}
	if w := get("/"); w.Code != 404 {
		t.Errorf("no cookie = %d", w.Code)
	}
	if w := get("//x", rig.cookie()); w.Code != 400 {
		t.Errorf("bad path = %d", w.Code)
	}
	w := get("/services", rig.cookie())
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"seq":1`) || !strings.Contains(body, `"ts":"`) {
		t.Fatalf("list = %d %q", w.Code, body)
	}
	if strings.Contains(strings.ToLower(body), "email") || strings.Contains(body, "secret@") {
		t.Errorf("email leaked: %q", body)
	}
}

func TestCleanPinPathRejectsOpenRedirects(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"//evil.example", "", false},
		{`/\evil.example`, "", false},
		{"/ok/path", "/ok/path", true},
		{"", "", false},
		{"https://evil.example/x", "", false},
		{"/a\nb", "", false},
	} {
		got, ok := cleanPinPath(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("cleanPinPath(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
