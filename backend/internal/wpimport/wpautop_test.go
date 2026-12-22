package wpimport

import (
	"strings"
	"testing"
)

// TestWPAutop checks wpautop against the output of WordPress's own function
// for the same inputs.
func TestWPAutop(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"issue sample", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\"Quoted\" text -- with a dash", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n<p>\"Quoted\" text -- with a dash</p>\n"},
		{"issue sample blank line", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\n\"Quoted\" text -- with a dash", "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n<p>\"Quoted\" text -- with a dash</p>\n"},
		{"inline first chunk", "Intro line\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>", "<p>Intro line</p>\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n"},
		{"strong line text", "<strong>Heading</strong>\nSome text", "<p><strong>Heading</strong><br />\nSome text</p>\n"},
		{"strong line before p", "<strong>Heading</strong>\n<p>Body</p>", "<p><strong>Heading</strong></p>\n<p>Body</p>\n"},
		{"pre keeps blank lines", "<pre>a\n\nb</pre>\ntext", "<pre>a\n\nb</pre>\n<p>text</p>\n"},
		{"double br", "Line one<br>\n<br/>Line two", "<p>Line one</p>\n<p>Line two</p>\n"},
		{"script keeps newlines", "text\n<script>a\nb</script>", "<p>text<br />\n<script>a\nb</script></p>\n"},
		{"newline inside tag", "<a\nhref=\"https://example.com\">y</a>", "<p><a\nhref=\"https://example.com\">y</a></p>\n"},
		{"blockquote", "<blockquote>Quote</blockquote>", "<blockquote><p>Quote</p></blockquote>\n"},
		{"table cell newline", "<table>\n<tr>\n<td>a\nb</td>\n</tr>\n</table>", "<table>\n<tr>\n<td>a<br />\nb</td>\n</tr>\n</table>\n"},
		{"div inline", "<div>Inside</div>", "<div>Inside</div>\n"},
		{"div multiline", "<div>\nInside\n</div>", "<div>\nInside\n</div>\n"},
		{"figure and heading", "First para\nsecond line\n\n<figure><img src=\"/x.png\"></figure>\n\n<h2>Head</h2>", "<p>First para<br />\nsecond line</p>\n<figure><img src=\"/x.png\"></figure>\n<h2>Head</h2>\n"},
		{"empty", "", ""},
		{"whitespace only", "   \n  ", ""},
		{"crlf", "a\r\nb\r\n\r\nc", "<p>a<br />\nb</p>\n<p>c</p>\n"},
		{"option", "<select>\n<option>a</option>\n<option>b</option>\n</select>", "<p><select><option>a</option><option>b</option></select></p>\n"},
		{"figcaption", "<figure><img src=\"x\">\n<figcaption>c</figcaption>\n</figure>", "<figure><img src=\"x\"><figcaption>c</figcaption></figure>\n"},
		{"existing br", "one<br />\ntwo", "<p>one<br />\ntwo</p>\n"},
		{"hr", "<hr>\ntext", "<hr>\n<p>text</p>\n"},
		{"typography untouched", "It's 9' tall and 12\" wide... a 2x4 (tm) --- ok - fine 'tis", "<p>It's 9' tall and 12\" wide... a 2x4 (tm) --- ok - fine 'tis</p>\n"},
		{"code untouched", "<code>\"x\" -- y</code> \"z\"", "<p><code>\"x\" -- y</code> \"z\"</p>\n"},
		{"shortcode untouched", "[code]\"x\"[/code] \"y\" [gallery ids=\"1,2\"]", "<p>[code]\"x\"[/code] \"y\" [gallery ids=\"1,2\"]</p>\n"},
		{"attribute untouched", "<a title=\"it's -- \">\"Link\"</a>", "<p><a title=\"it's -- \">\"Link\"</a></p>\n"},
		{"quotes untouched", "He said \"hello\" and 'bye'", "<p>He said \"hello\" and 'bye'</p>\n"},
		{"year quotes untouched", "'99 was a year, \"42\" ok, '0.42' fine", "<p>'99 was a year, \"42\" ok, '0.42' fine</p>\n"},
		{"dashes untouched", "xn--foo and 1-2 and 1--2", "<p>xn--foo and 1-2 and 1--2</p>\n"},
		{"pre then text", "<pre class=\"x\">\"q\"</pre> \"r\"", "<pre class=\"x\">\"q\"</pre>\n<p> \"r\"</p>\n"},
		{"emphasis quotes untouched", "\"<em>emph</em>\"", "<p>\"<em>emph</em>\"</p>\n"},
	}
	for _, tt := range tests {
		if got := wpautop(tt.in); got != tt.want {
			t.Errorf("%s: wpautop(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
}

// TestWPAutopForgedPlaceholder: text shaped like the marker that stands in for
// a <pre> block must not bring the block back a second time.
func TestWPAutopForgedPlaceholder(t *testing.T) {
	got := wpautop("<pre>x</pre>" + "<pre \x00" + "0\x00></pre>")
	if n := strings.Count(got, "x"); n != 1 {
		t.Errorf("block restored %d times: %q", n, got)
	}
	if strings.Contains(got, "\x00") {
		t.Errorf("NUL left in output: %q", got)
	}
}

// TestWPAutopUnclosedLess: WordPress only treats "<" as a tag when a ">"
// follows, so the blank line after "1 < 2" still splits the paragraphs.
func TestWPAutopUnclosedLess(t *testing.T) {
	if got := strings.Count(wpautop("1 < 2\n\nsecond para"), "<p>"); got != 2 {
		t.Errorf("got %d paragraphs: %q", got, wpautop("1 < 2\n\nsecond para"))
	}
}
