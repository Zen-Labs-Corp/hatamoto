package server

import (
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// previewBar is what the visitor bar of a shared preview site shows.
type previewBar struct {
	site    string
	expires time.Time
	loc     *time.Location
	// branchID is the branch the preview link shows; nil for a link to the live site.
	branchID *uuid.UUID
	// includeDrafts is the link's drafts flag, passed on to the branch source.
	includeDrafts bool
	// comments shows the Comment button and loads the pin layer.
	comments bool
}

// previewBarStyle styles the bar. Inline, no script, no reference to admin CSS.
const previewBarStyle = `<style data-hm-pvsite-style>` +
	`.hm-pvsite-bar{position:sticky;top:0;z-index:2147483000;margin:0;padding:.6rem 1rem;background:#1f3a5f;color:#fff;font:14px/1.4 system-ui,sans-serif;text-align:center}` +
	`.hm-pvsite-bar p{margin:.15rem 0}.hm-pvsite-bar a{color:#fff;text-decoration:underline;margin:0 .5rem}` +
	`.hm-pvsite-bar a:focus-visible{outline:2px solid #fff;outline-offset:2px}` +
	`.hm-pvsite-bar button{font:inherit;color:#1f3a5f;background:#fff;border:0;border-radius:4px;padding:.15rem .6rem;margin:0 .5rem;cursor:pointer}` +
	`.hm-pvsite-bar button[aria-pressed=true]{outline:2px solid #fff;outline-offset:2px}.hm-pvsite-bar button:focus-visible{outline:2px solid #fff;outline-offset:2px}` +
	`.hm-pvsite-formnote{font:14px/1.4 system-ui,sans-serif;font-style:italic}` +
	`</style>`

const previewFormNote = `<p class="hm-pvsite-formnote">Forms are off in this preview</p>`

// decorate adds the bar after <body ...> and makes every form inert with a note. A
// document without a body is returned unchanged.
func (b previewBar) decorate(r *http.Request, body []byte) []byte {
	loc := b.loc
	if loc == nil {
		loc = time.UTC
	}
	var s strings.Builder
	s.WriteString(`<div class="hm-pvsite-bar" role="region" aria-label="Preview"><p>Preview of <strong>` + html.EscapeString(b.site) +
		`</strong>, expires ` + html.EscapeString(b.expires.In(loc).Format("2 Jan 2006")))
	if b.comments {
		s.WriteString(`<button type="button" data-hm-pin-toggle aria-pressed="false">Comment</button>`)
	}
	s.WriteString(`<a href="/preview/exit">Exit preview</a></p>`)
	if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/search") {
		s.WriteString(`<p>Search shows live results.</p>`)
	}
	s.WriteString(`<p>Forms are off in this preview.</p></div>`)
	if b.comments {
		s.WriteString(`<script src="/-/preview/pin.js" defer></script>`)
	}
	return spliceBar(body, previewBarStyle, s.String(), "data-hm-pvsite", previewFormNote)
}

// previewShell is a minimal standalone page for the preview entry answers: no theme,
// no script, never indexed.
func previewShell(title, bodyHTML string) []byte {
	return []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<meta name="robots" content="noindex"><title>` + html.EscapeString(title) + `</title>` +
		`<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem}input,button{font:inherit}</style>` +
		`</head><body><main>` + bodyHTML + `</main></body></html>`)
}

// privatePageHeaders marks an entry answer as private, uncacheable and never indexed.
func privatePageHeaders(hd http.Header) {
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Robots-Tag", "noindex")
	hd.Set("Referrer-Policy", "no-referrer")
}

// writeEnded answers 410 for a preview that is revoked, expired or gone, and clears the cookie.
func (g *previewSiteGate) writeEnded(w http.ResponseWriter, r *http.Request) {
	g.clearCookie(w, r)
	hd := w.Header()
	privatePageHeaders(hd)
	hd.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusGone)
	_, _ = w.Write(previewShell("This preview has ended",
		`<h1>This preview has ended</h1><p>Ask the person who shared the link for a new one.</p><p><a href="/">Go to the site</a></p>`))
}
