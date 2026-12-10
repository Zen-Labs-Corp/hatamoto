package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func linkTo(href string) (string, error) {
	path, frag, _ := strings.Cut(href, "#")
	path = strings.TrimSuffix(strings.TrimPrefix(path, "../"), ".md")
	out := "/docs/" + path
	if frag != "" {
		out += "#" + frag
	}
	return out, nil
}

func conv(t *testing.T, md string) string {
	t.Helper()
	out, err := Convert(md, linkTo)
	if err != nil {
		t.Fatalf("Convert(%q): %v", md, err)
	}
	return out
}

func TestConvertBlocks(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"heading and paragraph":  {"## Title\n\nsome *em* and **strong** text\nsecond line", "<h2>Title</h2>\n<p>some <em>em</em> and <strong>strong</strong> text\nsecond line</p>\n"},
		"h3 and h4":              {"### A\n#### B", "<h3>A</h3>\n<h4>B</h4>\n"},
		"rule":                   {"a\n\n---\n\nb", "<p>a</p>\n<hr>\n<p>b</p>\n"},
		"blockquote":             {"> quoted **x**\n> more", "<blockquote>\n<p>quoted <strong>x</strong>\nmore</p>\n</blockquote>\n"},
		"fenced code":            {"```go\nif a < b && c {\n}\n```", "<pre><code class=\"language-go\">if a &lt; b &amp;&amp; c {\n}</code></pre>\n"},
		"fence no language":      {"```\nx\n```", "<pre><code>x</code></pre>\n"},
		"inline code":            {"use `<div> & more` now", "<p>use <code>&lt;div&gt; &amp; more</code> now</p>\n"},
		"escapes":                {"a < b & c > d", "<p>a &lt; b &amp; c &gt; d</p>\n"},
		"snake case literal":     {"set MAX_UPLOAD_SIZE and _x_ here", "<p>set MAX_UPLOAD_SIZE and <em>x</em> here</p>\n"},
		"escaped star":           {`a \* b`, "<p>a * b</p>\n"},
		"table":                  {"| A | B |\n|---|:-:|\n| 1 | `x\\|y` |\n| 2 | **z** |", "<table>\n<thead>\n<tr><th>A</th><th>B</th></tr>\n</thead>\n<tbody>\n<tr><td>1</td><td><code>x|y</code></td></tr>\n<tr><td>2</td><td><strong>z</strong></td></tr>\n</tbody>\n</table>\n"},
		"bullets":                {"- a\n- b\n  continued", "<ul>\n<li>a</li>\n<li>b\ncontinued</li>\n</ul>\n"},
		"numbered":               {"1. one\n2. two", "<ol>\n<li>one</li>\n<li>two</li>\n</ol>\n"},
		"nested list":            {"- a\n  - b\n    1. c\n- d", "<ul>\n<li>a\n<ul>\n<li>b\n<ol>\n<li>c</li>\n</ol>\n</li>\n</ul>\n</li>\n<li>d</li>\n</ul>\n"},
		"list ends at paragraph": {"- a\n\ntext", "<ul>\n<li>a</li>\n</ul>\n<p>text</p>\n"},
	}
	for name, tc := range cases {
		if got := conv(t, tc.in); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}

func TestConvertCallout(t *testing.T) {
	t.Parallel()
	for _, k := range [][3]string{{"NOTE", "note", "Note"}, {"TIP", "tip", "Tip"}, {"WARNING", "warning", "Warning"}, {"CAUTION", "danger", "Caution"}} {
		want := "<div class=\"hm-callout hm-callout--" + k[1] + "\">\n<p class=\"hm-callout__title\">" + k[2] + "</p>\n<p>body</p>\n</div>\n"
		if got := conv(t, "> [!"+k[0]+"]\n> body"); got != want {
			t.Errorf("%s:\n got %q\nwant %q", k[0], got, want)
		}
	}
	if got, want := conv(t, ">[!NOTE]\n>body"), "<div class=\"hm-callout hm-callout--note\">\n<p class=\"hm-callout__title\">Note</p>\n<p>body</p>\n</div>\n"; got != want {
		t.Errorf("no space:\n got %q\nwant %q", got, want)
	}
	got := conv(t, "> [!TIP]\n> - a\n> - b\n>\n> use `x` and [l](#f)\n>\n> ```sh\n> ls\n> ```")
	for _, frag := range []string{
		"<div class=\"hm-callout hm-callout--tip\">\n",
		"<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n",
		"<code>x</code>",
		`<a href="#f">l</a>`,
		"<pre><code class=\"language-sh\">ls</code></pre>\n",
	} {
		if !strings.Contains(got, frag) {
			t.Errorf("missing %q in %q", frag, got)
		}
	}
	if !strings.HasSuffix(got, "</pre>\n</div>\n") {
		t.Errorf("div not closed after content: %q", got)
	}
}

