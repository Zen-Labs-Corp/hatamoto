package render

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var richFixedMarkupRE = regexp.MustCompile(`<pre>|</pre>|<code class="language-[a-z]+">|</code>|<span class="hm-tok hm-tok--[a-z]">|</span>`)

func TestRichCodeEscapesInput(t *testing.T) {
	t.Parallel()
	hostile := []string{
		`&lt;script&gt;alert(1)&lt;/script&gt; &#34;x`,
		`&#34;&lt;/code&gt;&lt;script&gt;`,
		`&lt;!--`,
		`*/&lt;/span&gt;`,
		"\x00",
		"\xff\xfe\"",
	}
	for _, h := range hostile {
		in := `<pre><code class="language-js">` + h + `</code></pre>`
		out := highlightRichCode(in)
		if strings.Contains(out, "<script") {
			t.Errorf("%q: script in %q", h, out)
		}
		if rest := richFixedMarkupRE.ReplaceAllString(out, ""); strings.ContainsAny(rest, "<>") {
			t.Errorf("%q: stray markup in %q", h, out)
		}
	}
}

func FuzzHighlightRichCode(f *testing.F) {
	for _, s := range []string{
		`<pre><code class="language-js">&lt;script&gt;alert(1)&lt;/script&gt; &#34;x</code></pre>`,
		`<pre><code class="language-bash">echo &#34;hi&#34; # c</code></pre>`,
		`<pre> <code class="language-go">` + "\n" + `x := 1</code></pre>`,
		`<pre><code class="language-sql">SELECT 'a' -- c</code></pre>`,
		`<pre><code class="language-html">&lt;!-- x --&gt;</code></pre>`,
		`<pre><code class="language-js">a<br>b</code></pre>`,
		`<p>no code</p><pre><code>plain</code></pre>`,
		`<pre><code class="language-css">/*`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := highlightRichCode(in)
		if strings.Contains(out, "<script") && !strings.Contains(in, "<script") {
			t.Fatalf("script appeared: %q -> %q", in, out)
		}
		if !strings.Contains(in, "language-") && out != in {
			t.Fatalf("changed without language-: %q -> %q", in, out)
		}
	})
}

func TestRichCodeCaps(t *testing.T) {
	t.Parallel()
	open, closeTag := `<pre><code class="language-bash">`, `</code></pre>`
	big := open + strings.Repeat("echo hi # c\n", (2<<20)/12) + closeTag
	start := time.Now()
	out := highlightRichCode(big)
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("2 MB block took %v", d)
	}
	if out != big || strings.Contains(out, "hm-tok") {
		t.Error("2 MB block was not left plain")
	}

	// About 47 KB of output per block: five fit the page budget, the sixth does not.
	body := strings.Repeat("var "+strings.Repeat("a", 196)+"\n", 200)
	block := `<pre><code class="language-js">` + body + closeTag
	got := strings.Split(highlightRichCode(strings.Repeat(block, 6)), "</pre>")
	for i := 0; i < 6; i++ {
		if want := i < 5; strings.Contains(got[i], "hm-tok") != want {
			t.Errorf("block %d highlighted=%v, want %v", i, !want, want)
		}
	}
}

