package seopanel

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Rewrite is one sentence to replace: Old is the sentence text as scored
// (Sentence.Text), New the plain-text better wording (not escaped).
type Rewrite struct{ Old, New string }

// textSpan is one scored text node: its raw byte range in the body and its decoded text.
type textSpan struct {
	start, end int
	text       string
}

// placement says where a sentence sits: the index of its text span and the byte offset of
// the sentence in that span's decoded text. span is -1 when the sentence cannot be placed.
type placement struct{ span, at int }

// RewriteSpots reports, per text, whether it can be rewritten in place: it lies inside one
// text node of a scored paragraph and occurs exactly once among them (ADR 0019 s6).
func RewriteSpots(bodyHTML string, texts []string) []bool {
	_, pl := placeAll(bodyHTML, texts)
	out := make([]bool, len(texts))
	for i, p := range pl {
		out[i] = p.span >= 0
	}
	return out
}

// ApplyRewrites splices each placeable rewrite into its text node, HTML-escaped, and
// returns the new body and which rewrites were applied. Every byte outside an edited text
// node is unchanged. If the re-scanned paragraphs are not the expected ones, it returns
// bodyHTML and none applied.
func ApplyRewrites(bodyHTML string, rws []Rewrite) (string, []bool) {
	applied := make([]bool, len(rws))
	texts := make([]string, len(rws))
	for i, r := range rws {
		texts[i] = r.Old
	}
	spans, pl := placeAll(bodyHTML, texts)

	bySpan := map[int][]int{}
	for i, p := range pl {
		nw := strings.TrimSpace(rws[i].New)
		if p.span < 0 || nw == "" || nw == rws[i].Old {
			continue
		}
		bySpan[p.span] = append(bySpan[p.span], i)
	}
	if len(bySpan) == 0 {
		return bodyHTML, applied
	}

	var b strings.Builder
	pos := 0
	for si, sp := range spans {
		idx := bySpan[si]
		if len(idx) == 0 {
			continue
		}
		slices.SortFunc(idx, func(a, c int) int { return pl[a].at - pl[c].at })
		var nodeText strings.Builder
		cur := 0
		for _, i := range idx {
			if pl[i].at < cur { // overlaps the previous rewrite
				continue
			}
			nodeText.WriteString(sp.text[cur:pl[i].at])
			nodeText.WriteString(strings.TrimSpace(rws[i].New))
			cur = pl[i].at + len(rws[i].Old)
			applied[i] = true
		}
		nodeText.WriteString(sp.text[cur:])
		b.WriteString(bodyHTML[pos:sp.start])
		b.WriteString(escapeText(nodeText.String()))
		pos = sp.end
	}
	b.WriteString(bodyHTML[pos:])
	out := b.String()

	// Verify: the paragraphs must be the old ones with each applied Old replaced by New.
	want := scanBody(bodyHTML, "", true).Paragraphs
	want = slices.Clone(want)
	for i, ok := range applied {
		if !ok {
			continue
		}
		nw := strings.Join(strings.Fields(rws[i].New), " ")
		for j, p := range want {
			if strings.Contains(p, rws[i].Old) {
				want[j] = strings.Replace(p, rws[i].Old, nw, 1)
				break
			}
		}
	}
	if !slices.Equal(scanBody(out, "", true).Paragraphs, want) {
		return bodyHTML, make([]bool, len(rws))
	}
	return out, applied
}

// placeAll finds each text in the scored text nodes. A text is placed when it occurs once
// among the nodes and once among the scored paragraphs.
func placeAll(bodyHTML string, texts []string) ([]textSpan, []placement) {
	spans := scoredTextSpans(bodyHTML)
	paras := scanBody(bodyHTML, "", true).Paragraphs
	out := make([]placement, len(texts))
	for i, t := range texts {
		out[i] = placement{span: -1}
		if t == "" {
			continue
		}
		n, span, at := 0, -1, 0
		for si, sp := range spans {
			if c := strings.Count(sp.text, t); c > 0 {
				n += c
				span, at = si, strings.Index(sp.text, t)
			}
		}
		if n != 1 {
			continue
		}
		inParas := 0
		for _, p := range paras {
			inParas += strings.Count(p, t)
		}
		if inParas == 1 {
			out[i] = placement{span: span, at: at}
		}
	}
	return spans, out
}

var (
	rewriteVoid = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
		"img": true, "input": true, "link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true}
	// rewriteExcluded elements hold no scored text: chrome, inert markup, raw-text and
	// RCDATA elements, and foreign content.
	rewriteExcluded = map[string]bool{"nav": true, "script": true, "style": true, "noscript": true, "template": true,
		"textarea": true, "title": true, "xmp": true, "iframe": true, "noembed": true, "noframes": true,
		"plaintext": true, "svg": true, "math": true}
	// rewriteClosesP start tags end an open <p> implicitly.
	rewriteClosesP = map[string]bool{"address": true, "article": true, "aside": true, "blockquote": true,
		"center": true, "details": true, "dialog": true, "dir": true, "div": true, "dl": true, "dd": true, "dt": true,
		"fieldset": true, "figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true,
		"h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hgroup": true, "hr": true, "li": true,
		"listing": true, "main": true, "menu": true, "nav": true, "ol": true, "p": true, "pre": true,
		"section": true, "summary": true, "table": true, "ul": true}
)

type openElem struct {
	name     string
	excluded bool
}

// scoredTextSpans walks the body with the tokenizer and returns the text nodes that lie
// inside a <p> and outside the excluded elements and FAQ blocks, with their raw byte ranges.
// It returns nil if the byte offsets do not add up to the body.
func scoredTextSpans(bodyHTML string) []textSpan {
	z := html.NewTokenizer(strings.NewReader(bodyHTML))
	var stack []openElem
	var spans []textSpan
	pos := 0
	popTo := func(name string) {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].name == name {
				stack = stack[:i]
				return
			}
		}
	}
	inP := func() bool {
		for _, e := range stack {
			if e.name == "p" {
				return true
			}
		}
		return false
	}
	excluded := func() bool {
		for _, e := range stack {
			if e.excluded {
				return true
			}
		}
		return false
	}
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		start := pos
		pos += len(z.Raw())
		switch tt {
		case html.TextToken:
			if inP() && !excluded() {
				spans = append(spans, textSpan{start: start, end: pos, text: string(z.Text())})
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			nameB, hasAttr := z.TagName()
			name := string(nameB)
			faq := false
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				if name == "div" && string(k) == "class" && strings.Contains(" "+string(v)+" ", " faq ") {
					faq = true
				}
			}
			if rewriteClosesP[name] && inP() {
				popTo("p")
			}
			if tt == html.SelfClosingTagToken || rewriteVoid[name] {
				continue
			}
			stack = append(stack, openElem{name: name, excluded: rewriteExcluded[name] || faq})
		case html.EndTagToken:
			nameB, _ := z.TagName()
			popTo(string(nameB))
		}
	}
	if pos != len(bodyHTML) {
		return nil
	}
	return spans
}

// escapeText escapes s for HTML text content.
func escapeText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
