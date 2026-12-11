package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// visitorServer is capa (asking access.visitor on a public route and in
// render.page) beside an access provider named "members" that answers the
// gold tier to the session cookie "ok".
func visitorServer(t *testing.T) (http.Handler, *Server, *pluginhost.Runtime) {
	t.Helper()
	h, s := bootRoutes(t)
	rt := capaRuntimeWith(t, s, func(m *sdk.Manifest) {
		m.SDK = "^0.32"
		m.Cookies = nil
		m.Permissions = append(m.Permissions, sdk.PermAccessRead)
		m.Routes = append(m.Routes, sdk.Route{Method: "GET", Path: "/visitor", Public: true})
	})
	if _, err := rt.Grant(context.Background(), "capa", []sdk.Permission{sdk.PermAccessRead}); err != nil {
		t.Fatal(err)
	}
	prov := sdk.Manifest{
		Name: "members", Version: "0.1.0", SDK: "^0.32",
		AccessProvider: true,
		Cookies:        []string{"s", "ref"},
		Config:         map[string]string{"mode": "refuse", "visitor": "gold"},
	}
	prov.Limits.HookTimeoutsMS = map[string]uint64{sdk.AccessCheck.Name: 1000, sdk.AccessVisitor.Name: 1000}
	if st := rt.Load(context.Background(), prov, plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("provider: %s", st.Error)
	}
	return h, s, rt
}

// A6: a page whose render.page filter asked access.visitor is private and
// never stored, so the next visitor does not get the member's answer.
func TestAccessVisitorPagePrivate(t *testing.T) {
	f := newRenderFixture(t)
	_, s, rt := visitorServer(t)
	f.h.pageFilter = pluginhost.NewPageFilter(rt, s.hooks)
	f.next = membersPage

	w := f.get("/visitor", withCookies("hmp_members_s=ok"))
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "members") || !strings.Contains(body, "gold") {
		t.Fatalf("member page: %d\n%s", w.Code, body)
	}
	if got := w.Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Cookie") {
		t.Errorf("Vary = %v", w.Header().Values("Vary"))
	}

	w = f.get("/visitor")
	if body := w.Body.String(); !strings.Contains(body, "public") || strings.Contains(body, "gold") {
		t.Fatalf("an anonymous visitor got the member's page from the cache:\n%s", body)
	}
}

func TestAccessVisitorRoutePrivate(t *testing.T) {
	h, _, _ := visitorServer(t)
	req := httptest.NewRequest("GET", "/p/capa/visitor?cache=public", nil)
	req.AddCookie(&http.Cookie{Name: "hmp_members_s", Value: "ok"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "gold") {
		t.Fatalf("route: %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Cookie") {
		t.Errorf("Vary = %v", rec.Header().Values("Vary"))
	}
}
