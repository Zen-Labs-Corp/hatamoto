package email

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/email/smtptest"
)

const (
	tokA = "Abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG" // 43 chars
	tokB = "Zyxwvutsrqponmlkjihgfedcba9876543210ZYXWVUT"
)

func TestRedactLinks(t *testing.T) {
	cases := []struct {
		name, in, want string
		hidden         bool
	}{
		{"manage path", "see https://example.org/p/acme/manage/" + tokA + " now", "see https://example.org/p/acme/manage/" + HiddenLink + " now", true},
		{"verify param", "https://example.org/p/acme/verify?t=" + tokA, "https://example.org/p/acme/verify?t=" + HiddenLink, true},
		{"short param", "https://example.org/x?a=1&code=1234&b=2", "https://example.org/x?a=1&code=" + HiddenLink + "&b=2", true},
		{"amp param", "https://example.org/x?a=1&amp;token=abc", "https://example.org/x?a=1&amp;token=" + HiddenLink, true},
		{"fragment", "https://example.org/x#" + tokA, "https://example.org/x#" + HiddenLink, true},
		{"lower slug kept", "https://example.org/blog/this-is-a-very-long-lowercase-article-slug", "https://example.org/blog/this-is-a-very-long-lowercase-article-slug", false},
		{"plain text", "Hello, your booking is confirmed.", "Hello, your booking is confirmed.", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, hidden := redactLinks(c.in)
			if got != c.want || hidden != c.hidden {
				t.Errorf("redactLinks(%q) = %q, %v; want %q, %v", c.in, got, hidden, c.want, c.hidden)
			}
			again, _ := redactLinks(got)
			if again != got {
				t.Errorf("not idempotent: %q -> %q", got, again)
			}
		})
	}
}

func TestSendPluginHidesBearerLinksInLog(t *testing.T) {
	svc, rec, sink := newLoggedSink(t, smtptest.Options{}, nil)
	text := "Change or cancel: https://example.org/p/acme/manage/" + tokA + "\nConfirm: https://example.org/p/acme/verify?t=" + tokB
	html := `<p>Change or cancel: <a href="https://example.org/p/acme/manage/` + tokA + `">here</a> <a href="https://example.org/p/acme/verify?a=1&amp;t=` + tokB + `">confirm</a></p>`
	if err := svc.SendPlugin(context.Background(), "acme", []string{"a@example.com"}, "Booking", html, text, PluginSendOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 {
		t.Fatalf("rows = %d, want 1", len(rec.entries))
	}
	e := rec.entries[0]
	for _, body := range []string{e.BodyText, e.BodyHTML} {
		if strings.Contains(body, tokA) || strings.Contains(body, tokB) {
			t.Errorf("token left in log: %q", body)
		}
		if !strings.Contains(body, HiddenLink) || !strings.Contains(body, "Change or cancel") || !strings.Contains(body, "example.org/p/acme/") {
			t.Errorf("logged body lost its shape: %q", body)
		}
	}
	if !HasHiddenLinks(e.BodyText, e.BodyHTML) {
		t.Error("HasHiddenLinks = false")
	}
	var raw string
	for _, m := range sink.Messages() {
		raw += m.Data
	}
	if !strings.Contains(raw, tokA) || !strings.Contains(raw, tokB) {
		t.Errorf("sent message was altered: %q", raw)
	}
}
