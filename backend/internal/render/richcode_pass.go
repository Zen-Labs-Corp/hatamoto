package render

import (
	"html"
	"io"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Caps for highlightRichCode: a block over richCodeBlockMax bytes of code text,
// or one that would take the call (one entry body, one hlrich call) past
// richCodePageMax bytes of highlighted output, stays plain.
const (
	richCodeBlockMax = 64 << 10
	richCodePageMax  = 256 << 10
)

// Splice states of highlightRichCode.
const (
	rcOutside  = iota // not in a candidate block
	rcAfterPre        // just after <pre>, only blanks seen
	rcInCode          // inside <code class="language-x">, plain text only so far
)

// highlightRichCode adds hm-tok spans to plain-text pre > code.language-x
// blocks of sanitised rich text. Bytes outside those code elements are copied
// unchanged: the body is spliced from tokenizer raw bytes, never re-serialised.
// A code element with child tags (or an unknown language, or over a cap) is
// left as is, which also makes the pass idempotent.
func highlightRichCode(s string) string {
	if !strings.Contains(s, "<pre") {
		return s
	}
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var out, raw, text strings.Builder
	out.Grow(len(s) + len(s)/4)
	state := rcOutside
	var rules *langRules
	budget := richCodePageMax
	for {
		tt := z.Next()
		tok := z.Raw()
		name := ""
		if tt == xhtml.StartTagToken || tt == xhtml.EndTagToken {
			n, _ := z.TagName() // once per token: a second call returns nothing
			name = string(n)
		}
		if tt == xhtml.ErrorToken {
			if z.Err() != io.EOF {
				return s
			}
			out.WriteString(raw.String()) // unterminated code: verbatim
			out.Write(tok)
			return out.String()
		}
		if state == rcInCode {
			switch {
			case tt == xhtml.TextToken:
				raw.Write(tok)
				if text.Len() <= richCodeBlockMax { // over the cap the block stays verbatim
					text.WriteString(html.UnescapeString(string(tok)))
				}
				continue
			case tt == xhtml.EndTagToken && name == "code":
				hl := ""
				if text.Len() <= richCodeBlockMax {
					hl = tokenizeCode(rules, text.String())
				}
				if hl != "" && len(hl) <= budget {
					out.WriteString(hl)
					budget -= len(hl)
				} else {
					out.WriteString(raw.String())
				}
			default:
				out.WriteString(raw.String())
			}
			out.Write(tok)
			raw.Reset()
			text.Reset()
			state = rcOutside
			continue
		}
		out.Write(tok)
		switch {
		case tt == xhtml.StartTagToken && name == "pre":
			state = rcAfterPre
		case state == rcAfterPre && tt == xhtml.TextToken && strings.TrimSpace(string(tok)) == "":
		case state == rcAfterPre && tt == xhtml.StartTagToken && name == "code":
			state = rcOutside
			if rules = richLang(codeLang(tagAttr(z, "class"))); rules != nil {
				state = rcInCode
			}
		default:
			state = rcOutside
		}
	}
}

// tagAttr returns the value of attribute key on the current start tag.
func tagAttr(z *xhtml.Tokenizer, key string) string {
	for {
		k, v, more := z.TagAttr()
		if string(k) == key {
			return string(v)
		}
		if !more {
			return ""
		}
	}
}

// codeLang returns the x of the first "language-x" word in a class attribute, lower-cased.
func codeLang(class string) string {
	for _, w := range strings.Fields(class) {
		if x, ok := strings.CutPrefix(w, "language-"); ok {
			return strings.ToLower(x)
		}
	}
	return ""
}
