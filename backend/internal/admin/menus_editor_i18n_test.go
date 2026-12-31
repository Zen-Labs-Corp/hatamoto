package admin

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/render"
)

// editorMenu is a pseudo-pack menu editor page with a theme that declares
// every preset list and two classes: an entity row with a sub-item (row 0, 1),
// an untitled archive row (2), a heading (3) and a custom row whose style is
// not in the theme (4).
func editorMenu(t *testing.T) (body, control string) {
	t.Helper()
	g, fm := pseudoMenuRig(t)
	return editorPage(g, fm)
}

// editorPage adds the themed menu to the rig and renders its editor page,
// with the profile page as the control.
func editorPage(g *rig, fm *fakeMenus) (body, control string) {
	g.a.deps.Content.MenuTheme = func() render.MenuDecl {
		return render.MenuDecl{
			Styles:  []render.MenuPreset{{ID: "button", Label: "Button"}},
			Colors:  []render.MenuPreset{{ID: "accent", Label: "Accent", Swatch: "#2563eb"}},
			Badges:  []render.MenuPreset{{ID: "new", Label: "New"}},
			Icons:   []render.MenuPreset{{ID: "arrow", Label: "Arrow"}},
			Classes: []string{"footer-cta", "wide"},
		}
	}
	eid, name := uuid.New(), "About us"
	m := fm.add("Full", "header",
		&menu.MenuItem{Label: "About", LinkType: menu.LinkTypeEntity, EntityID: &eid, EntityName: &name,
			Children: []*menu.MenuItem{{Label: "Sub", LinkType: menu.LinkTypeCustom, URL: ptr("/s")}}},
		&menu.MenuItem{Label: "", LinkType: menu.LinkTypeArchive, URL: ptr("/category/news")},
		&menu.MenuItem{Label: "Text", LinkType: menu.LinkTypeNone},
		&menu.MenuItem{Label: "Link", LinkType: menu.LinkTypeCustom, URL: ptr("/x"), Attrs: menu.MenuItemAttrs{Style: "gone", Badge: "new"}})
	control = g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body = g.do("GET", menusPath+"/"+m.ID.String(), "owner-token", nil, nil).Body.String()
	return body, control
}

func TestMenuEditorFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	body, control := editorMenu(t)
	untitled := pl.T("admin.js.menu_untitled")

	// the Item settings and Preview cards
	wantAt(t, body, `id="menu-inspector-title">`, "Item settings", "</h2>")
	wantAt(t, body, `id="menu-preview-title">`, "Preview", "</h2>")
	wantAt(t, body, `aria-label="`, "Preview width", `"><button`)
	wantAt(t, body, `data-hm-preview-width="desktop">`, "Desktop", "</button>")
	wantAt(t, body, `data-hm-preview-width="mobile">`, "Mobile", "</button>")
	wantAt(t, body, `aria-label="`, "Preview colours", `"><button`)
	wantAt(t, body, `data-hm-preview-scheme="light">`, "Light", "</button>")
	wantAt(t, body, `data-hm-preview-scheme="dark">`, "Dark", "</button>")
	wantAt(t, body, `role="region" aria-label="`, "Menu preview", `" tabindex="0"`)
	wantAt(t, body, `name="menu-preview" title="`, "Preview of the menu", `"`)

	// the inspector template
	wantAt(t, body, `data-hm-ins-empty>`, "Select an item in the list to change its settings. Hold Shift or Ctrl and click to select several.", "</p>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-label">`, "Label", "</label>")
	wantAt(t, body, `<fieldset class="hm-segmented"><legend class="hm-visually-hidden">`, "Links to", "</legend>")
	wantAt(t, body, `data-hm-ins-type="entity">`, "Page", "</button>")
	wantAt(t, body, `data-hm-ins-type="custom">`, "Address", "</button>")
	wantAt(t, body, `data-hm-ins-type="archive">`, "Archive", "</button>")
	wantAt(t, body, `data-hm-ins-type="none">`, "No link", "</button>")
	wantAt(t, body, `data-hm-ins-page-link>`, "Open it", "</a>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-url">`, "Custom address", "</label>")
	wantAt(t, body, `data-hm-ins-target="none">`, "Shown as plain text, for example a heading above a group of links.", "</p>")
	wantAt(t, body, `data-hm-ins="newtab"><span>`, "Open in a new tab", "</span></label>")
	wantAt(t, body, `data-hm-ins-wrap="badge"><label class="hm-field__label" for="ins-badge">`, "Badge", "</label>")
	wantAt(t, body, `data-hm-ins-wrap="icon"><label class="hm-field__label" for="ins-icon">`, "Icon", "</label>")
	wantAt(t, body, `data-hm-ins-wrap="show"><label class="hm-field__label" for="ins-show">`, "Show on", "</label>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-class">`, "CSS classes", "</label>")
	wantAt(t, body, `role="group" aria-label="`, "Classes from your theme", `"><button`)
	wantAt(t, body, `data-hm-ins-advanced hidden><summary>`, "Advanced", "</summary>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-id">`, "HTML id", "</label>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-title">`, "Title attribute", "</label>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-aria">`, "Accessible name", "</label>")
	wantAt(t, body, `<label class="hm-field__label" for="ins-rel">`, "Link relations", "</label>")
	wantAt(t, body, `<span class="hm-field__label">`, "Output", "</span>")
	for _, w := range []string{"Indent", "Outdent", "Remove"} {
		wantAt(t, body, `data-hm-ins-op="`+strings.ToLower(w)+`"><span>`, w, "</span>")
	}

	// the chip words reach the script through the template
	wantRaw(t, body, `<span data-key="nolink">`+P("No link")+`</span><span data-key="nopage">`+P("No page")+`</span><span data-key="badaddress">`+P("Bad address")+`</span>`)

	// tree tools, tree foot and the add popover
	wantRaw(t, body, `placeholder="`+P("Filter")+`" aria-label="`+P("Filter items")+`"`)
	wantRaw(t, body, `aria-label="`+P("Collapse all")+`"`)
	wantRaw(t, body, `aria-label="`+P("Expand all")+`"`)
	wantRaw(t, body, `hm-menutree__foot hm-muted">`+P("Drag the grip to reorder, or hold Alt and use the arrow keys.")+`</p>`)
	wantRaw(t, body, `role="dialog" aria-label="`+P("Add an item")+`"`)
	for _, tab := range []struct{ id, label, selected, tabindex string }{
		{"pages", "Pages", "true", "0"}, {"address", "Address", "false", "-1"},
		{"heading", "Heading", "false", "-1"}, {"archive", "Archive", "false", "-1"},
	} {
		wantAt(t, body, `role="tab" id="add-tab-`+tab.id+`" aria-controls="add-panel-`+tab.id+`" aria-selected="`+tab.selected+`" tabindex="`+tab.tabindex+`">`, tab.label, "</button>")
	}
	wantRaw(t, body, `</svg><span>`+P("Add")+`</span></button></div></template>`)
	wantRaw(t, body, `aria-label="`+P("Search pages")+`" placeholder="`+P("Search pages")+`"`)
	wantRaw(t, body, `role="listbox" aria-multiselectable="true" aria-label="`+P("Pages")+`"`)
	wantAt(t, body, `data-hm-add-confirm="pages" disabled=""><span>`, "Add selected pages", "</span>")
	wantAt(t, body, `data-hm-add-confirm="address"><span>`, "Add address", "</span>")
	wantAt(t, body, `data-hm-add-confirm="heading"><span>`, "Add heading", "</span>")
	wantAt(t, body, `data-hm-add-confirm="archive"><span>`, "Add archive", "</span>")
	wantAt(t, body, `<label class="hm-field__label" for="add-address-url">`, "Address", "</label>")
	wantAt(t, body, `<label class="hm-field__label" for="add-heading-label">`, "Label", "</label>")

	// the shortcuts dialog
	wantRaw(t, body, `<kbd>`+P("Up")+`</kbd> <kbd>`+P("Down")+`</kbd></dt><dd>`+P("Move to the previous or next item")+`</dd>`)
	wantRaw(t, body, `<kbd>`+P("Alt")+`</kbd> + <kbd>`+P("Right")+`</kbd> <kbd>`+P("Left")+`</kbd>`)
	wantRaw(t, body, `<kbd>`+P("Enter")+`</kbd> `+P("or")+` <kbd>F2</kbd></dt><dd>`+P("Rename the item")+`</dd>`)
	wantRaw(t, body, `<kbd>`+P("Ctrl")+`</kbd> `+P("or")+` <kbd>`+P("Cmd")+`</kbd> + `+P("click")+`, <kbd>`+P("Shift")+`</kbd> + `+P("click")+`</dt><dd>`+P("Select several items")+`</dd>`)
	wantRaw(t, body, `<kbd>Z</kbd>, `+P("with")+` <kbd>`+P("Shift")+`</kbd> `+P("to redo")+`</dt><dd>`+P("Undo or redo")+`</dd>`)
	wantRaw(t, body, `<kbd>`+P("Delete")+`</kbd></dt><dd>`+P("Remove the item and its")+` <span class="hm-menueditor__word">`+P("sub-items")+`</span></dd>`)
	wantRaw(t, body, `<dd>`+P("Hide or show the")+` <span class="hm-menueditor__word">`+P("sub-items")+`</span> `+P("of the item")+`</dd>`)
	wantRaw(t, body, `<dd>`+P("Move the item up or down, with its")+` <span class="hm-menueditor__word">`+P("sub-items")+`</span></dd>`)
	wantRaw(t, body, `<kbd>N</kbd></dt><dd>`+P("Add an item")+`</dd>`)
	wantRaw(t, body, `<kbd>?</kbd></dt><dd>`+P("Show this list")+`</dd>`)
	for _, d := range []string{"Indent or outdent the item", "Duplicate the item", "Save the menu"} {
		wantRaw(t, body, `<dd>`+P(d)+`</dd>`)
	}

	// the item rows
	wantRaw(t, body, `<span class="hm-menutree__title">`+untitled+`</span>`)
	wantRaw(t, body, `data-hm-level>`+pl.T("admin.js.menu_item_level", i18n.A("n", "1"), i18n.A("level", "1"))+`</span>`)
	wantRaw(t, body, `data-hm-level>`+pl.T("admin.js.menu_item_level", i18n.A("n", "2"), i18n.A("level", "2"))+`</span>`)
	wantRaw(t, body, `aria-label="`+pl.T("admin.js.menu_actions_for", i18n.A("name", untitled))+`"`)
	wantRaw(t, body, `aria-label="`+pl.T("admin.js.menu_add_after", i18n.A("name", "About"))+`"`)
	wantRaw(t, body, `</svg>`+P("Without a link")+`</span>`)
	wantAt(t, body, `<span class="hm-visually-hidden">`, "Move up", `</span><span class="hm-visually-hidden"> item 1</span>`)
	wantAt(t, body, `<span class="hm-visually-hidden">`, "Move down", `</span><span class="hm-visually-hidden"> item 1</span>`)
	wantAt(t, body, `</svg>`, "Outdent", `<span class="hm-visually-hidden"> item 1</span>`)
	wantAt(t, body, `</svg>`, "Indent", `<span class="hm-visually-hidden"> item 1</span>`)
	wantAt(t, body, `</svg>`, "Duplicate", `<span class="hm-visually-hidden"> item 1 and its sub-items</span>`)
	wantRaw(t, body, `</svg>`+P("Move to")+`<span class="hm-visually-hidden"> `+pl.T("admin.menus.moveto_place", i18n.A("n", "1"))+`</span>`)
	wantAt(t, body, `</svg>`, "Remove", `<span class="hm-visually-hidden"> item 1 and its sub-items</span>`)
	wantAt(t, body, `</span>`, "Edit", `<span class="hm-visually-hidden"> item 1</span>`)
	wantRaw(t, body, `<label class="hm-field__label" for="i-0-label">`+P("Label"))
	wantRaw(t, body, `<legend class="hm-visually-hidden">`+P("Links to")+`</legend>`)
	wantRaw(t, body, `<noscript><p class="hm-field__help">`+P("After you change this, press")+` `)
	wantRaw(t, body, `<span>`+P("Update link fields")+`</span></button> `+P("to show the matching field.")+`</p></noscript>`)
	wantRaw(t, body, `<summary>`+P("Appearance")+`</summary>`)
	wantAt(t, body, `<label class="hm-field__label" for="i-4-style">`, "Style", "</label>")
	wantRaw(t, body, `id="i-4-style" name="i.4.style"><option value="">`+P("Default")+`</option><option value="gone" selected>`+pl.T("admin.menus.preset_missing", i18n.A("value", "gone"))+`</option>`)
	wantRaw(t, body, `id="i-4-color" name="i.4.color"><option value="">`+P("Default")+`</option>`)
	wantRaw(t, body, `id="i-4-badge" name="i.4.badge"><option value="">`+P("None")+`</option>`)
	wantRaw(t, body, `id="i-4-icon" name="i.4.icon"><option value="">`+P("None")+`</option>`)
	wantAt(t, body, `<label class="hm-field__label" for="i-4-show">`, "Show on", "</label>")
	wantRaw(t, body, `<option value="">`+P("All devices")+`</option><option value="desktop">`+P("Desktop only")+`</option><option value="mobile">`+P("Mobile only")+`</option>`)
	wantAt(t, body, `<label class="hm-field__label" for="i-4-class">`, "CSS classes", "</label>")
	wantRaw(t, body, `id="i-4-class-help">`+pl.T("admin.menus.classes_help_theme", i18n.A("classes", "footer-cta, wide"))+`</p>`)
	wantRaw(t, body, `<summary>`+P("Advanced")+`</summary>`)
	wantRaw(t, body, P("Read out instead of the label by screen readers."))
	wantRaw(t, body, P("Used for a custom address: a path like /about or a full address."))
	for _, id := range []string{"ins", "i-0"} {
		wantAt(t, body, `<label class="hm-field__label" for="`+id+`-entity">`, "Page or post", "</label>")
		wantAt(t, body, `<p class="hm-field__help" id="`+id+`-entity-help">`, "Used when the item links to a page or post.", "</p>")
	}
	for _, id := range []string{"ins-term", "i-2-term", "add-archive-term"} {
		wantAt(t, body, `<label class="hm-field__label" for="`+id+`">`, "Category or tag", "</label>")
	}
	for _, id := range []string{"ins-term", "i-2-term"} {
		wantAt(t, body, `<p class="hm-field__help" id="`+id+`-help">`, "Used when the item links to a category or tag archive.", "</p>")
	}
	wantAt(t, body, `<p class="hm-field__help" id="ins-url-help">`, "A path like /about or a full address.", "</p>")
	wantAt(t, body, `<p class="hm-field__help" id="add-address-url-help">`, "A path like /about or a full address.", "</p>")
	wantAt(t, body, `<p class="hm-field__help" id="add-heading-label-help">`, "Shown as plain text above a group of links.", "</p>")
	wantAt(t, body, `<p class="hm-field__help" id="add-archive-term-help">`, "The item links to the archive of this category or tag.", "</p>")
	wantAt(t, body, `<span class="hm-field__label" aria-hidden="true">`, "Colour", `</span><div data-hm-ins-group="color"><div class="hm-swatches hm-swatches--compact" role="radiogroup" aria-label="`+P("Colour")+`"`)
	wantAt(t, body, `<label class="hm-field__label" for="i-4-color">`, "Colour", "</label>")
	wantAt(t, body, `<button type="button" class="hm-btn hm-btn--ghost hm-btn--sm hm-btn--icon" aria-label="`, "Hide sub-items", `" aria-expanded="true" data-hm-collapse=""`)

	wantOwn(t, body, control, "Click an item or press Tab to reach the list, then use these keys. They do nothing while you type in a field.",
		"Drag the grip to reorder, or hold Alt and use the arrow keys.",
		"How your theme shows this menu, with the changes you have not saved yet. Select a link in the preview to select its item.",
		"Select an item in the list to change its settings. Hold Shift or Ctrl and click to select several.",
		"Shown as plain text, for example a heading above a group of links.",
		"After you change this, press", "to show the matching field.",
		"Any of nofollow, sponsored, ugc and me, separated by commas.")
}

