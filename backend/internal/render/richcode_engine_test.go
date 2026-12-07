package render

import (
	"html/template"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

const richCodeBody = `<p>Intro</p>` +
	`<pre><code class="language-bash">if true; then echo &#34;x&#34;; fi</code></pre>` +
	"<pre><code class=\"language-go\">\nfunc main() { println(42) }\n</code></pre>" +
	`<hr class="hm-cut">` +
	`<figure class="hm-code"><figcaption class="hm-code__title">run.sh</figcaption><pre><code class="language-bash">echo hi # c</code></pre></figure>` +
	`<p>Outro</p>`

// richCodeTheme is a fixture theme layer rendering the body of schema "x".
func richCodeTheme(name string, highlight bool) fs.FS {
	manifest := `{"name":"` + name + `","version":"1"}`
	if highlight {
		manifest = `{"name":"` + name + `","version":"1","code":{"highlight":true}}`
	}
	return fstest.MapFS{
		"theme.json":            {Data: []byte(manifest)},
		"layouts/single-x.html": {Data: []byte(`{{define "content"}}{{.Body}}{{end}}`)},
	}
}

func richCodeView(body string) *PageView {
	v := minimalView()
	v.EntityID, v.SchemaSlug, v.Kind = "e1", "x", KindSingle
	v.Attrs = map[string]any{"title": "T", "content": body}
	return v
}

func renderRichCode(t *testing.T, layer fs.FS, body string) string {
	t.Helper()
	e, err := New(Options{Layers: []fs.FS{layer}})
	if err != nil {
		t.Fatal(err)
	}
	return renderToString(t, e, richCodeView(body))
}

func TestRichCodeOffIsIdentical(t *testing.T) {
	out := renderRichCode(t, richCodeTheme("hl-off", false), richCodeBody)
	if strings.Contains(out, "hm-tok") {
		t.Error("tokens without the theme flag")
	}
	compareGolden(t, "richcode-off", mainInner(t, out))
}

func TestRichCodeEngineFlagOn(t *testing.T) {
	out := renderRichCode(t, richCodeTheme("hl-on", true), richCodeBody)
	if !strings.Contains(out, `<code class="language-bash"><span class="hm-tok hm-tok--k">if</span>`) {
		t.Errorf("bash block not highlighted:\n%s", mainInner(t, out))
	}
	if !strings.Contains(out, `<figcaption class="hm-code__title">run.sh</figcaption>`) {
		t.Error("figcaption changed")
	}
	if strings.Contains(out, "hm-cut") {
		t.Error("cut marker still present")
	}
}

func TestThemeHighlightCodeFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		on   bool
		want bool
	}{{false, false}, {true, true}} {
		th, err := LoadTheme(Chain{richCodeTheme("hl", tc.on)})
		if err != nil {
			t.Fatal(err)
		}
		if th.HighlightCode != tc.want {
			t.Errorf("flag %v: HighlightCode = %v", tc.on, th.HighlightCode)
		}
	}
}

func TestHlrichSanitisesString(t *testing.T) {
	t.Parallel()
	got := string(hlrich(`<script>x</script><pre><code class="language-go">func</code></pre>`))
	if strings.Contains(got, "<script") || !strings.Contains(got, "hm-tok--k") {
		t.Errorf("string input: %q", got)
	}
	trusted := string(hlrich(template.HTML(`<div class="hm-gated"><pre><code class="language-go">func</code></pre></div>`)))
	if !strings.Contains(trusted, `<div class="hm-gated">`) || !strings.Contains(trusted, "hm-tok--k") {
		t.Errorf("template.HTML input: %q", trusted)
	}
	if hlrich(42) != "" {
		t.Error("non-string input should give an empty value")
	}

	layer := fstest.MapFS{
		"theme.json":            {Data: []byte(`{"name":"hl-fn","version":"1"}`)},
		"layouts/single-x.html": {Data: []byte(`{{define "content"}}{{hlrich .Attrs.note}}{{end}}`)},
	}
	e, err := New(Options{Layers: []fs.FS{layer}})
	if err != nil {
		t.Fatal(err)
	}
	v := richCodeView("")
	v.Attrs["note"] = `<pre><code class="language-bash">echo 1</code></pre>`
	if out := renderToString(t, e, v); !strings.Contains(out, "hm-tok--k") {
		t.Errorf("hlrich through the engine:\n%s", mainInner(t, out))
	}
}

func TestRichCodeDefaultThemeSingleDoc(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.EntityID, v.SchemaSlug, v.Kind = "e1", "doc", KindSingle
	v.Entity = &EntityView{Title: "Doc", Schema: "doc"}
	v.Attrs = map[string]any{"content": `<pre><code class="language-bash">if true; then echo &#34;x&#34;; fi</code></pre>`}
	out := renderToString(t, e, v)
	if !strings.Contains(out, `<span class="hm-tok hm-tok--k">if</span>`) {
		t.Errorf("default theme did not highlight:\n%s", mainInner(t, out))
	}
}
