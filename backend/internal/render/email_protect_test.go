package render

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const emailPage = `<!doctype html><html><head><title>hi@example.org</title><script type="application/ld+json">{"email":"hi@example.org"}</script></head><body>%s</body></html>`

func wrap(body string) string { return strings.Replace(emailPage, "%s", body, 1) }

func TestEmailProtectEncodes(t *testing.T) {
	out := string(protectEmails([]byte(wrap(`<p><a href="mailto:hi@example.org">hi@example.org</a></p>`))))
	body := out[strings.Index(out, "<body>"):]
	if strings.Contains(body, "hi@example.org") || strings.Contains(strings.ToLower(body), "mailto:") {
		t.Fatalf("body still literal: %s", body)
	}
	if !strings.Contains(out, `{"email":"hi@example.org"}`) || !strings.Contains(out, "<title>hi@example.org</title>") {
		t.Errorf("head changed: %s", out)
	}
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	var href, text string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key == "href" {
					href = a.Val
				}
			}
			text = n.FirstChild.Data
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if href != "mailto:hi@example.org" || text != "hi@example.org" {
		t.Errorf("parsed href=%q text=%q", href, text)
	}
}

func TestEmailProtectHrefForms(t *testing.T) {
	for _, tc := range []struct{ name, in string }{
		{"upper", `<a href="MAILTO:a@b.org">x</a>`},
		{"query", `<a href="mailto:a@b.org?subject=a&amp;body=b">x</a>`},
		{"unquoted", `<a href=mailto:a@b.org>x</a>`},
		{"single", `<a class="c" href='mailto:a@b.org' id=z>x</a>`},
	} {
		out := string(protectEmails([]byte(tc.in)))
		if strings.Contains(strings.ToLower(out), "mailto") || strings.Contains(out, "a@b.org") {
			t.Errorf("%s: literal left: %s", tc.name, out)
		}
		if !strings.HasSuffix(out, ">x</a>") {
			t.Errorf("%s: tail changed: %s", tc.name, out)
		}
	}
	got := string(protectEmails([]byte(`<a href="mailto:a@b.org?subject=a&amp;body=b">x</a>`)))
	if !strings.Contains(got, "&#63;subject&#61;a&#38;body") && !strings.Contains(got, "&#63;&#115;") {
		t.Errorf("query not encoded as references: %s", got)
	}
}

func TestEmailProtectLiteralZones(t *testing.T) {
	for _, in := range []string{
		`<script>var a="a@b.org"</script>`,
		`<style>/* a@b.org */</style>`,
		`<textarea>a@b.org</textarea>`,
		`<code>a@b.org</code>`,
		`<pre>a@b.org <b>a@b.org</b></pre>`,
		`<!-- a@b.org -->`,
		`<input value="a@b.org"><meta content="a@b.org"><div data-m="a@b.org"></div><img alt="a@b.org">`,
		`<a href="tel:+41790000000">+41</a>`,
		`<a title=" href=mailto:a@b.org" href="/x">x</a>`,
		`<p>photo@2x.png and @handle</p>`,
	} {
		if out := string(protectEmails([]byte(in))); out != in {
			t.Errorf("changed:\n in: %s\nout: %s", in, out)
		}
	}
}

func TestEmailProtectIdentity(t *testing.T) {
	in := wrap(`<p class=a  id="b">Hello &amp; welcome <br/><img src=x.png alt="y"></p><!-- c --><a href="/mailing">mail</a>`)
	if out := protectEmails([]byte(in)); !bytes.Equal(out, []byte(in)) {
		t.Errorf("not identical: %s", out)
	}
	in2 := wrap(`<p>Write to <b>x@y.org</b>, class="k"  <i  >z</i></p>`)
	out := string(protectEmails([]byte(in2)))
	if strings.Contains(out, "x@y.org") || !strings.Contains(out, `, class="k"  <i  >z</i></p>`) {
		t.Errorf("surroundings changed: %s", out)
	}
}

