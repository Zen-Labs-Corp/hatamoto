package render

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// headTitleText turns the numeric references html/template writes for ' " and +
// back into the characters. In <title> text (RCDATA) they need no escaping.
var headTitleText = strings.NewReplacer("&#39;", "'", "&#34;", `"`, "&#43;", "+")

// headAttrText does the same inside a double-quoted attribute value, where only
// the double quote must stay a reference; it becomes the named &quot;.
var headAttrText = strings.NewReplacer("&#39;", "'", "&#34;", "&quot;", "&#43;", "+")

// plainHeadRefs rewrites the &#39; &#34; and &#43; that html/template emits in
// the <title> and in double-quoted attribute values of <head> tags (meta
// description, og:title, twitter:title, feed titles). The markup means the
// same, but search result pages, link previews and scrapers that show the raw
// value no longer print "I&#39;m". The body, scripts, styles and single-quoted
// or unquoted values are left as they are.
func plainHeadRefs(in []byte) []byte {
	end := bytes.Index(in, []byte("</head>"))
	if end < 0 || !bytes.Contains(in[:end], []byte("&#")) {
		return in
	}
	z := html.NewTokenizer(bytes.NewReader(in[:end]))
	out := make([]byte, 0, len(in))
	inTitle := false
	for {
		tt := z.Next()
		raw := z.Raw()
		switch tt {
		case html.ErrorToken:
			out = append(out, raw...)
			return append(out, in[end:]...)
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if string(name) == "title" && tt == html.StartTagToken {
				inTitle = true
			}
			out = appendPlainAttrs(out, raw)
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "title" {
				inTitle = false
			}
			out = append(out, raw...)
		case html.TextToken:
			if inTitle && bytes.Contains(raw, []byte("&#")) {
				out = append(out, headTitleText.Replace(string(raw))...)
				continue
			}
			out = append(out, raw...)
		default:
			out = append(out, raw...)
		}
	}
}

// appendPlainAttrs appends a start tag with headAttrText applied to each
// double-quoted attribute value, scanning attribute by attribute.
func appendPlainAttrs(out, tag []byte) []byte {
	if !bytes.Contains(tag, []byte("&#")) {
		return append(out, tag...)
	}
	i := 1 // after '<'
	for i < len(tag) && !isTagSpace(tag[i]) && tag[i] != '>' && tag[i] != '/' {
		i++
	}
	last := 0
	for i < len(tag) {
		for i < len(tag) && (isTagSpace(tag[i]) || tag[i] == '/') {
			i++
		}
		if i >= len(tag) || tag[i] == '>' {
			break
		}
		for i < len(tag) && !isTagSpace(tag[i]) && tag[i] != '=' && tag[i] != '/' && tag[i] != '>' {
			i++
		}
		j := i
		for j < len(tag) && isTagSpace(tag[j]) {
			j++
		}
		if j >= len(tag) || tag[j] != '=' {
			continue // attribute without a value
		}
		j++
		for j < len(tag) && isTagSpace(tag[j]) {
			j++
		}
		if j < len(tag) && (tag[j] == '"' || tag[j] == '\'') {
			q := tag[j]
			vs := j + 1
			j = vs
			for j < len(tag) && tag[j] != q {
				j++
			}
			if q == '"' && j < len(tag) {
				out = append(out, tag[last:vs]...)
				out = append(out, headAttrText.Replace(string(tag[vs:j]))...)
				last = j
			}
			if j < len(tag) {
				j++
			}
		} else {
			for j < len(tag) && !isTagSpace(tag[j]) && tag[j] != '>' {
				j++
			}
		}
		i = j
	}
	return append(out, tag[last:]...)
}
