package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/testutil"
	"hatamoto.dev/sdk"
)

// eventRoute is an entry of a non-page content type, as a kit seeds it.
func eventRoute(attrs string) *routeResult {
	rr := docRoute(attrs)
	rr.Page.Entity.Schema = &entity.EntitySchema{Slug: "event"}
	return rr
}

// A kit's page_doc on an entry of its own content type reaches render.page
// with the entity context. The plugin registry is process-wide, so this test
// does not run in parallel.
func TestKitPageDocSectionsOnEntityPage(t *testing.T) {
	const plugin = "acme"
	testutil.RequireNoError(t, render.RegisterPluginSection(plugin, "acme_slots", `{{define "section-acme_slots"}}<p>x</p>{{end}}`))
	t.Cleanup(func() { render.RemovePlugin(plugin) })

	attrs := `{"page_doc":{"v":2,"nodes":[{"id":"s1","t":"container","p":{"tag":"section","v1":true},"c":[{"id":"k1","t":"component","p":{"type":"acme_slots","content":{"n":1}}}]}]}}`
	v := pageViewFromRoute(eventRoute(attrs), "https://x.io", "/events/first")
	if v.Doc != nil || len(v.Sections) != 1 || v.Sections[0].Type != "acme_slots" || v.SchemaSlug != "event" {
		t.Fatalf("Doc=%v Sections=%+v SchemaSlug=%q", v.Doc, v.Sections, v.SchemaSlug)
	}

	engine := hooks.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var types []string
	var schema string
	hooks.OnFilter(engine.For(plugin), sdk.RenderPage, 10, func(_ context.Context, in sdk.PageContext) (sdk.PageContext, error) {
		for _, b := range in.Blocks {
			types = append(types, b.Type)
		}
		if in.Entity != nil {
			schema = in.Entity.SchemaSlug
		}
		return in, nil
	})
	h := &renderHandlers{pageFilter: pluginhost.NewPageFilter(nil, engine)}
	v.Entity = &render.EntityView{ID: uuid.NewString(), Slug: "first", Title: "First", Schema: "event"}
	h.applyPageFilter(httptest.NewRequest("GET", "/events/first", nil), "/events/first", "", v)
	if len(types) != 1 || types[0] != "acme_slots" || schema != "event" {
		t.Fatalf("render.page saw blocks %v, entity schema %q", types, schema)
	}
}

func TestKitPageDocWidgetOnEntityPage(t *testing.T) {
	attrs := `{"page_doc":{"v":2,"nodes":[{"id":"w1","t":"acme_book-time","p":{}}]}}`
	v := pageViewFromRoute(eventRoute(attrs), "https://x.io", "/events/first")
	if v.Doc == nil || len(v.Doc.Nodes) == 0 || v.Doc.Nodes[0].T != "acme_book-time" || len(v.Sections) != 0 {
		t.Fatalf("Doc=%+v Sections=%+v", v.Doc, v.Sections)
	}
}
