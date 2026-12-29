package i18n

import (
	"fmt"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	// FileFormat is the catalog file format this core reads and writes.
	FileFormat = 1
	// FormatMin and FormatMax bound the catalog formats this core reads.
	FormatMin = 1
	FormatMax = FileFormat
	// ScopePublic is the only catalog scope in phase 1.
	ScopePublic = "public"
)

// FormatError is a catalog written for a format outside [Min, Max].
type FormatError struct{ Got, Min, Max int }

func (e *FormatError) Error() string {
	if e.Min == e.Max {
		return fmt.Sprintf("catalog format %d, this core reads %d", e.Got, e.Min)
	}
	return fmt.Sprintf("catalog format %d, this core reads formats %d to %d", e.Got, e.Min, e.Max)
}

func checkFormat(got int) error {
	if got < FormatMin || got > FormatMax {
		return &FormatError{Got: got, Min: FormatMin, Max: FormatMax}
	}
	return nil
}

// CheckFormat refuses a catalog format outside [FormatMin, FormatMax] with a
// *FormatError.
func CheckFormat(got int) error { return checkFormat(got) }

// File is a catalog file: the English catalog (`hatamoto i18n extract`) or a
// translation of it (`hatamoto i18n import`).
type File struct {
	Format  int     `json:"format"`
	Scope   string  `json:"scope"`
	Locale  string  `json:"locale"`
	Entries []Entry `json:"entries"`
}

// ParseFile decodes a catalog file, refusing unknown members, trailing data,
// another format number and any scope but public.
func ParseFile(b []byte) (*File, error) { return parseFile(b, ScopePublic) }

// ParseScopeFile is ParseFile for an English catalog of scope, public or admin.
func ParseScopeFile(b []byte, scope string) (*File, error) {
	if scope != ScopePublic && scope != ScopeAdmin {
		return nil, fmt.Errorf("catalog scope %q is not public or admin", scope)
	}
	return parseFile(b, scope)
}

func parseFile(b []byte, scope string) (*File, error) {
	// The format is read first and leniently, so a newer file that adds members
	// is reported as a format mismatch, not as an unknown member. Input that is
	// not even an object falls through to the strict decode and its error.
	var head struct {
		Format int `json:"format"`
	}
	if jsonx.Unmarshal(b, &head) == nil {
		if err := checkFormat(head.Format); err != nil {
			return nil, err
		}
	}
	var f File
	if err := jsonx.Unmarshal(b, &f, jsonx.StrictNoUnknown); err != nil {
		return nil, fmt.Errorf("catalog file: %w", err)
	}
	if f.Scope != scope {
		return nil, fmt.Errorf("catalog scope %q, this core reads %q", f.Scope, scope)
	}
	return &f, nil
}

// EnglishFile is the file form of the English catalog c.
func EnglishFile(c *Catalog) File {
	return File{Format: FileFormat, Scope: ScopePublic, Locale: "en", Entries: c.Entries()}
}

// MarshalFile renders f deterministically: sorted maps, two-space indent and
// a trailing newline.
func MarshalFile(f File) ([]byte, error) {
	if f.Entries == nil {
		f.Entries = []Entry{}
	}
	b, err := jsonx.Indent(f)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// M declares a public core string at its call site and returns id. english is
// read by `hatamoto i18n extract`; at run time the catalog holds the text.
// Both arguments must be string literals.
func M(id, english string) string { return id }

// P declares a plural string: other is the English "other" form, forms are
// category, text pairs ("one", "{n} item"). Literals only; returns id.
func P(id, other string, forms ...string) string { return id }
