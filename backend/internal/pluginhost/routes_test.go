package pluginhost

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

// A route receives a request header beyond the fixed list only when the
// manifest declares it; credentials never arrive.
func TestRouteRequestHeaders(t *testing.T) {
	r := newCapaRig(t)
	r.load(t, func(m *sdk.Manifest) { m.RequestHeaders = []string{"Stripe-Signature"} })
	call := func(g *RouteRegistry, rest string, user *sdk.HTTPUser) map[string]string {
		req := httptest.NewRequest("GET", "/x/"+rest, nil)
		req.Header.Set("Stripe-Signature", "t=1,v1=abc")
		req.Header.Set("X-Other", "no")
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("Cookie", "session=secret")
		rec := httptest.NewRecorder()
		g.Serve(rec, req, "capa", rest, user)
		var echoed sdk.HTTPRequest
		if err := jsonx.UnmarshalPinned(rec.Body.Bytes(), &echoed); err != nil {
			t.Fatalf("%s: %d %s", rest, rec.Code, rec.Body)
		}
		return echoed.Headers
	}
	for name, h := range map[string]map[string]string{
		"admin": call(r.rt.AdminRoutes(), "echo", &sdk.HTTPUser{ID: "u1", Role: "owner"}),
	} {
		if h["stripe-signature"] != "t=1,v1=abc" {
			t.Errorf("%s: declared header missing: %v", name, h)
		}
		for _, no := range []string{"x-other", "authorization", "cookie"} {
			if _, ok := h[no]; ok {
				t.Errorf("%s: %q must not be passed: %v", name, no, h)
			}
		}
	}

	// Undeclared: the header does not arrive.
	r2 := newCapaRig(t)
	r2.load(t, nil)
	if _, ok := call(r2.rt.AdminRoutes(), "echo", &sdk.HTTPUser{ID: "u1", Role: "owner"})["stripe-signature"]; ok {
		t.Error("an undeclared header was passed")
	}

	// Forbidden names fail validation, whatever the case.
	bad := capaManifest(func(m *sdk.Manifest) { m.RequestHeaders = []string{"Authorization"} })
	if err := bad.Validate(); err == nil {
		t.Error("authorization must be refused at Validate")
	}
}

// A public response to a request carrying a cookie the plugin reads is per
// visitor: a shared
// cache must not store it, and it varies on Cookie.
func TestPublicRouteWithCookiesIsNotSharedCacheable(t *testing.T) {
	for name, tc := range map[string]struct {
		cookies []string
		cc      string
		want    string
		vary    bool
	}{
		"cookies, public":   {[]string{"cart"}, "public, max-age=60", "no-store", true},
		"cookies, s-maxage": {[]string{"cart"}, "s-maxage=60", "no-store", true},
		"no cookies":        {nil, "public, max-age=60", "public, max-age=60", false},
	} {
		g := &RouteRegistry{public: true}
		rec := httptest.NewRecorder()
		res := sdk.HTTPResponse{Body: "x"}
		if tc.cc != "" {
			res.Headers = map[string]string{"Cache-Control": tc.cc}
		}
		req := httptest.NewRequest("GET", "/x", nil)
		for _, c := range tc.cookies {
			req.AddCookie(&http.Cookie{Name: PluginCookieName("capa", c), Value: "1"})
		}
		g.writeRouteResponse(rec, req, res, sdk.Manifest{Name: "capa", Cookies: tc.cookies}, false, false)
		if got := rec.Header().Get("Cache-Control"); got != tc.want || (rec.Header().Get("Vary") == "Cookie") != tc.vary {
			t.Errorf("%s: Cache-Control=%q Vary=%q", name, rec.Header().Get("Cache-Control"), rec.Header().Get("Vary"))
		}
	}
}

func routeResp(t *testing.T, m sdk.Manifest, req *http.Request, res sdk.HTTPResponse) *httptest.ResponseRecorder {
	t.Helper()
	g := &RouteRegistry{public: true}
	rec := httptest.NewRecorder()
	g.writeRouteResponse(rec, req, res, m, false, false)
	return rec
}

