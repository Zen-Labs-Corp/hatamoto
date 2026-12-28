package i18n

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Entry is one public core string: English text (the CLDR "other" form) and,
// for a plural message, its other English forms keyed by category.
type Entry struct {
	ID     string            `json:"id"`
	Text   string            `json:"text"`
	Plural map[string]string `json:"plural,omitempty"`
}

// Catalog is an immutable, validated set of entries.
type Catalog struct {
	byID map[string]Entry
	ids  []string // sorted
}

// categories are the plural forms besides "other", which is Entry.Text.
var categories = []string{"zero", "one", "two", "few", "many"}

// NewCatalog validates the entries and returns a catalog. Errors name the ID.
func NewCatalog(entries ...Entry) (*Catalog, error) { return newCatalog(ValidText, entries...) }

// NewAdminCatalog is NewCatalog with the pack text rules (& allowed): admin
// English has "Privacy & tracking"; html/template escapes it where printed.
func NewAdminCatalog(entries ...Entry) (*Catalog, error) {
	return newCatalog(ValidPackText, entries...)
}

func newCatalog(valid func(string) error, entries ...Entry) (*Catalog, error) {
	c := &Catalog{byID: make(map[string]Entry, len(entries))}
	for _, e := range entries {
		if !ValidID(e.ID) {
			return nil, fmt.Errorf("invalid string id %q", e.ID)
		}
		if _, dup := c.byID[e.ID]; dup {
			return nil, fmt.Errorf("%s: duplicate id", e.ID)
		}
		if err := valid(e.Text); err != nil {
			return nil, fmt.Errorf("%s: %w", e.ID, err)
		}
		var forms map[string]string
		if len(e.Plural) > 0 {
			forms = make(map[string]string, len(e.Plural))
		}
		for form, text := range e.Plural {
			if !slices.Contains(categories, form) {
				return nil, fmt.Errorf("%s: unknown plural category %q", e.ID, form)
			}
			if err := valid(text); err != nil {
				return nil, fmt.Errorf("%s:%s: %w", e.ID, form, err)
			}
			if err := CheckPlaceholders(e.Text, text, true); err != nil {
				return nil, fmt.Errorf("%s:%s: %w", e.ID, form, err)
			}
			forms[form] = text
		}
		e.Plural = forms
		c.byID[e.ID] = e
		c.ids = append(c.ids, e.ID)
	}
	slices.Sort(c.ids)
	return c, nil
}

// MustCatalog is NewCatalog for package-level vars; it panics on error.
func MustCatalog(entries ...Entry) *Catalog {
	c, err := NewCatalog(entries...)
	if err != nil {
		panic("i18n: " + err.Error())
	}
	return c
}

// Lookup returns the entry for id.
func (c *Catalog) Lookup(id string) (Entry, bool) {
	if c == nil {
		return Entry{}, false
	}
	e, ok := c.byID[id]
	return e, ok
}

// IDs returns the sorted IDs (a copy).
func (c *Catalog) IDs() []string {
	if c == nil {
		return nil
	}
	return slices.Clone(c.ids)
}

// Len is the number of entries.
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.ids)
}

// Key is the override key: id for "other" (or ""), id+":"+form otherwise.
func Key(id, form string) string {
	if form == "" || form == "other" {
		return id
	}
	return id + ":" + form
}

// SplitKey is the inverse of Key; form is "other" when key has no ":".
func SplitKey(key string) (id, form string) {
	id, form, ok := strings.Cut(key, ":")
	if !ok {
		return key, "other"
	}
	return id, form
}

// CheckOverride validates one owner text for key against the English entry.
func (c *Catalog) CheckOverride(key, text string) error {
	id, form := SplitKey(key)
	e, ok := c.Lookup(id)
	if !ok {
		return fmt.Errorf("unknown string id %q", id)
	}
	if form == "other" && key != id {
		return fmt.Errorf("%s: use the bare id for the other form", key)
	}
	if form != "other" {
		if !slices.Contains(categories, form) {
			return fmt.Errorf("%s: unknown plural category %q", id, form)
		}
		if len(e.Plural) == 0 {
			return fmt.Errorf("%s: not a plural string", id)
		}
	}
	if err := ValidText(text); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	if err := CheckPlaceholders(e.Text, text, len(e.Plural) > 0 && form != "other"); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// Entries returns the entries sorted by ID (Plural maps cloned).
func (c *Catalog) Entries() []Entry {
	if c == nil {
		return []Entry{}
	}
	out := make([]Entry, 0, len(c.ids))
	for _, id := range c.ids {
		e := c.byID[id]
		e.Plural = maps.Clone(e.Plural)
		out = append(out, e)
	}
	return out
}
