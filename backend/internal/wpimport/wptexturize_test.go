package wpimport

import (
	"strings"
	"testing"
	"time"
)

// TestTexturize checks texturize against the output of WordPress's own
// function for the same inputs.
func TestTexturize(t *testing.T) {
	tests := []struct{ in, want string }{
		{"<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\"Quoted\" text -- with a dash", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n“Quoted” text — with a dash"},
		{"<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\n\"Quoted\" text -- with a dash", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\n“Quoted” text — with a dash"},
		{"Intro line\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>", "Intro line\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>"},
		{"<strong>Heading</strong>\nSome text", "<strong>Heading</strong>\nSome text"},
		{"<strong>Heading</strong>\n<p>Body</p>", "<strong>Heading</strong>\n<p>Body</p>"},
		{"<pre>a\n\nb</pre>\ntext", "<pre>a\n\nb</pre>\ntext"},
		{"Line one<br>\n<br/>Line two", "Line one<br>\n<br/>Line two"},
		{"text\n<script>a\nb</script>", "text\n<script>a\nb</script>"},
		{"<a\nhref=\"https://example.com\">y</a>", "<a\nhref=\"https://example.com\">y</a>"},
		{"<blockquote>Quote</blockquote>", "<blockquote>Quote</blockquote>"},
		{"<table>\n<tr>\n<td>a\nb</td>\n</tr>\n</table>", "<table>\n<tr>\n<td>a\nb</td>\n</tr>\n</table>"},
		{"<div>Inside</div>", "<div>Inside</div>"},
		{"<div>\nInside\n</div>", "<div>\nInside\n</div>"},
		{"First para\nsecond line\n\n<figure><img src=\"/x.png\"></figure>\n\n<h2>Head</h2>", "First para\nsecond line\n\n<figure><img src=\"/x.png\"></figure>\n\n<h2>Head</h2>"},
		{"", ""},
		{"   \n  ", "   \n  "},
		{"a\r\nb\r\n\r\nc", "a\r\nb\r\n\r\nc"},
		{"<select>\n<option>a</option>\n<option>b</option>\n</select>", "<select>\n<option>a</option>\n<option>b</option>\n</select>"},
		{"<figure><img src=\"x\">\n<figcaption>c</figcaption>\n</figure>", "<figure><img src=\"x\">\n<figcaption>c</figcaption>\n</figure>"},
		{"one<br />\ntwo", "one<br />\ntwo"},
		{"<hr>\ntext", "<hr>\ntext"},
		{"It's 9' tall and 12\" wide... a 2x4 (tm) --- ok - fine 'tis", "It’s 9′ tall and 12″ wide… a 2×4 ™ — ok – fine ’tis"},
		{"<code>\"x\" -- y</code> \"z\"", "<code>\"x\" -- y</code> “z”"},
		{"[code]\"x\"[/code] \"y\" [gallery ids=\"1,2\"]", "[code]\"x\"[/code] “y” [gallery ids=\"1,2\"]"},
		{"<a title=\"it's -- \">\"Link\"</a>", "<a title=\"it's -- \">“Link”</a>"},
		{"He said \"hello\" and 'bye'", "He said “hello” and ‘bye’"},
		{"'99 was a year, \"42\" ok, '0.42' fine", "’99 was a year, “42” ok, ‘0.42’ fine"},
		{"xn--foo and 1-2 and 1--2", "xn--foo and 1-2 and 1–2"},
		{"<pre class=\"x\">\"q\"</pre> \"r\"", "<pre class=\"x\">\"q\"</pre> “r”"},
		{"\"<em>emph</em>\"", "“<em>emph</em>“"},
		{`[contact-form-7 id="1" title="Contact"]`, `[contact-form-7 id="1" title="Contact"]`},
		{"a <!-- it's \"x\" --> b", "a <!-- it's \"x\" --> b"},
		{"<style>a { content: \"x\" }</style> \"y\"", "<style>a { content: \"x\" }</style> “y”"},
		{"[[gallery ids=\"1\"]] \"z\"", "[[gallery ids=\"1\"]] “z”"},
		{"a\x00b \"c\"", "a\uFFFDb “c”"},
	}
	for _, tt := range tests {
		if got := texturize(tt.in); got != tt.want {
			t.Errorf("texturize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// checkTagsKept fails unless every closed tag of s survives in out, in order.
// An unclosed "<" is text (txTagLen is 0) and must still advance the walk.
func checkTagsKept(t *testing.T, s, out string) {
	t.Helper()
	clean := strings.ReplaceAll(s, "\x00", "\uFFFD")
	pos := 0
	for i := 0; i < len(clean); {
		if clean[i] != '<' {
			i++
			continue
		}
		n := txTagLen(clean[i:])
		if n == 0 { // unclosed: plain text, not a tag
			i++
			continue
		}
		tag := clean[i : i+n]
		j := strings.Index(out[pos:], tag)
		if j < 0 {
			t.Errorf("tag %q lost or changed: %q -> %q", tag, s, out)
			return
		}
		pos += j + len(tag)
		i += n
	}
}

// FuzzTexturize: arbitrary bodies must not panic, leak a marker, rewrite a
// tag, or grow without bound.
func FuzzTexturize(f *testing.F) {
	for _, s := range []string{"", "it's \"a\" -- b", "<code>'x'</code>", "[code]\"x\"[/code]", "<", "[a <", "<!--", "'99'", "1x1x2", "\x00", "''\"\"''"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1<<16 {
			return
		}
		out := texturize(s)
		if strings.Contains(out, "\x00") {
			t.Fatalf("marker leaked: %q", out)
		}
		if len(out) > 3*len(s)+16 {
			t.Fatalf("output %d bytes for %d", len(out), len(s))
		}
		checkTagsKept(t, s, out)
	})
}

// TestTexturizeUnclosedAngle: FuzzTexturize's tag walk once spun forever on
// an unclosed "<" because txTagLen is 0 there.
func TestTexturizeUnclosedAngle(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, s := range []string{"<", "a < b", "[a <", "<b>x</b> <"} {
			checkTagsKept(t, s, texturize(s))
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("tag walk did not finish")
	}
}

// TestTexturizeLinear runs 1 MiB bodies shaped to hit every rule; a
// quadratic step takes minutes here.
func TestTexturizeLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("size test")
	}
	bodies := map[string]string{
		"quotes":    strings.Repeat(`'"`, 1<<19),
		"spaced":    strings.Repeat(`"a `, 1<<18),
		"dashes":    strings.Repeat("--", 1<<19),
		"times":     strings.Repeat("1x1x", 1<<18),
		"code":      strings.Repeat("<code>", 1<<17),
		"shortcode": strings.Repeat("[code]", 1<<17),
		"comment":   strings.Repeat("<!--", 1<<18),
		"years":     strings.Repeat("'99'", 1<<18),
		"brackets":  strings.Repeat("[a <", 1<<18),
		"open":      strings.Repeat("[a ", 1<<19) + ">",
	}
	for name, in := range bodies {
		start := time.Now()
		out := texturize(in)
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("%s: %v for %d bytes", name, d, len(in))
		}
		if len(out) > 3*len(in)+16 {
			t.Errorf("%s: output %d bytes for %d", name, len(out), len(in))
		}
	}
}

// TestTexturizeKeepsEmbedURLs: WordPress embeds a bare URL line and
// [embed]URL[/embed] before texturizing, so the "--" in a video id must stay.
func TestTexturizeKeepsEmbedURLs(t *testing.T) {
	const url = "https://www.youtube.com/watch?v=dQw4w9--XcQ"
	for name, in := range map[string]string{
		"bare":  "Intro -- text\n\n" + url + "\n\nOutro",
		"embed": "Intro -- text\n\n[embed]" + url + "[/embed]\n\nOutro",
	} {
		c := Convert(in, true)
		if !strings.Contains(c.HTML, "dQw4w9--XcQ") || c.Embeds != 1 {
			t.Errorf("%s: embeds=%d html=%s", name, c.Embeds, c.HTML)
		}
		if !strings.Contains(c.HTML, "Intro — text") {
			t.Errorf("%s: surrounding text not texturized: %s", name, c.HTML)
		}
	}
}

// TestTexturizeUnclosedLess: a "<" with no ">" after it is text, not a tag.
func TestTexturizeUnclosedLess(t *testing.T) {
	if got, want := texturize(`1 < 2 -- "x"`), "1 < 2 — “x”"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
