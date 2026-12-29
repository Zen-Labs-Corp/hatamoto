package i18n

import (
	"slices"
	"strings"
)

// MissingReason says why an English entry counts as missing in a pack.
type MissingReason string

const (
	MissingUntranslated MissingReason = "untranslated" // absent or empty text
	MissingPlaceholders MissingReason = "placeholders" // placeholders differ from English
	MissingPluralForm   MissingReason = "plural"       // a plural form the locale needs is absent; Form names it
	MissingNotPlural    MissingReason = "not plural"   // plural forms on a non-plural entry
)

// Missing is an English entry a pack does not cover usably.
type Missing struct {
	ID     string
	Reason MissingReason
	Form   string // the plural category, MissingPluralForm only
}

// Note is the short display note: "" untranslated, "placeholders",
// "not plural" or "plural: few".
func (m Missing) Note() string {
	switch m.Reason {
	case MissingPlaceholders, MissingNotPlural:
		return string(m.Reason)
	case MissingPluralForm:
		return "plural: " + m.Form
	}
	return ""
}

// PackReport is the result of checking one pack catalog file against the
// English catalog.
type PackReport struct {
	Locale     string            // normalized
	Total      int               // English entries; a plural entry counts once
	Translated int               // usable entries, outdated included
	Outdated   []string          // sorted ids whose Source differs from SourceHash of the English entry
	Missing    []Missing         // sorted by ID
	Extra      []string          // sorted ids not in the catalog (dropped)
	Texts      map[string]string // Key(id, form) -> text, usable entries only
}

// Available reports whether there is an English catalog to measure against.
func (r *PackReport) Available() bool { return r.Total > 0 }

// Percent is the completeness, rounded down so 100 means complete. It is 0
// when the report is not Available.
func (r *PackReport) Percent() int {
	if !r.Available() {
		return 0
	}
	return r.Translated * 100 / r.Total
}

// CheckPack compares f (already through ParsePackFile) to c. A pack entry is
// usable when its text is non-empty, its placeholders match the English
// source and, for a plural entry, every plural form the pack locale uses is
// present and valid. Anything else counts as missing and is not compiled. A
// usable entry whose Source differs from SourceHash of the English entry is
// also listed as outdated. Pack ids not in c are listed as extra and dropped.
// It does not apply the owner-override text rules, so & is accepted.
func (c *Catalog) CheckPack(f *PackFile) *PackReport {
	r := &PackReport{Texts: map[string]string{}}
	if f == nil {
		return r
	}
	r.Locale = f.Locale
	if loc, ok := NormalizeLocale(f.Locale); ok {
		r.Locale = loc
	}
	byID := make(map[string]PackEntry, len(f.Entries))
	for _, pe := range f.Entries {
		byID[pe.ID] = pe
	}
	var required []string
	for _, form := range PluralForms(r.Locale) {
		if form != "other" {
			required = append(required, form)
		}
	}
	english := c.Entries()
	r.Total = len(english)
	known := make(map[string]bool, len(english))
	for _, e := range english {
		known[e.ID] = true
		pe, ok := byID[e.ID]
		if !ok || pe.Text == "" {
			r.Missing = append(r.Missing, Missing{ID: e.ID, Reason: MissingUntranslated})
			continue
		}
		texts, reason, form := packTexts(e, pe, required)
		if reason != "" {
			r.Missing = append(r.Missing, Missing{ID: e.ID, Reason: reason, Form: form})
			continue
		}
		r.Translated++
		for k, v := range texts {
			r.Texts[k] = v
		}
		if pe.Source != "" && pe.Source != SourceHash(e) {
			r.Outdated = append(r.Outdated, e.ID)
		}
	}
	for _, pe := range f.Entries {
		if !known[pe.ID] {
			r.Extra = append(r.Extra, pe.ID)
		}
	}
	slices.Sort(r.Outdated)
	slices.Sort(r.Extra)
	slices.SortFunc(r.Missing, func(a, b Missing) int { return strings.Compare(a.ID, b.ID) })
	return r
}

// packTexts returns the compiled texts of one pack entry, or the reason (and
// the plural form for MissingPluralForm) when it is unusable.
func packTexts(e Entry, pe PackEntry, required []string) (map[string]string, MissingReason, string) {
	isPlural := len(e.Plural) > 0
	if !isPlural && len(pe.Plural) > 0 {
		return nil, MissingNotPlural, ""
	}
	if CheckPlaceholders(e.Text, pe.Text, false) != nil {
		return nil, MissingPlaceholders, ""
	}
	texts := map[string]string{Key(e.ID, "other"): pe.Text}
	if !isPlural {
		return texts, "", ""
	}
	for _, form := range required {
		text := pe.Plural[form]
		if text == "" {
			return nil, MissingPluralForm, form
		}
		if CheckPlaceholders(e.Text, text, true) != nil {
			return nil, MissingPlaceholders, ""
		}
		texts[Key(e.ID, form)] = text
	}
	return texts, "", ""
}
