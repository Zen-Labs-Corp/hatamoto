package consent

import (
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestDefaultStringsMatchCatalog(t *testing.T) {
	if len(DefaultStrings) != len(stringIDs) {
		t.Errorf("DefaultStrings has %d keys, stringIDs %d", len(DefaultStrings), len(stringIDs))
	}
	for k, english := range DefaultStrings {
		id, ok := stringIDs[k]
		if !ok {
			t.Errorf("key %q has no catalog ID", k)
			continue
		}
		e, ok := i18n.Public().Lookup(id)
		if !ok || e.Text != english {
			t.Errorf("%s: catalog %q (found %v), DefaultStrings %q", id, e.Text, ok, english)
		}
	}
}

func TestLocalizeSavedTitleIsFallback(t *testing.T) {
	r := i18n.NewResolver(i18n.Public(), i18n.Overrides{
		"fr": {"core.consent.accept": "[fr] Accept all"},
		"ar": {"core.consent.title": "[ar] Title"},
	})
	set := Settings{Title: "Saved title", Text: "Saved text"}

	strs, title, text, localized := Localize(set, r.For("fr"))
	if title != "Saved title" || text != "Saved text" || strs["accept"] != "[fr] Accept all" || strs["reject"] != "Reject all" || !localized {
		t.Errorf("fr: %q %q %v localized=%v", title, text, strs, localized)
	}
	_, title, text, localized = Localize(set, r.For("ar"))
	if title != "[ar] Title" || text != "Saved text" || !localized {
		t.Errorf("ar: %q %q localized=%v", title, text, localized)
	}
	for name, l := range map[string]i18n.Localizer{"en": r.For("en"), "zero": {}} {
		strs, title, text, localized := Localize(set, l)
		if title != "Saved title" || text != "Saved text" || localized || len(strs) != len(DefaultStrings) {
			t.Errorf("%s: %q %q localized=%v", name, title, text, localized)
		}
		for k, v := range DefaultStrings {
			if strs[k] != v {
				t.Errorf("%s: strs[%s] = %q", name, k, strs[k])
			}
		}
	}
}
