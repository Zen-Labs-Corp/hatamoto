package siteconfig

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidCustomDomain reports whether s is acceptable as the site's custom
// domain: empty (clears it), or a bare host name with no scheme, path, port,
// markup, quote or control character, at most 253 characters.
func ValidCustomDomain(s string) bool {
	return utf8.RuneCountInString(s) <= 253 && !strings.ContainsAny(s, " /:<>\"'") && !hasControl(s)
}

// ValidNotificationEmail reports whether s is acceptable as the notification
// email: empty (clears it), or one address with an @ and no space, angle
// bracket, list separator (, or ;) or control character (so no line break can
// reach a mail header).
func ValidNotificationEmail(s string) bool {
	return s == "" || strings.Contains(s, "@") && !strings.ContainsAny(s, " <>,;") && !hasControl(s)
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}