// literalAddrOutsideSkips returns a text token of page that still holds an
// address while it sits outside head, code, scripts and the other skip tags.
// Each skip tag has its own depth, so a stray end tag of another skip tag
// (</script> inside <pre>) does not end the skipped region.
func literalAddrOutsideSkips(page []byte) string {
	z := html.NewTokenizer(bytes.NewReader(page))
	var depth [len(emailSkipTags)]int
	skip, inHead, rawNext := 0, false, false
	for {
		tt := z.Next()
		skipText := rawNext
		rawNext = false
		switch tt {
		case html.ErrorToken:
			return ""
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if string(name) == "head" && tt == html.StartTagToken {
				inHead = true
			}
			if i := skipIndex(name); i >= 0 {
				if tt == html.StartTagToken {
					depth[i]++
					skip++
				} else {
					rawNext = emailRawText[string(name)]
				}
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == "head" {
				inHead = false
			}
			if i := skipIndex(name); i >= 0 && depth[i] > 0 {
				depth[i]--
				skip--
			}
		case html.TextToken:
			if skip > 0 || inHead || skipText {
				continue
			}
			for _, m := range emailAddr.FindAll(z.Raw(), -1) {
				if !assetName.Match(m) {
					return string(z.Raw())
				}
			}
		}
	}
}

func FuzzProtectEmails(f *testing.F) {
	f.Add(wrap(`<a href="mailto:a@b.org">a@b.org</a>`))
	f.Add(`<a href=`)
	f.Add(`<p>a@b.co<script>a@b.co`)
	f.Add(wrap(`<DIV CLASS=a>x@y.org</DIV><svg><linearGradient></linearGradient></svg>`))
	f.Add(wrap(`<pre>a@b.org<p>c@d.org`))
	f.Add(wrap(`<p>&ampfoo@x.org &lt;a@b.org&gt; logo@2x.png</p>`))
	f.Add(wrap(`<svg><title/></svg><script>"a@b.org"</script><p>c@d.org</p>`))
	f.Add(`<pre></sCript >0@0.AA0`)               // a stray end tag of another skip tag keeps <pre> open
	f.Add("<a@b.org><a href=mailto:\x00\u0080x>") // NUL and C1 controls decode to other characters; the tag name keeps the second pass on
	f.Fuzz(func(t *testing.T, s string) {
		out := protectEmails([]byte(s))
		if !emailAddr.MatchString(s) && !containsFold([]byte(s), "mailto") {
			if !bytes.Equal(out, []byte(s)) {
				t.Fatalf("changed without a match: %q -> %q", s, out)
			}
			return
		}
		if again := protectEmails(out); !bytes.Equal(again, out) {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, out, again)
		}
		if tok := literalAddrOutsideSkips(out); tok != "" {
			t.Fatalf("literal address left in %q (input %q)", tok, s)
		}
	})
}

func BenchmarkProtectEmails(b *testing.B) {
	in := []byte(wrap(strings.Repeat(`<p>Text <a href="/x">link</a> and a@b.org</p>`, 500)))
	b.SetBytes(int64(len(in)))
	for b.Loop() {
		protectEmails(in)
	}
}

func TestEmailProtectKeepsTagCase(t *testing.T) {
	for _, in := range []string{
		`<DIV CLASS=a>x@y.org</DIV>`,
		`<svg><linearGradient id="g"></linearGradient></svg><p>x@y.org</p>`,
		`<A HREF="/x">x</A> <Br>`,
	} {
		out := string(protectEmails([]byte(in + `<p>q@w.org</p>`)))
		want := strings.NewReplacer("x@y.org", "\x00", "q@w.org", "\x00").Replace(in + `<p>q@w.org</p>`)
		got := regexp.MustCompile(`(?:&#\d+;)+`).ReplaceAllString(out, "\x00")
		if got != want {
			t.Errorf("markup changed:\n in: %s\nout: %s", in, out)
		}
	}
}

func TestEmailProtectSelfClosingRawTextAndObsoleteTags(t *testing.T) {
	for _, in := range []string{
		`<svg><title/></svg><script>"a@b.org"</script>`,
		`<svg><style/></svg><style>/* a@b.org */</style>`,
		`<xmp>a@b.org</xmp>`,
		`<plaintext>a@b.org`,
		`<noembed>a@b.org</noembed><noframes>a@b.org</noframes><iframe>a@b.org</iframe>`,
	} {
		if out := string(protectEmails([]byte(wrap(in)))); out != wrap(in) {
			t.Errorf("changed:\n in: %s\nout: %s", in, out)
		}
	}
}
