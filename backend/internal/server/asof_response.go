package server

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/core/internal/packages"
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
	`.hm-asof-bar{position:sticky;top:0;z-index:2147483000;margin:0;padding:.6rem 1rem;background:#1f3a5f;color:#fff;font:14px/1.4 system-ui,sans-serif;text-align:center}` +
	`.hm-asof-bar p{margin:.15rem 0}.hm-asof-bar a{color:#fff;text-decoration:underline;margin:0 .5rem}` +
	`.hm-asof-bar a:focus-visible{outline:2px solid #fff;outline-offset:2px}.hm-asof-bar [aria-disabled]{opacity:.6;margin:0 .5rem}` +
	`.hm-asof-formnote{font:14px/1.4 system-ui,sans-serif;font-style:italic}` +
	`</style>`

const asOfFormNote = `<p class="hm-asof-formnote">Forms are off while viewing the past</p>`

// asOfStep is the entry address that views the site at t, then opens uri.
func asOfStep(t time.Time, uri string) string {
	return asOfEntryPath + "?" + asOfParam + "=" + url.QueryEscape(t.UTC().Format(time.RFC3339Nano)) + "&next=" + url.QueryEscape(uri)
}

// asOfStepLink is a link to the change at t, or a disabled label when there is none.
func asOfStepLink(t *time.Time, uri, label string) string {
	if t == nil {
		return `<span aria-disabled="true">` + label + `</span>`
	}
	return `<a href="` + html.EscapeString(asOfStep(*t, uri)) + `">` + label + `</a>`
}

// decorate adds the notice after <body ...> and makes every form inert with a note. A
// document without a body is returned unchanged.
func (a *asOfSource) decorate(r *http.Request, body []byte) []byte {
	loc := a.location
	if loc == nil {
		loc = time.UTC
	}
	var b strings.Builder
	b.WriteString(`<div class="hm-asof-bar" role="region" aria-label="Past view">`)
	layout := "2 Jan 2006, 15:04"
	if a.requested.Second() != 0 {
		layout = "2 Jan 2006, 15:04:05"
	}
	uri := r.URL.RequestURI()
	b.WriteString(`<p>Viewing <strong>` + html.EscapeString(a.requested.In(loc).Format(layout)) + ` (` + html.EscapeString(loc.String()) + `)</strong>`)
	b.WriteString(asOfStepLink(a.prev, uri, "‹ Previous change"))
	b.WriteString(asOfStepLink(a.next, uri, "Next change ›"))
	back := asOfEntryPath + "?" + asOfParam + "=off&next=" + url.QueryEscape(uri)
	b.WriteString(`<a href="` + html.EscapeString(back) + `">Back to today ×</a></p>`)
	if a.at.After(a.requested) {
		b.WriteString(`<p>History starts on ` + html.EscapeString(a.at.In(loc).Format("2 Jan 2006")) + `; showing the earliest recorded state.</p>`)
	}
	note := a.themeNote
	if info := asOfThemeFrom(r.Context()); info != nil && info.Fallback == packages.FallbackRender {
		note = asOfThemeLine(info)
	}
	if note != "" {
		b.WriteString(`<p>` + html.EscapeString(note) + `</p>`)
	}
	if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/search") {
		b.WriteString(`<p>Search shows today's results.</p>`)
	}
	if previewSitePresent(r) {
		b.WriteString(`<p>Preview paused while viewing a past date.</p>`)
	}
	if branchPresent(r) {
		b.WriteString(`<p>Branch view is off while a date is set.</p>`)
	}
	b.WriteString(`<p>Forms and comments are off while viewing the past.</p></div>`)

	return spliceBar(body, asOfBarStyle, b.String(), "data-hm-asof", asOfFormNote)
}

// spliceBar adds style before </head> and bar right after <body ...>, and makes every
// form inert (marked with formAttr) followed by note. A document without a body is
// returned unchanged.
func spliceBar(body []byte, style, bar, formAttr, note string) []byte {
	bodyAt := asOfBodyRe.FindIndex(body)
	if bodyAt == nil {
		return body
	}
	out := make([]byte, 0, len(body)+len(bar)+len(style)+256)
	rest := body[bodyAt[1]:]
	if h := asOfHeadEndRe.FindIndex(body[:bodyAt[0]]); h != nil {
		out = append(out, body[:h[0]]...)
		out = append(out, style...)
		out = append(out, body[h[0]:bodyAt[1]]...)
	} else {
		out = append(out, body[:bodyAt[1]]...)
	}
	out = append(out, bar...)
	out = append(out, rest...)
	return asOfFormRe.ReplaceAllFunc(out, func(tag []byte) []byte {
		return []byte("<form inert " + formAttr + string(tag[len("<form"):]) + note)
	})
}
