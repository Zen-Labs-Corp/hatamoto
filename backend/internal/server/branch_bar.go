package server

import (
	"html"
	"net/http"
	"net/url"
	"strings"
)

// The branch view's cookie, entry route and entry parameter, shared by the gate, the
// entry handler and the tests.
const (
	// branchCookie is the signed cookie that turns the branch view on for an editor.
	branchCookie = "hm_branch"
	// branchEntryPath is the route that sets or clears the branch view.
	branchEntryPath = "/-/branch"
	// branchParam is the entry query parameter: a branch id or "off".
	branchParam = "branch"
)

// branchFormNote follows every form the branch view makes inert.
const branchFormNote = `<p class="hm-pvsite-formnote">Forms are off in this branch view</p>`

// branchBar is what the bar of a branch view shows.
type branchBar struct {
	// name is the branch name, user data: always escaped.
	name string
	// href is the Branch page in the admin; empty for a preview link visitor.
	href string
	// link is true when the view was reached through a preview link: exit leaves the preview.
	link bool
}

// decorate adds the bar after <body ...> and makes every form inert with a note. A
// document without a body is returned unchanged.
func (b branchBar) decorate(r *http.Request, body []byte) []byte {
	var s strings.Builder
	s.WriteString(`<div class="hm-pvsite-bar" role="region" aria-label="Branch view"><p>Branch: `)
	if b.href != "" && !b.link {
		s.WriteString(`<a href="` + html.EscapeString(b.href) + `">` + html.EscapeString(b.name) + `</a>`)
	} else {
		s.WriteString(`<strong>` + html.EscapeString(b.name) + `</strong>`)
	}
	if b.link {
		s.WriteString(`<a href="/preview/exit">Exit preview</a></p>`)
	} else {
		exit := branchEntryPath + "?" + branchParam + "=off&next=" + url.QueryEscape(r.URL.RequestURI())
		s.WriteString(`<a href="` + html.EscapeString(exit) + `">Exit branch view</a></p>`)
	}
	if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/search") {
		s.WriteString(`<p>Search shows live results.</p>`)
	}
	s.WriteString(`<p>Forms are off in this branch view.</p></div>`)
	return spliceBar(body, previewBarStyle, s.String(), "data-hm-branch", branchFormNote)
}
