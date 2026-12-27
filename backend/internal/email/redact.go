package email

import (
	"regexp"
	"strings"
)

// HiddenLink replaces a bearer token in the logged copy of a plugin mail.
const HiddenLink = "[hidden link]"

var (
	// bearerParam matches the value of a query parameter that names a secret.
	// The value never starts with "[", so the marker is left alone.
	bearerParam = regexp.MustCompile(`(?i)((?:[?&]|&amp;)(?:t|token|key|code|sig|signature)=)[^&#\s"'<>\[]+`)
	longRun     = regexp.MustCompile(`([/=#])([A-Za-z0-9_-]{22,})`)
)

// redactLinks hides bearer tokens: named query values, and long url-safe
// runs after / = # that hold a digit or an upper-case letter (a long
// lower-case slug stays). It reports whether anything was hidden.
func redactLinks(s string) (string, bool) {
	hidden := false
	s = bearerParam.ReplaceAllString(s, "${1}"+HiddenLink)
	if strings.Contains(s, HiddenLink) {
		hidden = true
	}
	s = longRun.ReplaceAllStringFunc(s, func(m string) string {
		run := m[1:]
		if !strings.ContainsAny(run, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			return m
		}
		hidden = true
		return m[:1] + HiddenLink
	})
	return s, hidden
}

// HasHiddenLinks reports whether a stored body had links hidden.
func HasHiddenLinks(text, html string) bool {
	return strings.Contains(text, HiddenLink) || strings.Contains(html, HiddenLink)
}
