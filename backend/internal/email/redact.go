package email

import (
	"regexp"
	"strings"
)

// HiddenLink replaces everything after the host of a link in the logged copy
// of a plugin mail.
const HiddenLink = "[hidden link]"

// urlRun matches an http(s) URL in plain text or HTML. It stops at white
// space, double quotes and angle brackets; parentheses and apostrophes are
// part of it, a trailing one is dropped again. An earlier marker is part
// of the match so a second pass sees it whole.
var urlRun = regexp.MustCompile(`(?i)https?://(?:\[hidden link\]|[^\s<>"])+`)

// redactLinks keeps scheme and host of every http(s) URL and hides the rest
// (a path beyond "/", any query, any fragment): a link in a mail is often a
// bearer token and no pattern tells them apart reliably. It reports whether
// this call hid something.
func redactLinks(s string) (string, bool) {
	hidden := false
	out := urlRun.ReplaceAllStringFunc(s, func(m string) string {
		body := strings.TrimRight(m, ".,;:!?)'")
		tail := m[len(body):]
		schemeEnd := strings.Index(body, "://") + 3
		rest := body[schemeEnd:]
		host, path := rest, ""
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			host, path = rest[:i], rest[i:]
		}
		stripped := false
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host, stripped = host[at+1:], true
		}
		if !stripped && (path == "" || path == "/" || path == "/"+HiddenLink) {
			return m
		}
		hidden = true
		return body[:schemeEnd] + host + "/" + HiddenLink + tail
	})
	return out, hidden
}

// HasHiddenLinks reports whether a stored body had links hidden.
func HasHiddenLinks(text, html string) bool {
	return strings.Contains(text, HiddenLink) || strings.Contains(html, HiddenLink)
}