// A plugin that declares cookies still gets its public Cache-Control for an
// anonymous request (none of its cookies sent); the answer varies on Cookie.
// A request that carries one of its cookies stays no-store.
func TestPublicRouteAnonymousKeepsCacheControl(t *testing.T) {
	m := sdk.Manifest{Name: "capa", Cookies: []string{"cart"}}
	res := sdk.HTTPResponse{Body: "x", Headers: map[string]string{"Cache-Control": "public, max-age=60"}}

	rec := routeResp(t, m, httptest.NewRequest("GET", "/x", nil), res)
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("anonymous: Cache-Control = %q", got)
	}
	if rec.Header().Get("Vary") != "Cookie" {
		t.Errorf("anonymous: Vary = %q, want Cookie", rec.Header().Get("Vary"))
	}

	req := httptest.NewRequest("GET", "/x", nil)
	req.AddCookie(&http.Cookie{Name: PluginCookieName("capa", "cart"), Value: "1"})
	if got := routeResp(t, m, req, res).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("with cookie: Cache-Control = %q, want no-store", got)
	}

	// An unrelated cookie (the admin session, say) does not make it per visitor.
	req = httptest.NewRequest("GET", "/x", nil)
	req.AddCookie(&http.Cookie{Name: "other", Value: "1"})
	if got := routeResp(t, m, req, res).Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("unrelated cookie: Cache-Control = %q", got)
	}

	// A response that sets a cookie is never cached.
	set := res
	set.SetCookies = []sdk.SetCookie{{Name: "cart", Value: "2"}}
	if got := routeResp(t, m, httptest.NewRequest("GET", "/x", nil), set).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("set cookie: Cache-Control = %q, want no-store", got)
	}
}

// A plugin's ETag answers If-None-Match with 304 and no body; a cacheable
// public response without one gets a body hash; private ones get none.
func TestPublicRouteNotModified(t *testing.T) {
	m := sdk.Manifest{Name: "capa"}
	cc := map[string]string{"Cache-Control": "public, max-age=60"}

	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", `"v1"`)
	rec := routeResp(t, m, req, sdk.HTTPResponse{Body: "hello", Headers: map[string]string{"Cache-Control": "public, max-age=60", "ETag": `"v1"`}})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("plugin etag: %d %q", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=60" || rec.Header().Get("Etag") != `"v1"` {
		t.Errorf("304 headers: %v", rec.Header())
	}

	// No match: full answer.
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", `"v0"`)
	if rec = routeResp(t, m, req, sdk.HTTPResponse{Body: "hello", Headers: map[string]string{"ETag": `"v1"`}}); rec.Code != 200 || rec.Body.String() != "hello" {
		t.Fatalf("stale etag: %d %q", rec.Code, rec.Body)
	}

	// Generated validator.
	first := routeResp(t, m, httptest.NewRequest("GET", "/x", nil), sdk.HTTPResponse{Body: "hello", Headers: cc})
	tag := first.Header().Get("Etag")
	if tag == "" {
		t.Fatal("cacheable response got no ETag")
	}
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", tag)
	if rec = routeResp(t, m, req, sdk.HTTPResponse{Body: "hello", Headers: cc}); rec.Code != http.StatusNotModified {
		t.Errorf("generated etag: %d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", tag)
	if rec = routeResp(t, m, req, sdk.HTTPResponse{Body: "changed", Headers: cc}); rec.Code != 200 {
		t.Errorf("changed body: %d", rec.Code)
	}

	// No generated ETag for an uncacheable answer, and POST never gets 304.
	if got := routeResp(t, m, httptest.NewRequest("GET", "/x", nil), sdk.HTTPResponse{Body: "hello"}).Header().Get("Etag"); got != "" {
		t.Errorf("no-store response got ETag %q", got)
	}
	req = httptest.NewRequest("POST", "/x", nil)
	req.Header.Set("If-None-Match", `"v1"`)
	if rec = routeResp(t, m, req, sdk.HTTPResponse{Body: "hello", Headers: map[string]string{"ETag": `"v1"`}}); rec.Code != 200 {
		t.Errorf("POST: %d", rec.Code)
	}
}
