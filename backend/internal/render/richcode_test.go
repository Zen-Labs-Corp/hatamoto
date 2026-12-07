package render

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

var tokSpanRE = regexp.MustCompile(`<span class="hm-tok hm-tok--[a-z]">|</span>`)

var tokKindRE = regexp.MustCompile(`hm-tok--[kscn]`)

// stripTokens removes the hm-tok markup and unescapes the text.
func stripTokens(s string) string { return html.UnescapeString(tokSpanRE.ReplaceAllString(s, "")) }

func TestRichCodeLanguages(t *testing.T) {
	t.Parallel()
	cases := []struct{ lang, src string }{
		{"bash", "# check\nif [ -f x ]; then echo \"ok\" 1; fi"},
		{"json", "{\n  \"a\": [1, 2.5, true],\n  \"b\": null\n}"},
		{"yaml", "# cfg\nname: web\nitems:\n  - port: 8080\n  - enabled: true\n"},
		{"go", "package main\nfunc main() {\n\tfmt.Println(\"hi\", 42)\n}"},
		{"js", "const a = 1; // one\nfunction f(x) { return `t${x}`; }"},
		{"ts", "interface A { n: number }\nlet s: string = 'x';"},
		{"html", "<!-- c -->\n<div class=\"a\">hi &amp; bye</div>"},
		{"css", "/* c */\n@media (min-width: 40em) {\n  a { margin: 10px 50%; color: red !important; }\n}"},
		{"sql", "-- c\nSELECT count(*) FROM t WHERE a = 'it''s' AND b > 3;"},
		{"bash", "\necho hi"},
		{"go", "\n\tx := 1 // lead"},
		{"js", "\"abc\nnext"},
		{"bash", "echo '<b>' & \"a<b\" $# a#b"},
		{"go", "s := `raw\n\"line` + \"\\\"q\""},
	}
	for _, tc := range cases {
		t.Run(tc.lang+"/"+tc.src[:min(len(tc.src), 8)], func(t *testing.T) {
			t.Parallel()
			rules := richLang(tc.lang)
			if rules == nil {
				t.Fatalf("no rules for %q", tc.lang)
			}
			out := tokenizeCode(rules, tc.src)
			if !tokKindRE.MatchString(out) {
				t.Errorf("no token in %q", out)
			}
			if got := stripTokens(out); got != tc.src {
				t.Errorf("round trip: got %q want %q", got, tc.src)
			}
			if strings.Contains(out, "<b>") || strings.Contains(out, "<div") {
				t.Errorf("unescaped markup in %q", out)
			}
		})
	}
}

func TestRichCodeAliases(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"sh", "zsh", "yml", "tsx", "javascript", "htm", "xml"} {
		if richLang(n) == nil {
			t.Errorf("alias %q unresolved", n)
		}
	}
	if richLang("cobol") != nil {
		t.Error("cobol should be unknown")
	}
	if got := tokenizeCode(nil, "<b>"); got != "&lt;b&gt;" {
		t.Errorf("nil rules: %q", got)
	}
}

func TestRichCodeNumbersAndFuncs(t *testing.T) {
	t.Parallel()
	if out := tokenizeCode(richLang("js"), "x1"); strings.Contains(out, "hm-tok--n") {
		t.Errorf("x1 got a number span: %q", out)
	}
	for _, n := range []string{"42", "0x1F", "1.5e3"} {
		want := `<span class="hm-tok hm-tok--n">` + n + `</span>`
		if out := tokenizeCode(richLang("go"), "v = "+n); !strings.Contains(out, want) {
			t.Errorf("%s: %q lacks %q", n, out, want)
		}
	}
	if out := tokenizeCode(richLang("go"), "foo(1)"); !strings.Contains(out, `hm-tok--f">foo<`) {
		t.Errorf("func: %q", out)
	}
	if out := tokenizeCode(richLang("sql"), "SELECT 1"); !strings.Contains(out, `hm-tok--k">SELECT<`) {
		t.Errorf("sql keyword: %q", out)
	}
}