func TestRichCodeRoundTrip(t *testing.T) {
	t.Parallel()
	in := `<p>a &amp; b</p><hr class="hm-cut">` +
		"<pre><code class=\"language-go\">\nx := 1 // c\n</code></pre>" +
		"<pre>\n  <code class=\"language-bash\">echo &#34;hi&#34; &lt;b&gt;</code></pre>" +
		`<pre><code class="language-cobol">MOVE &#34;a&#34;</code></pre>` +
		`<pre><code class="language-js">let a<br>= 1</code></pre>` +
		`<p>tail</p>`
	out := highlightRichCode(in)

	blockRE := regexp.MustCompile(`(?s)(<code class="language-(?:go|bash)">)(.*?)(</code>)`)
	skeleton := func(s string) string { return blockRE.ReplaceAllString(s, "$1$3") }
	if skeleton(in) != skeleton(out) {
		t.Errorf("bytes outside highlighted code changed:\n in %q\nout %q", skeleton(in), skeleton(out))
	}
	inBlocks, outBlocks := blockRE.FindAllStringSubmatch(in, -1), blockRE.FindAllStringSubmatch(out, -1)
	if len(inBlocks) != 2 || len(outBlocks) != 2 {
		t.Fatalf("blocks: %d in, %d out", len(inBlocks), len(outBlocks))
	}
	for i := range inBlocks {
		if !strings.Contains(outBlocks[i][2], "hm-tok--") {
			t.Errorf("block %d not highlighted: %q", i, outBlocks[i][2])
		}
		if got, want := stripTokens(outBlocks[i][2]), stripTokens(inBlocks[i][2]); got != want {
			t.Errorf("block %d text: got %q want %q", i, got, want)
		}
	}
	for _, plain := range []string{`<code class="language-cobol">MOVE &#34;a&#34;</code>`, `<code class="language-js">let a<br>= 1</code>`} {
		if !strings.Contains(out, plain) {
			t.Errorf("block not left as is: %q", plain)
		}
	}
	if again := highlightRichCode(out); again != out {
		t.Errorf("not idempotent:\n%q\n%q", out, again)
	}
	const noPre = `<p>x</p><code class="language-go">x</code>`
	if highlightRichCode(noPre) != noPre {
		t.Error("input without <pre changed")
	}
}

func TestRichCodeFigureUntouched(t *testing.T) {
	t.Parallel()
	const open, inner, closeTag = `<figure class="hm-code"><figcaption class="hm-code__title">install.sh</figcaption><pre><code class="language-bash">`,
		`echo &#34;hi&#34; # c`, `</code></pre></figure>`
	out := highlightRichCode(open + inner + closeTag)
	if !strings.Contains(out, "hm-tok--k") {
		t.Errorf("not highlighted: %q", out)
	}
	if !strings.HasPrefix(out, open) || !strings.HasSuffix(out, closeTag) {
		t.Errorf("figure bytes changed: %q", out)
	}
}

func TestRichCodeKeepsWordCountAndExcerpt(t *testing.T) {
	t.Parallel()
	body := `<p>Intro text.</p>` +
		`<pre><code class="language-js">const x = foo(1, "a b"); // note here</code></pre>` +
		`<pre><code class="language-bash">echo "hi there" # c</code></pre>` +
		`<pre><code class="language-go">func main() { x := 42 }</code></pre>` +
		`<pre><code class="language-json">{"k": [1, true]}</code></pre><p>End.</p>`
	hl := highlightRichCode(body)
	if hl == body {
		t.Fatal("body was not highlighted")
	}
	if a, b := WordCount(hl), WordCount(body); a != b {
		t.Errorf("WordCount highlighted=%d plain=%d", a, b)
	}
	if a, b := excerptFn(hl, 500), excerptFn(body, 500); a != b {
		t.Errorf("excerpt highlighted=%q plain=%q", a, b)
	}
}

func TestRichCodePageBudgetCountsOutput(t *testing.T) {
	t.Parallel()
	block := `<pre><code class="language-js">` + strings.Repeat("1 ", 1000) + `</code></pre>`
	in := strings.Repeat(block, 20)
	out := highlightRichCode(in)
	if len(out) > len(in)+richCodePageMax {
		t.Errorf("output %d bytes, want at most %d", len(out), len(in)+richCodePageMax)
	}
	parts := strings.Split(out, "</pre>")
	if !strings.Contains(parts[0], "hm-tok") {
		t.Error("first block was not highlighted")
	}
	if last := parts[len(parts)-2]; strings.Contains(last, "hm-tok") {
		t.Error("last block was highlighted past the page budget")
	}
}