func TestConvertCodeTitle(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"lang and title": {"```bash title=\"install.sh\"\necho hi\n```", "<figure class=\"hm-code\">\n<figcaption class=\"hm-code__title\">install.sh</figcaption>\n<pre><code class=\"language-bash\">echo hi</code></pre>\n</figure>\n"},
		"title only":     {"```title=\"x\"\ny\n```", "<figure class=\"hm-code\">\n<figcaption class=\"hm-code__title\">x</figcaption>\n<pre><code>y</code></pre>\n</figure>\n"},
		"tilde escaped":  {"~~~go title=\"a & <b>\"\nz\n~~~", "<figure class=\"hm-code\">\n<figcaption class=\"hm-code__title\">a &amp; &lt;b&gt;</figcaption>\n<pre><code class=\"language-go\">z</code></pre>\n</figure>\n"},
		"title as lang":  {"```title\nz\n```", "<pre><code class=\"language-title\">z</code></pre>\n"},
	}
	for name, tc := range cases {
		if got := conv(t, tc.in); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}

func TestConvertLinks(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"[x](../themes/layout.md#toc)":          `<p><a href="/docs/themes/layout#toc">x</a></p>`,
		"[x](page.md)":                          `<p><a href="/docs/page">x</a></p>`,
		"[x](https://example.com/a?b=1&c)":      `<p><a href="https://example.com/a?b=1&amp;c">x</a></p>`,
		"[x](#frag)":                            `<p><a href="#frag">x</a></p>`,
		`[x](/blog/hello "T")`:                  `<p><a href="/blog/hello" title="T">x</a></p>`,
		"[`c` **b**](mailto:a@example.com)":     `<p><a href="mailto:a@example.com"><code>c</code> <strong>b</strong></a></p>`,
		"![alt *x*](https://example.com/i.png)": `<p><img src="https://example.com/i.png" alt="alt x"></p>`,
		"![a](img/local.png)":                   `<p><img src="img/local.png" alt="a"></p>`,
		"plain [not a link] text":               `<p>plain [not a link] text</p>`,
	}
	for in, want := range cases {
		if got := strings.TrimSpace(conv(t, in)); got != want {
			t.Errorf("%q:\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestConvertLeavesMdLinksWithoutResolver(t *testing.T) {
	t.Parallel()
	out, err := Convert("[x](a.md)", nil)
	if err != nil || !strings.Contains(out, `href="a.md"`) {
		t.Fatalf("%q %v", out, err)
	}
}

func TestConvertErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, sub string }{
		"h1":                {"para\n\n# Title", "line 3: h1"},
		"h5":                {"##### x", "line 1: headings deeper"},
		"raw block html":    {"ok\n\n<div>x</div>", "line 3: raw HTML"},
		"raw inline html":   {"a <b>bold</b>", "line 1: raw HTML"},
		"html comment":      {"a <!-- c -->", "raw HTML"},
		"indented code":     {"para\n\n    code", "line 3: indented code"},
		"unclosed fence":    {"x\n```go\ncode", "line 2: code fence is never closed"},
		"odd fence":         {"```go {x}\ncode\n```", "unsupported code fence"},
		"unquoted title":    {"```go title=x\ncode\n```", "code fence title must be"},
		"empty title":       {"```go title=\"\"\ncode\n```", "code fence title must be"},
		"blank title":       {"```go title=\"  \"\ncode\n```", "code fence title must be"},
		"long title":        {"```go title=\"" + strings.Repeat("a", 121) + "\"\ncode\n```", "code fence title must be"},
		"glued title":       {"```bashtitle=\"x\"\ncode\n```", "code fence title must be"},
		"quote in title":    {"```go title=\"a\"b\"\ncode\n```", "code fence title must be"},
		"unclosed code":     {"a `b", "unclosed inline code"},
		"js link":           {"[x](javascript:alert(1))", "scheme"},
		"data image":        {"![x](data:image/png;base64,AAAA)", "image scheme"},
		"http image":        {"![x](http://example.com/a.png)", "image scheme"},
		"ragged table row":  {"| A | B |\n|---|---|\n| 1 |", "line 3: table row"},
		"error in quote":    {"x\n\n> a\n> <i>b</i>", "line 3"},
		"unknown callout":   {"> [!FOO]\n> x", `line 1: unknown callout type "FOO"`},
		"lowercase callout": {"> [!note]\n> x", `unknown callout type "note"`},
		"important callout": {"> [!IMPORTANT]\n> x", `unknown callout type "IMPORTANT"`},
		"text after marker": {"> [!NOTE] x", "must be alone"},
		"empty callout":     {"> [!NOTE]\n>", "is empty"},
		"error in callout":  {"para\n\n> [!NOTE]\n> <kbd>x</kbd>", "line 4"},
		"error in list":     {"- a\n- <i>b</i>", "line 2"},
	}
	for name, tc := range cases {
		_, err := Convert(tc.in, linkTo)
		if err == nil || !strings.Contains(err.Error(), tc.sub) {
			t.Errorf("%s: err = %v, want containing %q", name, err, tc.sub)
		}
	}
}

