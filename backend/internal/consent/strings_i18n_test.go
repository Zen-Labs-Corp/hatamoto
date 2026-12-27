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
