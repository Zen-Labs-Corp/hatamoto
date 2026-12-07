package render

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	accessBefore = "<p>public teaser</p>"
	accessAfter  = "<p>gated sentence</p>"
	accessCut    = `<hr class="hm-cut">`
)

// accessEngine builds an engine whose layout prints only the body. The gate
// section comes from a plugin registered for members_gate; themeGate, when
// set, is a theme section of the same type.
func accessEngine(t *testing.T, pluginGate, themeGate string) *Engine {
	t.Helper()
	reg := newPluginRegistry()
	if pluginGate != "" {
		if err := reg.registerSection("access", "members_gate", pluginGate); err != nil {
			t.Fatal(err)
		}
	}
	theme := fstest.MapFS{
		"theme.json":        mapFile(`{"name":"ea","version":"1.0.0"}`),
		"layouts/base.html": mapFile(`[{{.Body}}]`),
	}
	if themeGate != "" {
		theme["sections/members_gate.html"] = mapFile(themeGate)
	}
	e, err := newEngine(Options{Layers: []fs.FS{theme, DefaultFS()}}, reg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func accessView(body string, a *EntryAccessView) *PageView {
	v := minimalView()
	v.Kind = KindSingle
	v.EntityID = "e1"
	v.Attrs = map[string]any{"content": body}
	v.EntryAccess = a
	return v
}

const pluginGateSrc = `{{define "section-members_gate"}}<aside class="plugin-gate">join {{.Content.level}}</aside>{{end}}`

func gateView(granted bool) *EntryAccessView {
	return &EntryAccessView{Gated: true, Granted: granted, GateType: "members_gate", GateContent: map[string]any{"level": "members"}}
}

func TestEntryAccessRefusedShowsTeaserAndGate(t *testing.T) {
	e := accessEngine(t, pluginGateSrc, "")
	// The server already replaced the body with the teaser; the gated part is
	// also dropped here should it ever arrive.
	out := renderToString(t, e, accessView(accessBefore+accessCut+accessAfter, gateView(false)))
	if !strings.Contains(out, accessBefore) || !strings.Contains(out, "plugin-gate") {
		t.Errorf("teaser or gate missing: %s", out)
	}
	if strings.Contains(out, "gated sentence") || strings.Contains(out, "hm-gated") || strings.Contains(out, "hm-cut") {
		t.Errorf("refused reader got gated markup: %s", out)
	}
	if strings.Index(out, "public teaser") > strings.Index(out, "plugin-gate") {
		t.Errorf("gate must follow the teaser: %s", out)
	}
}

func TestEntryAccessThemeGateWinsOverPlugin(t *testing.T) {
	e := accessEngine(t, pluginGateSrc, `{{define "section-members_gate"}}<aside class="theme-gate">theme</aside>{{end}}`)
	out := renderToString(t, e, accessView(accessBefore, gateView(false)))
	if !strings.Contains(out, "theme-gate") || strings.Contains(out, "plugin-gate") {
		t.Errorf("theme gate should win: %s", out)
	}
}

func TestEntryAccessNoGateDefinitionIsTeaserOnly(t *testing.T) {
	e := accessEngine(t, "", "")
	out := renderToString(t, e, accessView(accessBefore+accessCut+accessAfter, gateView(false)))
	if !strings.Contains(out, accessBefore) || strings.Contains(out, "gated sentence") || strings.Contains(out, "<!--") {
		t.Errorf("want teaser only, no comment: %s", out)
	}
	// No gate type at all: same.
	a := gateView(false)
	a.GateType = ""
	out = renderToString(t, accessEngine(t, pluginGateSrc, ""), accessView(accessBefore, a))
	if strings.Contains(out, "plugin-gate") || strings.Contains(out, "<!--") {
		t.Errorf("empty gate type rendered a gate: %s", out)
	}
}

func TestEntryAccessGrantedWrapsAfterCut(t *testing.T) {
	e := accessEngine(t, pluginGateSrc, "")
	out := renderToString(t, e, accessView(accessBefore+accessCut+accessAfter, gateView(true)))
	want := "[" + accessBefore + `<div class="hm-gated">` + accessAfter + "</div>]"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
	if strings.Contains(out, "plugin-gate") {
		t.Error("granted reader got the gate")
	}
}

func TestEntryAccessPublicCutIsRemoved(t *testing.T) {
	e := accessEngine(t, pluginGateSrc, "")
	for _, a := range []*EntryAccessView{nil, {}} {
		out := renderToString(t, e, accessView(accessBefore+accessCut+accessAfter, a))
		if out != "["+accessBefore+accessAfter+"]" {
			t.Errorf("access %v: got %q", a, out)
		}
	}
}

func TestEntryAccessAbsentLeavesBodyUntouched(t *testing.T) {
	e := accessEngine(t, "", "")
	var b bytes.Buffer
	if err := e.RenderPage(&b, accessView("<p>plain</p>", nil)); err != nil {
		t.Fatal(err)
	}
	if b.String() != "[<p>plain</p>]" {
		t.Errorf("got %q", b.String())
	}
}