func TestConvertLinkResolverError(t *testing.T) {
	t.Parallel()
	_, err := Convert("[x](gone.md)", func(string) (string, error) { return "", errString("no such page") })
	if err == nil || !strings.Contains(err.Error(), "no such page") || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("err = %v", err)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// Copy of the server rich-text policy (backend/internal/entity/sanitize.go).
var (
	allowedTags = setOf("h1 h2 h3 h4 h5 h6 p br hr div span ul ol li strong em b i u s blockquote code pre figure figcaption table thead tbody tr th td a img")
	allowedAttr = map[string]map[string]bool{
		"*":   setOf("class"),
		"a":   setOf("href title rel target"),
		"img": setOf("src alt title width height loading"),
	}
)

func setOf(s string) map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Fields(s) {
		m[f] = true
	}
	return m
}

var (
	tagScanRe  = regexp.MustCompile(`<(/?)([A-Za-z][A-Za-z0-9]*)((?:\s+[a-z-]+="[^"]*")*)\s*/?>`)
	anyAngleRe = regexp.MustCompile(`<[^>]*>?`)
	attrScanRe = regexp.MustCompile(`([a-z-]+)="`)
)

// TestConvertAllowlist checks every tag and attribute of a rich sample against
// the policy copy, using only a regex scan (no HTML parser).
func TestConvertAllowlist(t *testing.T) {
	t.Parallel()
	sample := "## Heading\n\nText with **b**, *i*, `c<x>` and [link](../a/b.md#c) and [ext](https://example.com).\n\n" +
		"![pic](https://example.com/p.png)\n\n> quote\n\n- a\n  - b\n1. n\n\n---\n\n" +
		"```sh\necho \"<hi>\" && ls\n```\n\n```sh title=\"a<b>.sh\"\nls\n```\n\n> [!WARNING]\n> careful\n\n| H | I |\n|---|---|\n| `a` | [l](#x) |\n\n### Sub\n#### Deep\n"
	out := conv(t, sample)
	if got, want := len(anyAngleRe.FindAllString(out, -1)), len(tagScanRe.FindAllString(out, -1)); got != want {
		t.Fatalf("output has %d angle brackets groups but %d well formed tags:\n%s", got, want, out)
	}
	for _, m := range tagScanRe.FindAllStringSubmatch(out, -1) {
		tag := m[2]
		if !allowedTags[tag] {
			t.Errorf("tag <%s> is not allowlisted", tag)
		}
		for _, a := range attrScanRe.FindAllStringSubmatch(m[3], -1) {
			if !allowedAttr["*"][a[1]] && !allowedAttr[tag][a[1]] {
				t.Errorf("attribute %s on <%s> is not allowlisted", a[1], tag)
			}
		}
	}
	for _, banned := range []string{" id=", " style=", "<details", "<kbd", "<sup", "<dl"} {
		if strings.Contains(out, banned) {
			t.Errorf("output contains %q", banned)
		}
	}
}

