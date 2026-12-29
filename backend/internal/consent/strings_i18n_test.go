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

func TestLocalizePackOrder(t *testing.T) {
	packFile := &i18n.PackFile{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: "en-XA"}
	for k, english := range DefaultStrings {
		packFile.Entries = append(packFile.Entries, i18n.PackEntry{ID: stringIDs[k], Text: "[xa] " + english})
	}
	packs := i18n.CompilePacks(i18n.Public(), nil, []*i18n.PackFile{packFile})
	pack := i18n.NewPackResolver(i18n.Public(), nil, packs)
	withOwner := i18n.NewPackResolver(i18n.Public(), i18n.Overrides{
		"en-XA": {"core.consent.title": "[owner] Title"},
	}, packs)

	untouched := Settings{Title: DefaultStrings["title"], Text: DefaultStrings["text"]}
	strs, title, text, localized := Localize(untouched, pack.For("en-XA"))
	if strs["accept"] != "[xa] Accept all" || !localized {
		t.Errorf("label: %q localized=%v", strs["accept"], localized)
	}
	if title != "[xa] "+DefaultStrings["title"] || text != "[xa] "+DefaultStrings["text"] {
		t.Errorf("default saved copy must take the pack: %q %q", title, text)
	}

	changed := Settings{Title: "Saved title", Text: DefaultStrings["text"]}
	_, title, text, _ = Localize(changed, pack.For("en-XA"))
	if title != "Saved title" || text != "[xa] "+DefaultStrings["text"] {
		t.Errorf("changed saved title must beat the pack: %q %q", title, text)
	}

	_, title, _, _ = Localize(changed, withOwner.For("en-XA"))
	if title != "[owner] Title" {
		t.Errorf("owner override must beat both: %q", title)
	}

	_, title, text, localized = Localize(untouched, pack.For("en"))
	if title != DefaultStrings["title"] || text != DefaultStrings["text"] || localized {
		t.Errorf("english: %q %q %v", title, text, localized)
	}
}
