package mcpoauth

import (
	"strings"
	"unicode"
)

// MaxClientNameRunes caps a client's name (ADR 0020 Decision 3: "its length is capped").
const MaxClientNameRunes = 100

// DefaultClientName names a client that sent no usable name.
const DefaultClientName = "MCP client"

// CleanClientName drops control and format runes (unicode.Cc, unicode.Cf: bidi overrides,
// zero-width), turns every whitespace run into one space, trims, and caps at
// MaxClientNameRunes runes. An empty result is DefaultClientName.
func CleanClientName(s string) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if space {
			if n+2 > MaxClientNameRunes {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		if n >= MaxClientNameRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	if b.Len() == 0 {
		return DefaultClientName
	}
	return b.String()
}
