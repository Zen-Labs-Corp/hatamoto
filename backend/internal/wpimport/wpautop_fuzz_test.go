package wpimport

import (
	"strings"
	"testing"
	"time"
)

// FuzzWPAutop feeds arbitrary bodies to wpautop: a WXR body is untrusted.
func FuzzWPAutop(f *testing.F) {
	for _, s := range []string{"", "a\n\nb", "<pre>x</pre><pre>y</pre>", "<p>\n<li", "<", "<!--", "<![CDATA[", "<script>\n", "\x00", "<pre \x000\x00></pre>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1<<16 {
			return
		}
		out := wpautop(s)
		if strings.Contains(out, "\x00") {
			t.Fatalf("marker leaked: %q", out)
		}
		if len(out) > 8*len(s)+64 {
			t.Fatalf("output %d bytes for %d", len(out), len(s))
		}
	})
}

// TestWPAutopLinear runs bodies shaped to hit every pass at 256 KiB and 1 MiB.
// A quadratic step grows 16x for the 4x size; the linear ones about 4x. The
// ratio, not a wall-clock bound, keeps the test steady on a loaded machine.
func TestWPAutopLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("size test")
	}
	// bodies builds each shape from n repeats; n=1 is 256 KiB.
	bodies := func(n int) map[string]string {
		return map[string]string{
			"pre":      strings.Repeat("<pre>a\nb</pre>\n", n<<14),
			"forged":   "<pre>" + strings.Repeat("x", 1<<10) + "</pre>" + strings.Repeat("<pre \x000\x00></pre>", n<<13),
			"open":     strings.Repeat("<", n<<18),
			"newlines": strings.Repeat(" \n", n<<17),
			"li":       strings.Repeat("<p><li", n<<15),
			"br":       strings.Repeat("<br />\n", n<<15),
			"script":   strings.Repeat("<script>\n", n<<15),
			"raw":      strings.Repeat("<style>x\n</style><script>\n", n<<13),
			"tags":     strings.Repeat("<div\n>x</div>\n\n", n<<14),
			"quote":    "<p><blockquote \"" + strings.Repeat("<p><blockquote>", n<<14),
			"comment":  strings.Repeat("<!--\n", n<<15),
		}
	}
	run := func(in string) (time.Duration, string) {
		start := time.Now()
		out := wpautop(in)
		return time.Since(start), out
	}
	small := bodies(1)
	for name, in := range bodies(4) {
		dSmall, _ := run(small[name])
		d, out := run(in)
		// A floor keeps a few-millisecond small run from inflating the ratio.
		if ratio := float64(d) / float64(max(dSmall, 50*time.Millisecond)); ratio > 16 {
			t.Errorf("%s: %v for %d bytes vs %v for %d (x%.1f)", name, d, len(in), dSmall, len(small[name]), ratio)
		}
		if d > 60*time.Second {
			t.Errorf("%s: %v for %d bytes", name, d, len(in))
		}
		if len(out) > 8*len(in)+64 {
			t.Errorf("%s: output %d bytes for %d", name, len(out), len(in))
		}
	}
}
