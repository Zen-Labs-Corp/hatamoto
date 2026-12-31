package render

import (
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	factEntryA = "0b6f7f3e-8a5c-4c52-9d0e-1a2b3c4d5e6f"
	factEntryB = "11111111-2222-3333-4444-555555555555"
)

// factSpanHTML is the stored span of one fact.
func factSpanHTML(entry, field string) string {
	return `<span class="hm-fact" data-fact-entry="` + entry + `" data-fact-field="` + field + `"></span>`
}

// factData is a DataSource that resolves facts from a fixed map and counts the calls.
type factData struct {
	DataSource
	attrs map[string]map[string]any
	fail  bool
	calls int
	asked [][]string
	langs []string
}

// FactEntries answers from the fixed map, or fails.
func (f *factData) FactEntries(ids []string, locale string) (map[string]map[string]any, bool) {
	f.calls++
	f.asked = append(f.asked, ids)
	f.langs = append(f.langs, locale)
	if f.fail {
		return nil, false
	}
	out := map[string]map[string]any{}
	for _, id := range ids {
		if a, ok := f.attrs[id]; ok {
			out[id] = a
		}
	}
	return out, true
}

// factEngine builds an engine whose layout prints the body and a second rich-text attribute.
func factEngine(t *testing.T, data DataSource, log *slog.Logger) *Engine {
	t.Helper()
	theme := fstest.MapFS{
		"theme.json":        mapFile(`{"name":"fa","version":"1.0.0"}`),
		"layouts/base.html": mapFile(`[{{.Body}}|{{sanitisedHTML .Attrs.extra $}}]`),
	}
	e, err := newEngine(Options{Layers: []fs.FS{theme, DefaultFS()}, Data: data, Logger: log}, newPluginRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// factView is an entry page with a body and an extra rich-text attribute.
func factView(body, extra string) *PageView {
	v := minimalView()
	v.Kind = KindSingle
	v.EntityID = "e1"
	v.Locale = "en"
	v.Attrs = map[string]any{"content": body, "extra": extra}
	return v
}

func TestFactsRenderValueOnceAcrossBodyAndHelper(t *testing.T) {
	d := &factData{attrs: map[string]map[string]any{
		factEntryA: {"hours": map[string]any{"friday": "9 to 5"}, "xss": "<script>alert(1)</script>"},
	}}
	e := factEngine(t, d, nil)
	body := "<p>Open " + factSpanHTML(factEntryA, "hours.friday") + " and " + factSpanHTML(factEntryA, "xss") + "</p>"
	out := renderToString(t, e, factView(body, factSpanHTML(factEntryA, "hours.friday")))
	if !strings.Contains(out, `<span class="hm-fact">9 to 5</span>`) {
		t.Errorf("value missing: %s", out)
	}
	if strings.Contains(out, "<script>alert") || !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("value not escaped: %s", out)
	}
	if strings.Contains(out, "data-fact-entry") {
		t.Errorf("span markers left: %s", out)
	}
	if d.calls != 1 || d.langs[0] != "en" {
		t.Errorf("FactEntries calls = %d (%v), want 1 shared by body and helper", d.calls, d.langs)
	}
}

func TestFactsMissingWarnsOncePerRender(t *testing.T) {
	log, warns := newWarnRecorder()
	d := &factData{attrs: map[string]map[string]any{factEntryB: {"a": "x"}}}
	e := factEngine(t, d, log)
	span := factSpanHTML(factEntryA, "hours.friday")
	out := renderToString(t, e, factView("<p>"+span+span+"</p>", span))
	if strings.Contains(out, "hm-fact") {
		t.Errorf("missing target rendered: %s", out)
	}
	if n := warns("fact target missing"); n != 1 {
		t.Errorf("warnings = %d, want 1", n)
	}
	// A present target with an absent field warns once per field.
	out = renderToString(t, e, factView(factSpanHTML(factEntryB, "nope")+factSpanHTML(factEntryB, "nope"), ""))
	if strings.Contains(out, "hm-fact") {
		t.Errorf("absent field rendered: %s", out)
	}
	if n := warns("fact target missing"); n != 2 {
		t.Errorf("warnings after field miss = %d, want 2", n)
	}
}

func TestFactsWarnNeutralisesLineBreaks(t *testing.T) {
	var buf strings.Builder
	log := slog.New(slog.NewTextHandler(&buf, nil))
	e := factEngine(t, &factData{}, log)
	v := factView("", "")
	e.setFactRoot(v)
	factRaw(v, factEntryA, "a\nlevel=ERROR msg=forged\r")
	out := buf.String()
	if !strings.Contains(out, "fact target missing") {
		t.Fatalf("no warning logged: %q", out)
	}
	if strings.ContainsAny(strings.TrimSuffix(out, "\n"), "\r\n") || strings.Contains(out, "a\nlevel") {
		t.Errorf("raw line break in log: %q", out)
	}
}

func TestFactsEmptyValueNoWarning(t *testing.T) {
	log, warns := newWarnRecorder()
	d := &factData{attrs: map[string]map[string]any{factEntryA: {"note": ""}}}
	out := renderToString(t, factEngine(t, d, log), factView("<p>["+factSpanHTML(factEntryA, "note")+"]</p>", ""))
	if !strings.Contains(out, "[]") || strings.Contains(out, "hm-fact") {
		t.Errorf("empty value: %s", out)
	}
	if n := warns("fact target missing"); n != 0 {
		t.Errorf("warnings = %d, want 0", n)
	}
}

func TestFactsLookupFailureRendersNothing(t *testing.T) {
	log, warns := newWarnRecorder()
	d := &factData{fail: true}
	out := renderToString(t, factEngine(t, d, log), factView("<p>["+factSpanHTML(factEntryA, "a")+"]</p>", ""))
	if !strings.Contains(out, "[]") {
		t.Errorf("failure rendered a value: %s", out)
	}
	if n := warns("fact target missing"); n != 0 {
		t.Errorf("a failed lookup warned %d times", n)
	}
}

func TestFactsCanvasAndNilViewKeepSpans(t *testing.T) {
	span := factSpanHTML(factEntryA, "a")
	if got := expandFacts(span, nil); got != span {
		t.Errorf("nil view changed the text: %s", got)
	}
	d := &factData{attrs: map[string]map[string]any{factEntryA: {"a": "x"}}}
	v := factView(span, "")
	v.Canvas = true
	v.factSrc = d
	if got := expandFacts(span, v); got != span || d.calls != 0 {
		t.Errorf("canvas changed the text or looked up: %s (%d calls)", got, d.calls)
	}
}

func TestFactsKeepOtherMarkupByteEqual(t *testing.T) {
	d := &factData{attrs: map[string]map[string]any{factEntryA: {"a": "x"}}}
	v := minimalView()
	v.factSrc = d
	in := `<p class="a" data-x='1'>Tom &amp; Jerry <br/> <em>hi</em> ` + factSpanHTML(factEntryA, "a") + `<span>keep</span></p>`
	want := `<p class="a" data-x='1'>Tom &amp; Jerry <br/> <em>hi</em> <span class="hm-fact">x</span><span>keep</span></p>`
	if got := expandFacts(in, v); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestFactsNoMarkerNoAllocNoLookup(t *testing.T) {
	d := &factData{}
	v := minimalView()
	v.factSrc = d
	s := "<p>plain <span class=\"x\">text</span></p>"
	if n := testing.AllocsPerRun(100, func() { _ = expandFacts(s, v) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
	if d.calls != 0 {
		t.Errorf("lookups = %d", d.calls)
	}
}

func TestFormatFact(t *testing.T) {
	nl, en := &PageView{Locale: "nl"}, &PageView{Locale: "en"}
	cases := []struct {
		v      *PageView
		raw    any
		format string
		want   string
	}{
		{nl, "1234.5", "number", "1.234,5"},
		{en, "1234.5", "number", "1,234.5"},
		{en, 1234.5, "number", "1,234.5"},
		{en, "n/a", "number", "n/a"},
		{en, 2500000.0, "number", "2,500,000"},
		{en, 1250000, "number", "1,250,000"},
		{nl, "12345678.25", "number", "12.345.678,25"},
		{en, "19.90", "number", "19.90"},
		{en, 0.00001, "number", "0.00001"},
		{en, "2027-01-05", "date", "5 January 2027"},
		{en, "soon", "date", "soon"},
		{en, true, "text", "true"},
		{en, 3.0, "", "3"},
	}
	for _, c := range cases {
		if got := formatFact(c.v, c.raw, c.format); got != c.want {
			t.Errorf("formatFact(%v, %q) = %q, want %q", c.raw, c.format, got, c.want)
		}
	}
}

func TestFactsUnclosedSpanPreservesFollowingContent(t *testing.T) {
	open := strings.TrimSuffix(factSpanHTML(factEntryA, "price"), "</span>")
	for _, tc := range []struct {
		name, body, want string
	}{
		{"paragraph", "<p>Price " + open + "stale</p><p>Keep me</p>", `<p>Price <span class="hm-fact">12</span></p><p>Keep me</p>`},
		{"enclosing inline", "<p><em>Price " + open + "stale</em> Keep me</p>", `<p><em>Price <span class="hm-fact">12</span></em> Keep me</p>`},
		{"nested markup", "<p>Price " + open + "<em>stale</em></span> Keep me</p>", `<p>Price <span class="hm-fact">12</span> Keep me</p>`},
		{"nested span", "<p>Price " + open + "<span>stale</span></span> Keep me</p>", `<p>Price <span class="hm-fact">12</span> Keep me</p>`},
		{"end of input", "Price " + open + "stale", `Price <span class="hm-fact">12</span>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &factData{attrs: map[string]map[string]any{factEntryA: {"price": "12"}}}
			v := factView(tc.body, "")
			v.factSrc = d
			if got := expandFacts(tc.body, v); got != tc.want {
				t.Fatalf("expanded = %q, want %q", got, tc.want)
			}
		})
	}
}
