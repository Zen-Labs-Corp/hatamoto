package server

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// kitInstallDocsURL is where a kit export notice sends the visitor.
const kitInstallDocsURL = "https://hatamoto.dev/docs/getting-started"

const liveNoticeHTML = `<p class="hm-export-notice" role="note">This works on a real Hatamoto site. <a href="` + kitInstallDocsURL + `">Install it</a> to try it.</p>`

const searchNoticeHTML = `<p class="hm-export-notice" role="note">Search needs a live Hatamoto site. <a href="` + kitInstallDocsURL + `">Install it</a> to try it.</p>`

const noticeStyle = `<style>.hm-export-notice{box-sizing:border-box;max-width:72rem;margin:1rem auto;padding:.75rem 1rem;border:1px solid currentColor;border-radius:.5rem;font:inherit;line-height:1.5}.hm-export-notice a{color:inherit;text-decoration:underline}</style>`

// noticeInsert is one piece of markup to put at a byte offset of the page.
type noticeInsert struct {
	off  int
	text string
}

// exportNotices returns body with the kit export notices: one before each
// section, and one before the first bare form, in <main> that only works on a live site, and the
// search note on the search page. body is returned unchanged when nothing
// applies.
func exportNotices(path string, body []byte) []byte {
	var (
		z                        = html.NewTokenizer(bytes.NewReader(body))
		off                      int
		mainDepth                int
		mainOpenEnd, bodyOpenEnd = -1, -1
		headClose                = -1
		sec                      struct {
			name       string
			off, depth int
			open       bool
		}
		anchors  []int
		bareDone bool
	)
	addAnchor := func(at int) {
		if n := len(anchors); n == 0 || anchors[n-1] != at {
			anchors = append(anchors, at)
		}
	}
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		start := off
		off += len(z.Raw())
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			selfClosing := tt == html.SelfClosingTagToken
			attrs := attrMap(tok)
			if tok.Data == "body" && bodyOpenEnd < 0 {
				bodyOpenEnd = off
			}
			if tok.Data == "main" && !selfClosing {
				if mainDepth == 0 && mainOpenEnd < 0 {
					mainOpenEnd = off
				}
				mainDepth++
			}
			if sec.open && tok.Data == sec.name && !selfClosing {
				sec.depth++
			}
			_, isSection := attrs["data-hm-section"]
			if isSection && !sec.open && !selfClosing {
				sec.name, sec.off, sec.depth, sec.open = tok.Data, start, 1, true
			}
			if mainDepth > 0 && qualifiesForNotice(tok.Data, attrs) {
				if sec.open {
					addAnchor(sec.off)
				} else if !bareDone {
					// Outside a section, one notice per page: a product grid
					// would otherwise repeat it on every card.
					bareDone = true
					addAnchor(start)
				}
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "main":
				if mainDepth > 0 {
					mainDepth--
				}
			case "head":
				if headClose < 0 {
					headClose = start
				}
			}
			if sec.open && string(name) == sec.name {
				if sec.depth--; sec.depth == 0 {
					sec.open = false
				}
			}
		}
	}
	var ins []noticeInsert
	if isSearchPage(path) {
		switch {
		case mainOpenEnd >= 0:
			ins = append(ins, noticeInsert{mainOpenEnd, searchNoticeHTML})
		case bodyOpenEnd >= 0:
			ins = append(ins, noticeInsert{bodyOpenEnd, searchNoticeHTML})
		}
	}
	for _, a := range anchors {
		ins = append(ins, noticeInsert{a, liveNoticeHTML})
	}
	if len(ins) == 0 {
		return body
	}
	sortInserts(ins)
	if headClose >= 0 {
		ins = append(ins, noticeInsert{headClose, noticeStyle})
		sortInserts(ins)
	} else {
		ins[0].text = noticeStyle + ins[0].text
	}
	var out bytes.Buffer
	out.Grow(len(body) + len(ins)*320)
	last := 0
	for _, in := range ins {
		out.Write(body[last:in.off])
		out.WriteString(in.text)
		last = in.off
	}
	out.Write(body[last:])
	return out.Bytes()
}

// sortInserts orders inserts by offset; equal offsets keep their order.
func sortInserts(ins []noticeInsert) {
	for i := 1; i < len(ins); i++ {
		for j := i; j > 0 && ins[j].off < ins[j-1].off; j-- {
			ins[j], ins[j-1] = ins[j-1], ins[j]
		}
	}
}

func attrMap(t html.Token) map[string]string {
	m := make(map[string]string, len(t.Attr))
	for _, a := range t.Attr {
		m[a.Key] = a.Val
	}
	return m
}

// qualifiesForNotice reports whether a start tag marks markup that only works
// on a live site: a form that is neither search nor comments, or any element
// carrying the data-hm-needs-live opt-in.
func qualifiesForNotice(tag string, attrs map[string]string) bool {
	if _, ok := attrs["data-hm-needs-live"]; ok {
		return true
	}
	if tag != "form" {
		return false
	}
	if strings.EqualFold(attrs["role"], "search") {
		return false
	}
	for _, k := range []string{"data-hm-cform", "data-hm-live-form"} {
		if _, ok := attrs[k]; ok {
			return false
		}
	}
	p := attrs["action"]
	if u, err := url.Parse(p); err == nil {
		p = u.Path
	}
	return !strings.HasSuffix(strings.TrimSuffix(p, "/"), "/search")
}

// isSearchPage reports whether the fetched path (query ignored) is the search page.
func isSearchPage(p string) bool {
	p, _, _ = strings.Cut(p, "?")
	return strings.TrimSuffix(p, "/") == "/search"
}
