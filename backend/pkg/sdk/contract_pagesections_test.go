package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"testing"
)

// TestContractPageSectionsNames pins the render_page.sections surface (SDK 0.32).
func TestContractPageSectionsNames(t *testing.T) {
	if MaxPageSections != 8 {
		t.Errorf("MaxPageSections = %d, want 8", MaxPageSections)
	}
	got := jsonKeys(t, PageOptions{FullBlocks: true, Sections: []string{"x"}})
	if want := []string{"full_blocks", "sections"}; !slices.Equal(got, want) {
		t.Errorf("PageOptions keys = %v, want %v", got, want)
	}
	var m Manifest
	if err := jsonv2.Unmarshal([]byte(`{"render_page":{"sections":["x"]}}`), &m); err != nil {
		t.Fatal(err)
	}
	if s := m.PageSections(); len(s) != 1 || s[0] != "x" {
		t.Errorf("PageSections() = %v", s)
	}
}
