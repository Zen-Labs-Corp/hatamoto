package mcpoauth

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanClientName(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"whitespace", "  Example\tMCP\nclient ", "Example MCP client"},
		{"bidi and zero width", "a\u202Eb\u200Bc", "abc"},
		{"empty", "", DefaultClientName},
		{"nul", "\u0000", DefaultClientName},
		{"only spaces", " \t\n ", DefaultClientName},
		{"control between words", "a\u0000 b", "a b"},
		{"plain", "Example MCP client", "Example MCP client"},
	}
	for _, c := range cases {
		if got := CleanClientName(c.in); got != c.want {
			t.Errorf("%s: CleanClientName(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestCleanClientNameCap(t *testing.T) {
	got := CleanClientName(strings.Repeat("é", 150))
	if n := utf8.RuneCountInString(got); n != MaxClientNameRunes || !utf8.ValidString(got) {
		t.Errorf("runes = %d valid = %v, want %d valid", n, utf8.ValidString(got), MaxClientNameRunes)
	}
	got = CleanClientName(strings.Repeat("ab ", 80))
	if n := utf8.RuneCountInString(got); n > MaxClientNameRunes || strings.HasSuffix(got, " ") {
		t.Errorf("runes = %d, got %q", n, got)
	}
}