// A menu without theme presets has no preset selects: the page still renders
// the fixed words in the pack.
func TestMenuEditorWithoutPresetsFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	g, fm := pseudoMenuRig(t)
	m := fm.add("Plain", "header", &menu.MenuItem{Label: "Link", LinkType: menu.LinkTypeCustom, URL: ptr("/x")})
	body := g.do("GET", menusPath+"/"+m.ID.String(), "owner-token", nil, nil).Body.String()
	wantRaw(t, body, `<span class="hm-menutree__title">Link</span>`)
	wantRaw(t, body, `id="i-0-class-help">`+P("Separate classes with spaces.")+`</p>`)
	if strings.Contains(body, `for="i-0-style"`) {
		t.Error("a theme without presets must not render the preset selects")
	}
}

// The words the script owns or glues to a number stay English under the pack
// until the script is converted.
func TestMenuEditorKeepsScriptOwnedWords(t *testing.T) {
	t.Parallel()

	body, _ := editorMenu(t)
	for _, s := range []string{
		`<span class="hm-visually-hidden"> item 1</span>`,
		`data-one="item" data-other="items"`,
		`data-hm-warn`,
		`<span class="hm-badge hm-badge--warning">`,
		`<kbd>D</kbd>`, `<kbd>N</kbd>`, `<kbd>Z</kbd>`, `<kbd>S</kbd>`, `<kbd>F2</kbd>`, `<kbd>?</kbd>`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{`>without a link<`, `>to fix<`} {
		if !strings.Contains(body, s) {
			t.Errorf("the count-glued word %q must stay English", s)
		}
	}
}

// Without a pack the theme-preset words keep their English text.
func TestMenuEditorThemePresetsInEnglish(t *testing.T) {
	t.Parallel()

	g, fm := newThemeMenuRig(t)
	body, _ := editorPage(g, fm)
	for _, s := range []string{
		`<option value="gone" selected>gone (not in this theme)</option>`,
		`id="i-4-class-help">Separate classes with spaces. From your theme: footer-cta, wide.</p>`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %q", s)
		}
	}
}
