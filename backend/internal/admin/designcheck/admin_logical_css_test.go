package designcheck

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// The admin mirrors under dir="rtl" (#792): its CSS uses logical properties
// (UI-12). Same matcher as the theme check (logical_css_test.go).

const adminWebRoot = "../../../web/admin"

// adminLogicalAllow lists the physical lines that stay. An entry matches a
// reported line of File (relative to css/... under the admin web root) that
// contains Needle; an entry that matches nothing fails.
var adminLogicalAllow = []logicalAllowEntry{
	{"css/partials/tooltip.css", "content: attr(data-tooltip)", "centred: left 50% with translateX(-50%) is the same in both directions; the end/cards overrides are logical"},
	{"css/pages/pageeditor.css", ".hm-pe__frame {", "page editor canvas: the preview iframe is placed and scaled in physical px (js/canvas/host.js)"},
	{"css/pages/pageeditor.css", ".hm-pe__plusline {", "page editor canvas: centred on its insert point"},
	{"css/pages/pageeditor.css", ".hm-pe__hint {", "page editor canvas: centred over the preview"},
	{"css/pages/pageeditor.css", ".hm-pe__tag {", "page editor canvas: hangs from the outline's top-left corner that js/canvas places in px"},
	{"css/pages/pageeditor.css", ".hm-pe__tag--sel", "page editor canvas: as .hm-pe__tag"},
}

func TestAdminLogicalCSS(t *testing.T) {
	t.Parallel()

	found, err := physicalFS(os.DirFS(adminWebRoot), "css")
	if err != nil {
		t.Fatal(err)
	}
	for i := range found {
		found[i].File = "css/" + found[i].File
	}
	reportLogical(t, found, adminLogicalAllow)

	doc, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "| UI-12 |") {
		t.Error("UI-12 is missing from docs/ADMIN_UI_RULES.md")
	}
}

func TestAdminLogicalCSSFlagsNew(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"css/pages/x.css": {Data: []byte(".a{margin-left:1px}\n.b{float:right}\n")}}
	found, err := physicalFS(fsys, "css")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		t.Fatalf("want 2 hits, got %v", found)
	}
	for _, r := range found {
		if r.File != "pages/x.css" {
			t.Errorf("file = %q", r.File)
		}
	}
	for _, a := range adminLogicalAllow {
		for _, r := range found {
			if a.File == "css/"+r.File && strings.Contains(r.Text, a.Needle) {
				t.Errorf("%v is allowlisted", r)
			}
		}
	}
}
