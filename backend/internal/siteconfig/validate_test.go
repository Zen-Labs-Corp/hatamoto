package siteconfig

import (
	"strings"
	"testing"
)

func TestValidCustomDomain(t *testing.T) {
	for _, s := range []string{"", "www.example.com"} {
		if !ValidCustomDomain(s) {
			t.Errorf("%q rejected", s)
		}
	}
	for _, s := range []string{"https://x", "a/b", "a b", "<x>", "example.com\n", strings.Repeat("a", 254)} {
		if ValidCustomDomain(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestValidNotificationEmail(t *testing.T) {
	for _, s := range []string{"", "a@example.com"} {
		if !ValidNotificationEmail(s) {
			t.Errorf("%q rejected", s)
		}
	}
	for _, s := range []string{"a@example.com,b@example.com", "a@example.com;b@example.com", "no-at", "a <b@example.com>", "a@example.com\r\n"} {
		if ValidNotificationEmail(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
