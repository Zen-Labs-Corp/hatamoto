package server

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// asOfWriter makes every as-of response private to this browser and invisible to crawlers;
// a past redirect is never cached as permanent.
type asOfWriter struct {
	http.ResponseWriter
	wrote bool
}

// newAsOfWriter wraps w with the private-response headers already set, so a body written
// without an explicit WriteHeader is covered too and Write needs no override.
func newAsOfWriter(w http.ResponseWriter) *asOfWriter {
	privateHeaders(w.Header())
	return &asOfWriter{ResponseWriter: w}
}

// privateHeaders marks a response as private to this browser; WriteHeader repeats it so
// a handler's own Cache-Control cannot win.
func privateHeaders(hd http.Header) {
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Robots-Tag", "noindex")
	if !slices.Contains(hd.Values("Vary"), "Cookie") {
		hd.Add("Vary", "Cookie")
	}
}

func (w *asOfWriter) WriteHeader(code int) {
	if !w.wrote {
		privateHeaders(w.Header())
		switch code {
		case http.StatusMovedPermanently:
			code = http.StatusFound
		case http.StatusPermanentRedirect:
			code = http.StatusTemporaryRedirect
		}
	}
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *asOfWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var (
	asOfBodyRe    = regexp.MustCompile(`(?i)<body\b[^>]*>`)
	asOfHeadEndRe = regexp.MustCompile(`(?i)</head>`)
	asOfFormRe    = regexp.MustCompile(`(?i)<form\b[^>]*>`)
)

// asOfBarStyle styles the notice. Inline, no script, no reference to admin CSS.
const asOfBarStyle = `<style data-hm-asof-style>` +
	`.hm-asof-bar{margin:0;padding:.6rem 1rem;background:#1f3a5f;color:#fff;font:14px/1.4 system-ui,sans-serif;text-align:center}` +
	`.hm-asof-bar p{margin:.15rem 0}.hm-asof-bar a{color:#fff;text-decoration:underline}` +
	`.hm-asof-formnote{font:14px/1.4 system-ui,sans-serif;font-style:italic}` +
	`</style>`

const asOfFormNote = `<p class="hm-asof-formnote">Forms are off while viewing the past</p>`

// decorate adds the notice after <body ...> and makes every form inert with a note. A
// document without a body is returned unchanged.
func (a *asOfSource) decorate(r *http.Request, body []byte) []byte {
	loc := a.location
	if loc == nil {
		loc = time.UTC
	}
	bodyAt := asOfBodyRe.FindIndex(body)
	if bodyAt == nil {
		return body
	}
	var b strings.Builder
	b.WriteString(`<div class="hm-asof-bar" role="region" aria-label="Past view">`)
	b.WriteString(`<p>Viewing the site as it was on <strong>` + html.EscapeString(a.requested.In(loc).Format("2 Jan 2006, 15:04")) + ` (` + html.EscapeString(loc.String()) + `)</strong>. `)
	back := asOfEntryPath + "?" + asOfParam + "=off&next=" + url.QueryEscape(r.URL.RequestURI())
	b.WriteString(`<a href="` + html.EscapeString(back) + `">Back to today</a></p>`)
	if a.at.After(a.requested) {
		b.WriteString(`<p>History starts on ` + html.EscapeString(a.at.In(loc).Format("2 Jan 2006")) + `; showing the earliest recorded state.</p>`)
	}
	if a.themeNote != "" {
		b.WriteString(`<p>` + html.EscapeString(a.themeNote) + `</p>`)
	}
	if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/search") {
		b.WriteString(`<p>Search shows today's results.</p>`)
	}
	b.WriteString(`<p>Forms and comments are off while viewing the past.</p></div>`)

	out := make([]byte, 0, len(body)+b.Len()+len(asOfBarStyle)+256)
	var rest []byte
	if h := asOfHeadEndRe.FindIndex(body[:bodyAt[0]]); h != nil {
		out = append(out, body[:h[0]]...)
		out = append(out, asOfBarStyle...)
		out = append(out, body[h[0]:bodyAt[1]]...)
		rest = body[bodyAt[1]:]
	} else {
		out = append(out, body[:bodyAt[1]]...)
		rest = body[bodyAt[1]:]
	}
	out = append(out, b.String()...)
	out = append(out, rest...)
	return asOfFormRe.ReplaceAllFunc(out, func(tag []byte) []byte {
		return []byte("<form inert data-hm-asof" + string(tag[len("<form"):]) + asOfFormNote)
	})
}
