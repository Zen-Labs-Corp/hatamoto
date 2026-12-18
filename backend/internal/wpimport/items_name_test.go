package wpimport

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A WordPress title can be longer than the 255 characters an entity name holds.
// It used to fail the item with a raw database error; it is now shortened.
func TestItemNameLongTitleIsShortened(t *testing.T) {
	long := strings.Repeat("Bike fitting, wheel builds and tune-ups. ", 8) // 328 characters
	name, cut := itemName(&Item{ID: "56", Title: long})
	if !cut || utf8.RuneCountInString(name) > maxNameLen || !strings.HasPrefix(long, name) {
		t.Errorf("long title: cut=%v, %d characters, want at most %d and a prefix of the title", cut, utf8.RuneCountInString(name), maxNameLen)
	}
	// Characters, not bytes: 255 Chinese characters are 765 bytes and still fit.
	cjk := strings.Repeat("车", maxNameLen)
	if name, cut := itemName(&Item{ID: "57", Title: cjk}); cut || name != cjk {
		t.Errorf("255 characters of Chinese: cut=%v, want it kept whole", cut)
	}
	if name, cut := itemName(&Item{ID: "58", Slug: "no-title"}); cut || name != "no-title" {
		t.Errorf("untitled item: name %q, want the slug", name)
	}
}
