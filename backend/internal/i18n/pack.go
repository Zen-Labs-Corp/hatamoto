package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	// ScopeAdmin is accepted in packs; the admin catalog is catalog/admin.en.json.
	ScopeAdmin = "admin"
	// PackMaxBytes caps one pack catalog file.
	PackMaxBytes = 8 << 20
	// PackMaxEntries caps the entries of one pack catalog file.
	PackMaxEntries = 20000
)

var sourceRE = regexp.MustCompile(`^[0-9a-f]{16}$`)

// PackEntry is one translated string of a pack catalog. Source is the
// SourceHash of the English entry it was translated from ("" = current).
// An empty Text means untranslated.
type PackEntry struct {
	ID     string            `json:"id"`
	Text   string            `json:"text"`
	Plural map[string]string `json:"plural,omitempty"`
	Source string            `json:"source,omitempty"`
}

// PackFile is a pack catalog file (catalog/public.json, catalog/admin.json).
// It is a superset of File, so an `i18n extract` output is a valid start.
type PackFile struct {
	Format  int         `json:"format"`
	Scope   string      `json:"scope"`
	Locale  string      `json:"locale"`
	Entries []PackEntry `json:"entries"`
}

// ValidPackText applies the pack text rules: 1..MaxTextLen runes, no < or >,
// no control, bidi-control or zero-width characters. Unlike ValidText it allows &.
func ValidPackText(s string) error {
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return fmt.Errorf("text is empty")
	}
	if n > MaxTextLen {
		return fmt.Errorf("text is %d characters, the limit is %d", n, MaxTextLen)
	}
	if strings.ContainsAny(s, "<>") {
		return fmt.Errorf("text contains < or >")
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("text contains a control character")
		}
		if hiddenRune(r) {
			return fmt.Errorf("text contains a bidirectional control or zero-width character")
		}
	}
	return nil
}

// hiddenRune reports bidi controls and zero-width characters, which can make
// shown text differ from its source. U+200C and U+200D (ZWNJ, ZWJ) are allowed:
// Persian, Urdu, Indic scripts and emoji sequences need them to spell words.
func hiddenRune(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200B, r == 0x200E, r == 0x200F:
		return true
	}
	return r == 0x061C || r == 0x2060 || r == 0xFEFF
}

// maxEchoRunes bounds a file-supplied value repeated in an error message.
const maxEchoRunes = 64

// clip shortens s to maxEchoRunes runes plus "…", so an error message cannot
// carry a whole attacker-sized value.
func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxEchoRunes {
		return s
	}
	return string([]rune(s)[:maxEchoRunes]) + "…"
}

// ReadPackFile reads a pack catalog file from r, reading at most PackMaxBytes
// plus one byte, and refuses a file over PackMaxBytes.
func ReadPackFile(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, PackMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > PackMaxBytes {
		return nil, fmt.Errorf("catalog file is over the limit of %d bytes", PackMaxBytes)
	}
	return b, nil
}

// checkEntryCount refuses more than PackMaxEntries elements in the top-level
// "entries" array while scanning the token stream, before anything is decoded
// into entries. Every element counts, whatever its JSON type, and the scan
// stops at the first excess. Malformed input is left to the typed decode to
// report.
func checkEntryCount(b []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	inEntries := false
	n := 0
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return nil
		}
		if !inEntries {
			inEntries = tok.Kind() == '[' && dec.StackDepth() == 2 && dec.StackPointer() == "/entries"
			continue
		}
		k := tok.Kind()
		if k == ']' && dec.StackDepth() == 1 {
			return nil
		}
		// An element is a scalar at depth 2 or a container opening at depth 3.
		depth := dec.StackDepth()
		if (k == '{' || k == '[') && depth == 3 || k != '{' && k != '[' && k != '}' && k != ']' && depth == 2 {
			if n++; n > PackMaxEntries {
				return fmt.Errorf("catalog has %d entries, the limit is %d", n, PackMaxEntries)
			}
		}
	}
}

// ParsePackFile decodes and validates a pack catalog file. It refuses a file
// over PackMaxBytes, a format outside [FormatMin, FormatMax] (*FormatError),
// unknown members, a bad scope or locale, too many entries and any bad entry.
func ParsePackFile(b []byte) (*PackFile, error) {
	if len(b) > PackMaxBytes {
		return nil, fmt.Errorf("catalog file is %d bytes, the limit is %d", len(b), PackMaxBytes)
	}
	var head struct {
		Format int `json:"format"`
	}
	if jsonx.Unmarshal(b, &head) == nil {
		if err := checkFormat(head.Format); err != nil {
			return nil, err
		}
	}
	if err := checkEntryCount(b); err != nil {
		return nil, err
	}
	var f PackFile
	if err := jsonx.Unmarshal(b, &f, jsonx.StrictNoUnknown); err != nil {
		return nil, fmt.Errorf("catalog file: %w", err)
	}
	if f.Scope != ScopePublic && f.Scope != ScopeAdmin {
		return nil, fmt.Errorf("catalog scope %q, want %q or %q", clip(f.Scope), ScopePublic, ScopeAdmin)
	}
	loc, ok := NormalizeLocale(f.Locale)
	if !ok {
		return nil, fmt.Errorf("catalog locale %q is not a valid language tag", clip(f.Locale))
	}
	f.Locale = loc
	if len(f.Entries) > PackMaxEntries {
		return nil, fmt.Errorf("catalog has %d entries, the limit is %d", len(f.Entries), PackMaxEntries)
	}
	seen := make(map[string]bool, len(f.Entries))
	for _, e := range f.Entries {
		if !ValidID(e.ID) {
			return nil, fmt.Errorf("invalid string id %q", clip(e.ID))
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("%s: duplicate id", clip(e.ID))
		}
		seen[e.ID] = true
		if e.Source != "" && !sourceRE.MatchString(e.Source) {
			return nil, fmt.Errorf("%s: source %q is not 16 lower-case hex characters", clip(e.ID), clip(e.Source))
		}
		if e.Text != "" {
			if err := ValidPackText(e.Text); err != nil {
				return nil, fmt.Errorf("%s: %w", clip(e.ID), err)
			}
		}
		for _, form := range slices.Sorted(maps.Keys(e.Plural)) {
			if !slices.Contains(categories, form) {
				return nil, fmt.Errorf("%s: plural key %q is not a plural category (the other form goes in text)", clip(e.ID), clip(form))
			}
			if text := e.Plural[form]; text != "" {
				if err := ValidPackText(text); err != nil {
					return nil, fmt.Errorf("%s:%s: %w", clip(e.ID), clip(form), err)
				}
			}
		}
	}
	return &f, nil
}

// SourceHash identifies the English text an entry was translated from: the hex
// of the first 8 bytes of SHA-256 over Text, then for each plural category
// present, in categories order, "\x1f"+category+"\x1e"+text. Published packs
// carry it, so the framing must not change.
func SourceHash(e Entry) string {
	h := sha256.New()
	h.Write([]byte(e.Text))
	for _, cat := range categories {
		if text, ok := e.Plural[cat]; ok {
			h.Write([]byte("\x1f" + cat + "\x1e" + text))
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}
