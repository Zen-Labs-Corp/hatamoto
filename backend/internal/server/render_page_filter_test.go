package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/testutil"
	"hatamoto.dev/sdk"
)

// A section of a plugin's own type on a page the render.page chain ran over is
// flagged live-only; core and theme types are not. The plugin registry is
// process-wide, so these tests do not run in parallel.
func TestPageFilterMarksPluginSections(t *testing.T) {
	const plugin = "acme-live"
	testutil.RequireNoError(t, render.RegisterPluginSection(plugin, "live_panel", `{{define "section-live_panel"}}<p>x</p>{{end}}`))
	t.Cleanup(func() { render.RemovePlugin(plugin) })

	tests := []struct {
		name     string
		in       []render.Section
		retype   map[string]string
		wantLive []bool
	}{
		{"retyped block", []render.Section{{ID: "a", Type: "content"}, {ID: "b", Type: "hero"}}, map[string]string{"a": "live_panel"}, []bool{true, false}},
		{"same-type fill", []render.Section{{ID: "a", Type: "live_panel"}, {ID: "b", Type: "hero"}}, nil, []bool{true, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine := hooks.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
			hooks.OnFilter(engine.For("spy"), sdk.RenderPage, 10, func(_ context.Context, in sdk.PageContext) (sdk.PageContext, error) {
				for i := range in.Blocks {
					if typ, ok := tc.retype[in.Blocks[i].ID]; ok {
						in.Blocks[i].Type = typ
					}
					if in.Blocks[i].Type == "live_panel" {
						in.Blocks[i].Content = map[string]any{"filled": true}
					}
				}
				return in, nil
			})
			h := &renderHandlers{pageFilter: pluginhost.NewPageFilter(nil, engine)}
			v := &render.PageView{Sections: tc.in}
			h.applyPageFilter(httptest.NewRequest("GET", "/s", nil), "/s", "", v)
			for i, want := range tc.wantLive {
				if got := v.Sections[i].NeedsLive; got != want {
					t.Errorf("section %s (%s): NeedsLive = %v, want %v", v.Sections[i].ID, v.Sections[i].Type, got, want)
				}
			}
		})
	}
}
