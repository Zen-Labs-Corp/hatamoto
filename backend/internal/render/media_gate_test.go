package render

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// gateEngine prints the page's sections; the plugin registers members_gate
// when withGate is set.
func gateEngine(t *testing.T, withGate bool) *Engine {
	t.Helper()
	reg := newPluginRegistry()
	if withGate {
		if err := reg.registerSection("access", "members_gate", pluginGateSrc); err != nil {
			t.Fatal(err)
		}
	}
	theme := fstest.MapFS{
		"theme.json":        mapFile(`{"name":"eg","version":"1.0.0"}`),
		"layouts/base.html": mapFile(`[{{range .Blocks}}{{template "section" .}}{{end}}]`),
	}
	e, err := newEngine(Options{Layers: []fs.FS{theme, DefaultFS()}}, reg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRenderGateShowsOnlyGateSection(t *testing.T) {
	e := gateEngine(t, true)
	v := minimalView()
	v.Sections = []Section{{ID: "other", Type: "members_gate", Content: map[string]any{"level": "other"}}}
	var b bytes.Buffer
	if err := e.RenderGate(&b, v, "members_gate", map[string]any{"level": "paid"}, 403); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "join paid") || strings.Contains(out, "join other") {
		t.Errorf("want only the gate section with its content: %s", out)
	}
	if len(v.Sections) != 1 || v.Sections[0].ID != "other" {
		t.Error("caller's view was modified")
	}
}

func TestRenderGateNoSection(t *testing.T) {
	e := gateEngine(t, false)
	for _, typ := range []string{"members_gate", "", "nope"} {
		err := e.RenderGate(&bytes.Buffer{}, minimalView(), typ, nil, 403)
		if !errors.Is(err, ErrNoGateSection) {
			t.Errorf("type %q: err = %v, want ErrNoGateSection", typ, err)
		}
	}
}