func TestConvertListItemBlocks(t *testing.T) {
	t.Parallel()
	link := func(h string) (string, error) { return h, nil }
	cases := map[string]struct{ in, want string }{
		"fence under a step": {
			"1. Run:\n\n   ```bash\n   make <x>\n   ```\n2. Done.\n",
			"<ol>\n<li>Run:\n<pre><code class=\"language-bash\">make &lt;x&gt;</code></pre></li>\n<li>Done.</li>\n</ol>\n",
		},
		"fence without blank line": {
			"- a\n  ```\n  x\n  ```\n- b\n",
			"<ul>\n<li>a\n<pre><code>x</code></pre></li>\n<li>b</li>\n</ul>\n",
		},
		"table under a step": {
			"1. See:\n\n   | A | B |\n   |---|---|\n   | 1 | 2 |\n\n2. Next.\n",
			"<ol>\n<li>See:\n<table>\n<thead>\n<tr><th>A</th><th>B</th></tr>\n</thead>\n<tbody>\n<tr><td>1</td><td>2</td></tr>\n</tbody>\n</table></li>\n<li>Next.</li>\n</ol>\n",
		},
		"paragraph table and fence in one item": {
			"1. Intro\n\n   More text.\n\n   | A |\n   |---|\n   | 1 |\n\n   ```sh\n   ls\n   ```\n2. Done.\n",
			"<ol>\n<li>Intro\n<p>More text.</p>\n<table>\n<thead>\n<tr><th>A</th></tr>\n</thead>\n<tbody>\n<tr><td>1</td></tr>\n</tbody>\n</table>\n<pre><code class=\"language-sh\">ls</code></pre></li>\n<li>Done.</li>\n</ol>\n",
		},
		"two fences in one item": {
			"1. Run:\n\n   ```bash\n   a\n   ```\n\n   ```bash\n   b\n   ```\n\n2. Next.\n",
			"<ol>\n<li>Run:\n<pre><code class=\"language-bash\">a</code></pre>\n<pre><code class=\"language-bash\">b</code></pre></li>\n<li>Next.</li>\n</ol>\n",
		},
		"fence then continuation paragraph": {
			"1. Run:\n\n   ```bash\n   a\n   ```\n\n   Then wait.\n\n2. Next.\n",
			"<ol>\n<li>Run:\n<pre><code class=\"language-bash\">a</code></pre>\n<p>Then wait.</p></li>\n<li>Next.</li>\n</ol>\n",
		},
		"nested list then fence": {
			"- a\n  - b\n\n  ```\n  x\n  ```\n- c\n",
			"<ul>\n<li>a\n<ul>\n<li>b</li>\n</ul>\n<pre><code>x</code></pre></li>\n<li>c</li>\n</ul>\n",
		},
		"one list across blocks keeps numbering": {
			"3. Three\n\n   ```\n   x\n   ```\n\n4. Four\n",
			"<ol>\n<li>Three\n<pre><code>x</code></pre></li>\n<li>Four</li>\n</ol>\n",
		},
	}
	for name, c := range cases {
		got, err := Convert(c.in, link)
		if err != nil || got != c.want {
			t.Errorf("%s:\n got %q (%v)\nwant %q", name, got, err, c.want)
		}
	}
	for name, in := range map[string]string{
		"unclosed fence": "- a\n  ```\n  x\n",
		"shallow fence":  "1. a\n ```\n x\n ```\n",
	} {
		if _, err := Convert(in, link); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestConvertDetails(t *testing.T) {
	t.Parallel()
	got := conv(t, "::: details If it fails: `x` & b < c?\nChange `a`.\n\n```\n:::\n```\n:::\n\nafter")
	want := "<details class=\"hm-details\">\n<summary>If it fails: <code>x</code> &amp; b &lt; c?</summary>\n<p>Change <code>a</code>.</p>\n<pre><code>:::</code></pre>\n</details>\n<p>after</p>\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestConvertContainerErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"unclosed":             {"a\n\n::: details S\nbody", "line 3: ::: details is never closed"},
		"unclosed fence":       {"::: details S\n```\n:::\n", "line 2: code fence is never closed"},
		"unclosed inner":       {"::: tabs\n@tab A\n::: details D\nx\n@tab B\ny", "line 3: ::: details is never closed"},
		"unclosed inner tabs":  {"::: details A\n::: tabs\n@tab A\nx\n@tab B\ny", "line 2: ::: tabs is never closed"},
		"unclosed outer only":  {"::: tabs\n@tab A\n::: details D\nx\n:::\n@tab B\ny", "line 1: ::: tabs is never closed"},
		"unclosed inner fence": {"::: details A\n::: tabs\n```\nx", "line 3: code fence is never closed"},
		"unknown":              {"x\n::: warn\nb\n:::", "line 2: unknown block"},
		"stray closer":         {"a\n\n:::", "line 3: stray :::"},
		"no summary":           {"::: details\nb\n:::", "line 1: ::: details needs a summary"},
		"empty body":           {"::: details S\n\n:::", "line 1: ::: details has no body"},
		"nested same":          {"::: details A\nx\n\n::: details B\ny\n:::\n:::", "line 4: a ::: details block cannot sit inside"},
		"error in body":        {"::: details A\nfine\n\n# h1\n:::", "line 4: h1 is not allowed"},
		"error in summary":     {"::: details a <b>\nx\n:::", "line 1:"},
	}
	for name, tc := range cases {
		_, err := Convert(tc.in, linkTo)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestConvertSteps(t *testing.T) {
	t.Parallel()
	in := "::: steps\n1. **One**\n\n   Text.\n\n2. Two\n\n   ```bash\n   a\n   :::\n   ```\n\n   ::: details More\n   Inside.\n   :::\n:::\n"
	want := "<ol class=\"hm-steps\">\n<li><strong>One</strong>\n<p>Text.</p></li>\n<li>Two\n<pre><code class=\"language-bash\">a\n:::</code></pre>\n<details class=\"hm-details\">\n<summary>More</summary>\n<p>Inside.</p>\n</details></li>\n</ol>\n"
	if got := conv(t, in); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestConvertStepsErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"bullets":      {"::: steps\n- a\n:::", "line 2: ::: steps must hold exactly one numbered list"},
		"paragraph":    {"::: steps\nhello\n:::", "line 2: ::: steps must hold"},
		"trailing":     {"x\n::: steps\n1. a\n\ntail\n:::", "line 5: ::: steps must hold"},
		"two lists":    {"::: steps\n1. a\n\n- b\n:::", "line 4: ::: steps must hold"},
		"empty":        {"::: steps\n\n:::", "line 1: ::: steps has no body"},
		"text":         {"::: steps now\n1. a\n:::", "line 1: ::: steps takes no text"},
		"nested same":  {"::: steps\n1. a\n\n   ::: steps\n   1. b\n   :::\n:::", "line 4: a ::: steps block cannot sit inside"},
		"error inside": {"::: steps\n1. a\n\n   # h\n:::", "line 4: h1 is not allowed"},
	}
	for name, tc := range cases {
		_, err := Convert(tc.in, linkTo)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestConvertTabs(t *testing.T) {
	t.Parallel()
	in := "::: tabs\n@tab One `a`\nFirst.\n\n```\n@tab\n:::\n```\n\n@tab Two\n::: details Inner\nx\n:::\n\n@tab Three\n1. a\n:::\n"
	want := "<div class=\"hm-tabs\">\n" +
		"<div class=\"hm-tabs__panel\">\n<p class=\"hm-tabs__label\">One <code>a</code></p>\n<p>First.</p>\n<pre><code>@tab\n:::</code></pre>\n</div>\n" +
		"<div class=\"hm-tabs__panel\">\n<p class=\"hm-tabs__label\">Two</p>\n<details class=\"hm-details\">\n<summary>Inner</summary>\n<p>x</p>\n</details>\n</div>\n" +
		"<div class=\"hm-tabs__panel\">\n<p class=\"hm-tabs__label\">Three</p>\n<ol>\n<li>a</li>\n</ol>\n</div>\n</div>\n"
	if got := conv(t, in); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, bad := range []string{"id=", "role=", "aria-", "data-", "<button"} {
		if strings.Contains(conv(t, in), bad) {
			t.Errorf("output holds %q", bad)
		}
	}
}

func TestConvertTabsInsideSteps(t *testing.T) {
	t.Parallel()
	out := conv(t, "::: steps\n1. Pick\n\n   ::: tabs\n   @tab A\n   a\n   @tab B\n   b\n   :::\n:::\n")
	if !strings.Contains(out, "<li>Pick\n<div class=\"hm-tabs\">") {
		t.Fatalf("tabs not inside the step: %s", out)
	}
}

func TestConvertTabsErrors(t *testing.T) {
	t.Parallel()
	seven := "::: tabs\n"
	for _, l := range "abcdefg" {
		seven += "@tab " + string(l) + "\nx\n"
	}
	cases := map[string]struct{ in, want string }{
		"one tab":        {"x\n::: tabs\n@tab A\nx\n:::", "line 2: ::: tabs needs 2 to 6 @tab sections, found 1"},
		"no tab":         {"::: tabs\nhello\n:::", "line 2: ::: tabs content must sit under an @tab"},
		"seven tabs":     {seven + ":::", "line 1: ::: tabs needs 2 to 6"},
		"outside":        {"a\n\n@tab A\nb", "line 3: @tab is only allowed"},
		"empty label":    {"::: tabs\n@tab A\nx\n@tab\ny\n:::", "line 4: @tab needs a label"},
		"empty panel":    {"::: tabs\n@tab A\nx\n@tab B\n\n:::", "line 4: @tab \"B\" has no content"},
		"text":           {"::: tabs now\n@tab A\nx\n@tab B\ny\n:::", "line 1: ::: tabs takes no text"},
		"nested same":    {"::: tabs\n@tab A\n::: tabs\n@tab B\nx\n@tab C\ny\n:::\n@tab D\nz\n:::", "line 3: a ::: tabs block cannot"},
		"unclosed":       {"::: tabs\n@tab A\nx\n@tab B\ny", "line 1: ::: tabs is never closed"},
		"mistyped tabs":  {"::: tabs\n@tab A\nx\n@tabs B\ny\n:::", "line 4: \"@tabs B\" looks like a mistyped @tab"},
		"mistyped case":  {"::: tabs\n@tab A\nx\n@Tab B\ny\n:::", "line 4: \"@Tab B\" looks like a mistyped @tab"},
		"mistyped colon": {"::: tabs\n@tab A\nx\n@tab: B\ny\n:::", "line 4: \"@tab: B\" looks like"},
		"mistyped space": {"::: tabs\n@tab A\nx\n@ tab B\ny\n:::", "line 4: \"@ tab B\" looks like"},
		"mistyped first": {"::: tabs\n@Tab A\nx\n@tab B\ny\n:::", "line 2: \"@Tab A\" looks like"},
		"body error":     {"::: tabs\n@tab A\nx\n@tab B\ny\n\n# h\n:::", "line 7: h1 is not allowed"},
		"nested at tab":  {"::: tabs\n@tab A\nx\n::: details D\n@tab B\n:::\n@tab C\ny\n:::", "line 5: @tab is only allowed"},
	}
	for name, tc := range cases {
		_, err := Convert(tc.in, linkTo)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// The same fixture backs the core sanitiser test: what the converter writes is
// what the rich-text policy keeps, byte for byte.
func TestConvertDocsBlocksFixture(t *testing.T) {
	t.Parallel()
	md := "::: steps\n1. **Save this file as `compose.yml`**\n\n   Put it in an empty folder.\n\n2. **Start it**\n\n   ```bash\n   docker compose up -d\n   ```\n:::\n\n" +
		"::: tabs\n@tab On my computer (Docker)\nThis page.\n@tab On a Linux server\nStart with [Install the binary](install-binary.md).\n:::\n\n" +
		"::: details If something went wrong: port 8090 is in use\nChange `\"8090:8090\"` to `\"8091:8090\"`.\n:::\n"
	want, err := os.ReadFile("../../internal/entity/testdata/docs-blocks.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := conv(t, md); got != string(want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Details inside a tabs panel and inside a steps item. Like docs-blocks.html, the
// fixture is shared with the core sanitiser test.
func TestConvertDetailsInTabsAndSteps(t *testing.T) {
	t.Parallel()
	md := "::: tabs\n@tab A\n::: details More\nInside A.\n:::\n@tab B\nb\n:::\n\n" +
		"::: steps\n1. One\n\n   ::: details More\n   Inside.\n   :::\n:::\n"
	want, err := os.ReadFile("../../internal/entity/testdata/docs-blocks-nested.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := conv(t, md); got != string(want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestConvertTabsKeepsAtText(t *testing.T) {
	t.Parallel()
	got := conv(t, "::: tabs\n@tab A\n@handle and a@tab.example\n\n@table\n\n@tabby\n\n@tab.example\n\n@tab-foo\n\n@tab B\n::: details D\n@tabs x\n:::\n\n```\n@Tab y\n```\n:::\n")
	for _, want := range []string{"<p>@handle and a@tab.example</p>", "<p>@table</p>", "<p>@tab.example</p>", "<p>@tab-foo</p>", "@tabs x", "@Tab y"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}
