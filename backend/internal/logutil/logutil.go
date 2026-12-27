// Package logutil holds helpers for writing request-supplied values to logs.
package logutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxField bounds a request-supplied string written to a log record, so one
// record stays far below the line-length limit of the log pipeline.
const MaxField = 1024

// CapField cuts s to MaxField bytes on a rune boundary and marks the cut.
func CapField(s string) string {
	if len(s) <= MaxField {
		return s
	}
	cut := MaxField
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// HookRedacted replaces the secret part of a webhook path in a log record.
const HookRedacted = "[redacted]"

// RedactHookSecret hides everything after /hooks/<provider>/ in a plugin-relative
// path (as a plugin route sees it, e.g. "/hooks/<provider>/<secret>"): webhook
// URLs often carry a shared secret as their last segments. Paths without a
// non-empty rest after the provider are returned unchanged.
func RedactHookSecret(rel string) string {
	if !strings.HasPrefix(rel, "/hooks/") {
		return rel
	}
	rest := rel[len("/hooks/"):]
	i := strings.IndexByte(rest, '/')
	if i <= 0 || i == len(rest)-1 {
		return rel // no provider, or nothing after it
	}
	return "/hooks/" + rest[:i+1] + HookRedacted
}

// Line caps s and replaces CR, LF and other control characters with spaces, so a request-supplied value
// cannot start a second log line.
func Line(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return CapField(s)
}
