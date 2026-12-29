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
	const jwt = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl"
	const h = "https://example.org/" + HiddenLink
	cases := []struct {
		name, in, want string
		hidden         bool
	}{
		{"long path token", "see https://example.org/p/acme/manage/" + tokA + " now", "see " + h + " now", true},
		{"jwt in path", "https://example.org/r/" + jwt, h, true},
		{"jwt in access_token", "https://example.org/r?access_token=" + jwt, h, true},
		{"data.ts.sig", "https://example.org/v/data.1700000000.sig", h, true},
		{"16 char path token", "https://example.org/m/Ab12Cd34Ef56Gh78", h, true},
		{"fragment token", "https://example.org/x#token=abc", h, true},
		{"fragment long", "https://example.org/x#" + tokA, h, true},
		{"unlisted param", "https://example.org/x?auth=abc", h, true},
		{"short code", "https://example.org/x?a=1&code=1234&b=2", h, true},
		{"nested encoded", "https://example.org/l?u=https%3A%2F%2Fa.test%2Fx%3Ft%3Dsecret", h, true},
		{"base64 plus slash", "https://example.org/c/ab+cd/ef0123456789/xyz==", h, true},
		{"html href amp", `<a href="https://example.org/x?a=1&amp;s=abc">go</a>`, `<a href="` + h + `">go</a>`, true},
		{"sentence period", "Open https://example.org/a/b9. Thanks", "Open " + h + ". Thanks", true},
		{"sentence comma", "Open https://example.org/a?k=1, then", "Open " + h + ", then", true},
		{"in parens", "(https://example.org/a/b)", "(" + h + ")", true},
		{"userinfo", "https://u:pw@example.org:8443/a", "https://example.org:8443/" + HiddenLink, true},
		{"userinfo bare host", "https://u:pw@example.org", "https://example.org/" + HiddenLink, true},
		{"userinfo host slash", "https://u:pw@example.org/", "https://example.org/" + HiddenLink, true},
		{"parens in path", "https://example.org/r/ab(cd)SECRET", h, true},
		{"apostrophe in path", "https://example.org/r/ab'cd'SECRET", h, true},
		{"trailing apostrophe", "'https://example.org/a/b'", "'" + h + "'", true},
		{"two urls", "https://a.test/x and https://b.test/y", "https://a.test/" + HiddenLink + " and https://b.test/" + HiddenLink, true},
		{"bare host", "https://example.org", "https://example.org", false},
		{"host slash", "https://example.org/", "https://example.org/", false},
		{"host slash period", "Visit https://example.org/.", "Visit https://example.org/.", false},
		{"already hidden", h, h, false},
		{"plain text", "Hello, your booking is confirmed.", "Hello, your booking is confirmed.", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, hidden := redactLinks(c.in)
			if got != c.want || hidden != c.hidden {
				t.Errorf("redactLinks(%q) = %q, %v; want %q, %v", c.in, got, hidden, c.want, c.hidden)
			}
			again, hiddenAgain := redactLinks(got)
			if again != got || hiddenAgain {
				t.Errorf("not idempotent: %q -> %q (%v)", got, again, hiddenAgain)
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
		if !strings.Contains(body, HiddenLink) || !strings.Contains(body, "Change or cancel") || !strings.Contains(body, "example.org/") {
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
