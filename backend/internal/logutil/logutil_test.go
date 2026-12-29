package logutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCapField(t *testing.T) {
	if got := CapField("short"); got != "short" {
		t.Fatalf("short value changed: %q", got)
	}
	exact := strings.Repeat("a", MaxField)
	if got := CapField(exact); got != exact {
		t.Fatal("value at the limit was cut")
	}
	got := CapField(strings.Repeat("é", 32*1024))
	if len(got) > MaxField+len("...") || !strings.HasSuffix(got, "...") || !utf8.ValidString(got) {
		t.Fatalf("bad cap: len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	// 3-byte rune straddling the limit must not be split.
	got = CapField("a" + strings.Repeat("€", 1000))
	if !utf8.ValidString(got) {
		t.Fatal("cut inside a rune")
	}
}

func TestRedactHookSecret(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/hooks/postmark/s3cret", "/hooks/postmark/[redacted]"},
		{"/hooks/postmark/a/b%2Fc", "/hooks/postmark/[redacted]"},
		{"/hooks/postmark", "/hooks/postmark"},
		{"/hooks/postmark/", "/hooks/postmark/"},
		{"/hooks", "/hooks"},
		{"/hooks/", "/hooks/"},
		{"/other/x/y", "/other/x/y"},
		{"/", "/"},
		{"/hooks//x", "/hooks//x"},
	}
	for _, c := range cases {
		if got := RedactHookSecret(c.in); got != c.want {
			t.Errorf("RedactHookSecret(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLineStripsLineBreaks(t *testing.T) {
	if got := Line("a\nb\r\nc"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("line break kept: %q", got)
	}
	if got := Line(strings.Repeat("x", 2*MaxField)); len(got) > MaxField+3 {
		t.Fatalf("not capped: %d", len(got))
	}
}

func TestLineStripsControlCharacters(t *testing.T) {
	if got := Line("a\r\nb\x00c\x1bd\x7fe"); got != "a  b c d e" {
		t.Errorf("Line = %q", got)
	}
}
