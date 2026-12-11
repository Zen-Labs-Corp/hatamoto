package wpimport

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The fixture is hand-built from the Max Mega Menu and UberMenu documented
// data formats, not taken from a real export.

func TestParseWXRMegaMenus(t *testing.T) {
	f, err := os.Open("testdata/menus-megamenu.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := ParseWXR(f, WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Menus) != 3 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	byName := map[string]Menu{}
	for _, m := range d.Menus {
		byName[m.Name] = m
	}

	mega := byName["Mega"]
	if len(mega.Items) != 4 {
		t.Fatalf("Mega items = %+v", mega.Items)
	}
	for i, it := range mega.Items {
		wantMega := ""
		if i == 0 {
			wantMega = megaMMM
		}
		if it.Layout != "" || it.Mega != wantMega || it.MegaUnread != "" {
			t.Errorf("Mega item %q: layout %q mega %q unread %q", it.Title, it.Layout, it.Mega, it.MegaUnread)
		}
	}
	if plugins, unread := menuMega(mega.Items); len(plugins) != 1 || plugins[0] != megaMMM || unread != nil {
		t.Errorf("menuMega(Mega) = %v %v", plugins, unread)
	}

	uber := byName["Uber"]
	if len(uber.Items) != 4 || uber.Items[0].Mega != megaUber || uber.Items[1].Layout != "column" {
		t.Fatalf("Uber items = %+v", uber.Items)
	}
	kept, removed := flattenLayout(uber.Items)
	if len(removed) != 1 || removed[0] != "Column" || len(kept) != 3 {
		t.Fatalf("flattenLayout: kept %+v removed %v", kept, removed)
	}
	for _, it := range kept[1:] {
		if it.ParentID != uber.Items[0].ID {
			t.Errorf("%q parent = %q, want the top item %q", it.Title, it.ParentID, uber.Items[0].ID)
		}
	}

	odd := byName["Odd"]
	if len(odd.Items) != 1 || odd.Items[0].Layout != "" || odd.Items[0].Mega != "" || odd.Items[0].MegaUnread != megaMMM {
		t.Errorf("Odd items = %+v", odd.Items)
	}
}

// TestMegaMenuFixtureValuesParse guards the hand-counted s:N: lengths: every
// serialised plugin meta value of the fixture parses, the odd one too (it is
// valid PHP, only its type is unknown to the import).
func TestMegaMenuFixtureValuesParse(t *testing.T) {
	raw, err := os.ReadFile("testdata/menus-megamenu.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`<wp:meta_key><!\[CDATA\[(_megamenu|_ubermenu_[a-z_]+|_uber_menu_[a-z_]+)\]\]></wp:meta_key><wp:meta_value><!\[CDATA\[(.*?)\]\]>`)
	found := 0
	for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
		found++
		if !strings.HasPrefix(m[2], "a:") {
			continue // _ubermenu_custom_item_type is a plain string
		}
		if _, err := phpUnserialize(m[2]); err != nil {
			t.Errorf("%s = %q: %v", m[1], m[2], err)
		}
	}
	if found != 8 {
		t.Errorf("found %d plugin meta values, want 8", found)
	}
}
