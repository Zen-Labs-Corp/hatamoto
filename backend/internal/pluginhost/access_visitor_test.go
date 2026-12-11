package pluginhost

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/sdk"
)

func TestAccessVisitorPhaseDenied(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold", shares: true})
	bg := context.Background()
	scoped := func(ctx context.Context) context.Context {
		ctx, _ = withVisitorScope(ctx, "capa", func(n string) (string, bool) { v, ok := okCookies[n]; return v, ok })
		return ctx
	}

	if o := r.do(t, sdk.FnAccessVisitor, map[string]any{}); o.Code != sdk.ErrPhaseDenied {
		t.Fatalf("no scope: %+v", o)
	}
	if o := r.visitorAs(t, bg, "capa", "other", okCookies); o.Code != sdk.ErrPhaseDenied {
		t.Fatalf("another plugin's scope: %+v", o)
	}
	rc := RunCtx{RunID: uuid.New(), Plugin: "capa", Name: "import", Phase: sdk.RunPhaseFetch}
	if o := r.visitorAs(t, scoped(WithRun(bg, rc)), "capa", "", nil); o.Code != sdk.ErrPhaseDenied {
		t.Fatalf("in a run: %+v", o)
	}
	if o := r.doCtx(t, scoped(bg), sdk.FnAccessVisitor, map[string]any{"x": 1}); o.Code != sdk.ErrInvalidArgument {
		t.Fatalf("unknown argument: %+v", o)
	}

	// The admin mount sets no scope.
	r2 := newCapaRig(t)
	r2.load(t, func(m *sdk.Manifest) {
		visitorCallerManifest(m)
		m.Routes[len(m.Routes)-1].Public = false
	})
	r2.grant(t, sdk.PermAccessRead)
	rec := httptest.NewRecorder()
	r2.rt.AdminRoutes().Serve(rec, httptest.NewRequest("GET", "/x/", nil), "capa", "visitor", &sdk.HTTPUser{ID: "1", Role: "owner"})
	if !strings.Contains(rec.Body.String(), sdk.ErrPhaseDenied) {
		t.Fatalf("admin route: %d %s", rec.Code, rec.Body)
	}

	// Without access.read the dispatch refuses first and names it.
	r3 := visitorRig(t, visitorOpts{mode: "gold", noRead: true})
	if o := r3.visitorAs(t, bg, "capa", "capa", okCookies); o.Code != sdk.ErrCapabilityDenied || o.Cap != sdk.PermAccessRead {
		t.Fatalf("no grant: %+v", o)
	}
}

// A6: a public route that called access.visitor is never shared-cacheable.
func TestAccessVisitorRouteIsPrivate(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold"})
	public := r.rt.PublicRoutes()
	serve := func(url, rest string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", url, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		public.Serve(rec, req, "capa", rest, nil)
		return rec
	}

	rec := serve("/p/capa/visitor?cache=public", "visitor", &http.Cookie{Name: "hmp_members_s", Value: "ok"})
	if !strings.Contains(rec.Body.String(), `\"level\":\"members\"`) && !strings.Contains(rec.Body.String(), `"level":"members"`) {
		t.Fatalf("body = %s", rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Cookie") {
		t.Fatalf("Vary = %v", rec.Header().Values("Vary"))
	}

	// An anonymous visitor's answer depends on cookies too.
	if got := serve("/p/capa/visitor?cache=public", "visitor").Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
		t.Fatalf("anonymous Cache-Control = %q", got)
	}

	// Control: a route that never asked keeps its headers.
	rec = serve("/p/capa/cache", "cache")
	if got := rec.Header().Get("Cache-Control"); got != "public, s-maxage=600" || len(rec.Header().Values("Vary")) != 0 {
		t.Fatalf("control: Cache-Control %q, Vary %v", got, rec.Header().Values("Vary"))
	}
}

func TestAccessVisitorInRenderPage(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold"})
	pf := NewPageFilter(r.rt, r.engine)
	out := pf.Apply(context.Background(), sdk.PageContext{Path: "/visitor", Cookies: map[string]string{"hmp_members_s": "ok"}})
	if len(out.Blocks) != 1 || !strings.Contains(out.Blocks[0].Title, "members") || !strings.Contains(out.Blocks[0].Title, "gold") {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	out = pf.Apply(context.Background(), sdk.PageContext{Path: "/visitor"})
	if len(out.Blocks) != 1 || !strings.Contains(out.Blocks[0].Title, `public`) {
		t.Fatalf("anonymous blocks = %+v", out.Blocks)
	}
}
