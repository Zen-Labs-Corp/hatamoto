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

// TestWPAutopLinear runs 1 MiB bodies shaped to hit every pass; a quadratic
// step takes minutes here, the linear ones well under a second.
func TestWPAutopLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("size test")
	}
	bodies := map[string]string{
		"pre":      strings.Repeat("<pre>a\nb</pre>\n", 1<<16),
		"forged":   "<pre>" + strings.Repeat("x", 1<<10) + "</pre>" + strings.Repeat("<pre \x000\x00></pre>", 1<<15),
		"open":     strings.Repeat("<", 1<<20),
		"newlines": strings.Repeat(" \n", 1<<19),
		"li":       strings.Repeat("<p><li", 1<<17),
		"br":       strings.Repeat("<br />\n", 1<<17),
		"script":   strings.Repeat("<script>\n", 1<<17),
		"raw":      strings.Repeat("<style>x\n</style><script>\n", 1<<15),
		"tags":     strings.Repeat("<div\n>x</div>\n\n", 1<<16),
		"quote":    "<p><blockquote \"" + strings.Repeat("<p><blockquote>", 1<<16),
		"comment":  strings.Repeat("<!--\n", 1<<17),
	}
	for name, in := range bodies {
		start := time.Now()
		out := wpautop(in)
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("%s: %v for %d bytes", name, d, len(in))
		}
		if len(out) > 8*len(in)+64 {
			t.Errorf("%s: output %d bytes for %d", name, len(out), len(in))
		}
	}
}
