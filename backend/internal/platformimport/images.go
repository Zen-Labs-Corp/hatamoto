package platformimport

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// imageURLs lists the absolute http(s) <img src> addresses of body, without
// duplicates, in document order.
func imageURLs(body string) []string {
	var out []string
	seen := map[string]bool{}
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data != "img" {
				continue
			}
			for _, a := range tok.Attr {
				if a.Key == "src" && isHTTPURL(a.Val) && !seen[a.Val] {
					seen[a.Val] = true
					out = append(out, a.Val)
				}
			}
		}
	}
}

func isHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// rewriteImages replaces the src of every <img> for which to returns ok; the
// other attributes and every other byte of body stay as they are.
func rewriteImages(body string, to func(string) (string, bool)) string {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if z.Err() != io.EOF {
				// keep what the tokenizer could not read
				b.Write(z.Raw())
			}
			return b.String()
		}
		raw := append([]byte(nil), z.Raw()...)
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			b.Write(raw)
			continue
		}
		tok := z.Token()
		changed := false
		if tok.Data == "img" {
			for i, a := range tok.Attr {
				if a.Key != "src" {
					continue
				}
				if v, ok := to(a.Val); ok {
					tok.Attr[i].Val = v
					changed = true
				}
			}
		}
		if changed {
			b.WriteString(tok.String())
		} else {
			b.Write(raw)
		}
	}
}
