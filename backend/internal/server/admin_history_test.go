package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/auth"
)

func TestAsOfLinkRoundTrips(t *testing.T) {
	s := &Server{}
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("x", 3600))
	next := "/a b?x=1&y=2"
	u, err := url.Parse(s.asOfLink(at, next))
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != asOfEntryPath {
		t.Fatalf("path = %q", u.Path)
	}
	q := u.Query()
	got, err := time.Parse(time.RFC3339, q.Get(asOfParam))
	if err != nil || !got.Equal(at) {
		t.Fatalf("instant = %v, %v; want %v", got, err, at)
	}
	if q.Get("next") != next {
		t.Fatalf("next = %q", q.Get("next"))
	}
	if s.asOfLink(at, next) != asOfStep(at, next) {
		t.Fatal("the admin link and the bar's step link must share one URL format")
	}
}

func TestAsOfLinkOpensEntryForOwner(t *testing.T) {
	g := newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: uuid.New(), Role: "owner"}})
	s := &Server{asOf: g}
	at := asOfTestNow.Add(-36*time.Hour + 123456789)
	owner := &http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
	r := asOfRequest(s.asOfLink(at, "/"), owner)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	s.handleAsOfEntry(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("status %d location %q", w.Code, w.Header().Get("Location"))
	}
	found := false
	for _, c := range w.Result().Cookies() {
		found = found || (c.Name == asOfCookie && c.Value != "")
	}
	if !found {
		t.Fatal("no as-of cookie set")
	}

	r = asOfRequest(s.asOfLink(at, "/"), owner)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	s.handleAsOfEntry(w, r)
	if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Fatalf("cross-site link: status %d cookies %v", w.Code, w.Result().Cookies())
	}
}

func TestBuildAdminDepsSharesAsOfGate(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	if s.renderEngine == nil {
		t.Skip("no render engine in the route shell")
	}
	s.cfg.Secret = strings.Repeat("s", 32)
	s.validateSession = func(context.Context, string) (*auth.Claims, error) { return nil, errors.New("no") }
	d, err := s.buildAdminDeps()
	if err != nil {
		t.Fatal(err)
	}
	if d.AsOfLink == nil || s.asOf == nil {
		t.Fatalf("AsOfLink nil = %v, gate nil = %v", d.AsOfLink == nil, s.asOf == nil)
	}
	first := s.asOf
	if s.asOf == nil {
		s.asOf = s.newAsOfGate()
	}
	if s.asOf != first {
		t.Fatal("second gate built")
	}
}

func TestBuildAdminDepsNoSecretNoAsOfLink(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.buildAdminDeps()
	if err != nil {
		t.Fatal(err)
	}
	if d.AsOfLink != nil || s.asOf != nil {
		t.Fatal("as-of wired without a secret")
	}
}
