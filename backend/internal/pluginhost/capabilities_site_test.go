package pluginhost

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// site.info needs no permission and answers from every hook, not only runs.
func TestSiteInfoFromEveryHook(t *testing.T) {
	r := newCapaRig(t)
	r.load(t, func(m *sdk.Manifest) {
		m.Permissions = append(m.Permissions, sdk.PermEntitiesFilter)
		m.Routes = append(m.Routes, sdk.Route{Method: "GET", Path: "/site"})
	})
	r.grant(t, sdk.PermEntitiesFilter)
	const want = `"title":"T"`

	t.Run("http", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/x/site", nil)
		rec := httptest.NewRecorder()
		r.rt.AdminRoutes().Serve(rec, req, "capa", "site", &sdk.HTTPUser{ID: "u1", Role: "owner"})
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("GET /site = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("render.page", func(t *testing.T) {
		out := NewPageFilter(r.rt, r.engine).Apply(context.Background(), sdk.PageContext{Path: "/site"})
		if len(out.Blocks) != 1 || !strings.Contains(out.Blocks[0].Title, want) {
			t.Fatalf("blocks = %+v", out.Blocks)
		}
	})

	t.Run("entity.before_save", func(t *testing.T) {
		out, err := r.engine.ApplyStrict(context.Background(), sdk.EntityBeforeSave.Name,
			sdk.EntityDraft{Operation: "create", SchemaSlug: "post", Name: "site?", Slug: "s"})
		if err != nil {
			t.Fatal(err)
		}
		if got := out.(sdk.EntityDraft).Name; got != "site:T" {
			t.Fatalf("name = %q, want site:T", got)
		}
	})

	t.Run("cron", func(t *testing.T) {
		r.sched.mu.Lock()
		fn := r.sched.fns["plugin:capa:tick"]
		r.sched.mu.Unlock()
		// kv is not granted, so the job reports the typed denial after the
		// site.info call, whose result it puts in the same error.
		err := fn(context.Background())
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "capability_denied") {
			t.Fatalf("cron run = %v", err)
		}
	})
}
