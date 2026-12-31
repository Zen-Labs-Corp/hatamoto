package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/menu"
)

var errBoom = errors.New("boom")

// createFailMenus is the fake menu store whose CreateMenu fails.
type createFailMenus struct{ *fakeMenus }

func (createFailMenus) CreateMenu(context.Context, *menu.CreateMenuInput) (*menu.Menu, error) {
	return nil, errBoom
}

// failingPickers is a Pickers whose searches fail.
type failingPickers struct{}

func (failingPickers) SearchEntities(context.Context, string, int) ([]PickOption, error) {
	return nil, errBoom
}
func (failingPickers) SearchTerms(context.Context, string, int) ([]PickOption, error) {
	return nil, errBoom
}
func (failingPickers) EntityName(context.Context, uuid.UUID) string { return "" }

const menusPath = "/admin/theme/menus"

// pseudoMenuRig is newThemeMenuRig with the pseudo pack as the admin default.
func pseudoMenuRig(t *testing.T) (*rig, *fakeMenus) {
	t.Helper()
	g, fm := newThemeMenuRig(t)
	pseudoDefault(t, g)
	return g, fm
}

func menuNotice(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `<div class="hm-callout__body">`)
	if !ok {
		t.Fatalf("no notice in:\n%s", firstLines(body, 8))
	}
	notice, _, _ := strings.Cut(rest, "</div>")
	return notice
}

func TestMenuListFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, fm := pseudoMenuRig(t)
	main := fm.add("Main", "header")
	fm.add("Old", "gone")
	fm.add("None", "")
	fm.add("Foot", "footer")
	fm.add("Side", "sidebar")
	control := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body := g.do("GET", menusPath, "owner-token", nil, nil).Body.String()

	wantAt(t, body, `<title>`, "Menus", ` · `)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Menus", "</caption>")
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Name", "</th>")
	wantAt(t, body, `<th scope="col">`, "Location", "</th>")
	wantAt(t, body, `<th scope="col">`, "Identifier", "</th>")
	wantAt(t, body, `<a role="menuitem" href="`+menusPath+`/`+main.ID.String()+`">`, "Edit", "</a>")
	wantRaw(t, body, `data-hm-confirm="`+esc(pl.T(msgMenusDeleteRowConfirm, i18n.A("name", "Main")))+`" data-hm-confirm-label="`+P("Delete menu")+`" data-hm-post="`+menusPath+`/`+main.ID.String()+`/delete" data-tone="danger" data-hm-danger>`+P("Delete")+`</a>`)
	// the badge: None, the unused key, a core location the theme does not declare
	badge := func(text string) string {
		return `<span class="hm-badge__dot" aria-hidden="true"></span>` + text + `</span>`
	}
	wantRaw(t, body, badge(P("None")))
	wantRaw(t, body, badge(pl.T(msgMenusLocationUnused, i18n.A("key", "gone"))))
	wantRaw(t, body, badge(P("Footer")))
	wantRaw(t, body, badge(P("Sidebar")))
	wantRaw(t, body, badge("Header")) // the theme's own title is data

	// the dialog: title, fields, the location picker, buttons
	wantAt(t, body, `id="new-menu-title">`, "New menu", "</h2>")
	wantAt(t, body, `<span>`, "New menu", "</span></a>")
	wantAt(t, body, `for="menu-name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, body, `<span class="hm-field__req"><span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span>`)
	wantAt(t, body, `for="menu-location">`, "Location", "</label>")
	wantAt(t, body, `id="menu-location-help">`, "Where your theme shows this menu. Themes can add their own locations.", "</p>")
	wantRaw(t, body, `<option value="" selected>`+P("No location")+`</option><optgroup label="`+P("Site")+`"><option value="header">`+P("Header")+`</option><option value="footer">`+P("Footer")+`</option><option value="sidebar">`+P("Sidebar")+`</option></optgroup><optgroup label="Hanshi"><option value="follow">Follow</option></optgroup>`)
	wantRaw(t, body, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`+P("Cancel")+`</span></button><button type="submit" class="hm-btn hm-btn--primary" form="new-menu-form"><span>`+P("Create menu")+`</span></button>`)
	wantOwn(t, body, control, "Identifier", "Create menu", "No location", "Where your theme shows this menu. Themes can add their own locations.")

	// no menus: the empty state; a theme without a title: the fallback group
	e, _ := newRig2(t)
	empty := e.do("GET", menusPath, "owner-token", nil, nil).Body.String()
	wantAt(t, empty, `<p class="hm-empty__title">`, "No menus yet", "</p>")
	wantAt(t, empty, `<p class="hm-muted">`, "Create a menu, then choose where it appears.", "</p>")
	wantRaw(t, empty, `<optgroup label="`+P("Theme")+`"><option value="follow">Follow</option></optgroup>`)
}

// newRig2 is a rig whose theme declares a location but no title, under the pseudo pack.
func newRig2(t *testing.T) (*rig, *fakeMenus) {
	t.Helper()
	fm := newFakeMenus()
	g := newRig(t, func(d *Deps) {
		d.Growth.Menus = fm
		d.Growth.Pickers = fakePickers{}
		d.Content.MenuLocations = func() (string, []menu.DeclLocation) {
			return "", []menu.DeclLocation{{Name: "follow", Title: "Follow"}}
		}
	})
	pseudoDefault(t, g)
	return g, fm
}

func TestMenuCreateFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, fm := pseudoMenuRig(t)
	fm.add("Taken", "")
	control := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()

	page := g.do("GET", menusPath+"/new", "owner-token", nil, nil).Body.String()
	wantAt(t, page, `<h1>`, "New menu", "</h1>")
	wantAt(t, page, `<li aria-current="page">`, "New menu", "</li>")
	wantAt(t, page, `for="menu-name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, page, `<span class="hm-field__req"><span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span>`)
	wantAt(t, page, `<span>`, "Cancel", "</span></a>")
	wantAt(t, page, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Create menu", "</span>")
	wantOwn(t, page, control, "Create menu", "Where your theme shows this menu. Themes can add their own locations.")

	// the 422s: error, summary label, field error
	post := func(name, loc string) string {
		rec := g.do("POST", menusPath, "owner-token", url.Values{"name": {name}, "location": {loc}}, nil)
		if rec.Code != 422 {
			t.Fatalf("%q: %d", name, rec.Code)
		}
		return rec.Body.String()
	}
	body := post("  ", "nowhere")
	wantRaw(t, body, `<li><a href="#menu-name">`+P("Name")+`: `+pl.T(msgMenusNameRequired)+`</a></li><li><a href="#menu-location">`+P("Location")+`: `+pl.T(msgMenusLocationInvalid)+`</a></li>`)
	wantRaw(t, body, `id="menu-name-error">`+pl.T(msgMenusNameRequired)+`</p>`)
	wantAt(t, body, `<h1>`, "New menu", "</h1>")
	wantRaw(t, post(strings.Repeat("a", 101), ""), `id="menu-name-error">`+pl.T(msgMenusNameTooLongCreate)+`</p>`)
	wantRaw(t, post("taken", ""), `id="menu-name-error">`+pl.T(msgMenusNameTaken)+`</p>`)

	failing := newRig(t, func(d *Deps) { d.Growth.Menus = createFailMenus{newFakeMenus()}; d.Growth.Pickers = fakePickers{} })
	pseudoDefault(t, failing)
	rec := failing.do("POST", menusPath, "owner-token", url.Values{"name": {"Okay"}, "location": {""}}, nil)
	if rec.Code != 422 {
		t.Fatalf("create failure: %d", rec.Code)
	}
	wantRaw(t, rec.Body.String(), `id="menu-name-error">`+pl.T(msgMenusCreateFail)+`</p>`)

	rec = g.do("POST", menusPath, "owner-token", url.Values{"name": {"Okay"}, "location": {"footer"}}, nil)
	if rec.Code != http.StatusSeeOther || flashText(t, rec) != pl.T(msgMenusCreated) || flashText(t, rec) == "Menu created." {
		t.Errorf("create: %d flash %q", rec.Code, flashText(t, rec))
	}
}

func TestMenuEditFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, fm := pseudoMenuRig(t)
	eid, name := uuid.New(), "About us"
	full := fm.add("Full", "gone",
		&menu.MenuItem{Label: "About", LinkType: menu.LinkTypeEntity, EntityID: &eid, EntityName: &name},
		&menu.MenuItem{Label: "Gone", LinkType: menu.LinkTypeEntity},
		&menu.MenuItem{Label: "Text", LinkType: menu.LinkTypeNone},
		&menu.MenuItem{Label: "", LinkType: menu.LinkTypeArchive, URL: ptr("/category/news")},
		&menu.MenuItem{Label: "Link", LinkType: menu.LinkTypeCustom, URL: ptr("/x")})
	empty := fm.add("Empty", "")
	control := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body := g.do("GET", menusPath+"/"+full.ID.String(), "owner-token", nil, nil).Body.String()

	wantRaw(t, body, `<h1>`+pl.T(msgMenusEditTitle, i18n.A("name", "Full"))+`</h1>`)
	wantRaw(t, body, `</svg><span>`+P("Keyboard shortcuts")+`</span></button>`)
	wantAt(t, body, `name="_op" value="save">`, "Save", "</button>")
	wantAt(t, body, `id="menu-details-title">`, "Details", "</h2>")
	wantAt(t, body, `<label class="hm-field__label" for="name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, body, `<label class="hm-field__label" for="location">`, "Location", "</label>")
	wantAt(t, body, `id="location-help">`, "Where your theme shows this menu. Themes can add their own locations.", "</p>")
	// the unused location is kept, under its own group
	wantRaw(t, body, `<optgroup label="`+P("Not used by the active theme")+`"><option value="gone" selected>gone</option></optgroup>`)
	wantAt(t, body, `id="menu-items-title">`, "Items", "</h2>")
	wantAt(t, body, `<p class="hm-muted">`, "Reorder with the buttons or by dragging. Indent an item to make it a sub-item of the one above. Nothing changes on your site until you save the menu.", "</p>")
	// the add row and the Move to row
	wantAt(t, body, `<label class="hm-field__label" for="add-type">`, "New item links to", "</label>")
	wantRaw(t, body, `<option value="entity">`+P("A page or post")+`</option><option value="custom">`+P("A custom address")+`</option><option value="archive">`+P("A category or tag archive")+`</option><option value="none">`+P("No link")+`</option>`)
	wantAt(t, body, `<span>`, "Add item", "</span></button>")
	wantAt(t, body, `<label class="hm-field__label" for="moveto-target">`, "Move to", "</label>")
	wantRaw(t, body, `<option value="">`+P("Choose where")+`</option><option value="top">`+P("Top level")+`</option><option value="0">`+pl.T("admin.js.menu_under", i18n.A("name", "About"))+`</option>`)
	wantRaw(t, body, `<option value="3">`+pl.T("admin.js.menu_under", i18n.A("name", pl.T("admin.js.menu_untitled")))+`</option>`)
	wantAt(t, body, `id="moveto-target-help">`, "Choose a place here, then use Move to in the actions menu of the item to move. Its sub-items go with it.", "</p>")
	// the row summaries and the no-link warning
	for _, s := range []string{
		pl.T(msgMenusKindEntity) + " · About us", pl.T(msgMenusKindEntity), pl.T(msgMenusNoLink),
		pl.T(msgMenusKindArchive) + " · /category/news", pl.T(msgMenusKindLink) + " · /x",
	} {
		wantRaw(t, body, `hm-menutree__target-summary">`+s+`<`)
	}
	wantRaw(t, body, `<div class="hm-callout__body">`+pl.T(msgMenusNoLinkWarning)+`</div>`)
	// the save bar
	wantAt(t, body, `<span class="hm-savebar__aside"><a class="hm-btn hm-btn--danger-text" href="`+menusPath+`/`+full.ID.String()+`/delete"><span>`, "Delete menu", "</span>")
	wantAt(t, body, `<span class="hm-savestate__text">`, "All changes saved", "</span>")
	wantAt(t, body, `data-hm-undo-all="" hidden=""><span>`, "Undo", "</span>")
	wantAt(t, body, `data-hm-redo="" hidden=""><span>`, "Redo", "</span>")
	wantAt(t, body, `data-hm-editor-only="" hidden=""><span>`, "Discard changes", "</span>")
	wantAt(t, body, `href="`+menusPath+`"><span>`, "Back to menus", "</span></a>")
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary" name="_op" value="save"><span>`, "Save", "</span>")
	wantOwn(t, body, control, "Keyboard shortcuts", "Items", "Move to", "Top level", "Choose where", "Discard changes", "Back to menus", "Add item", "New item links to")

	// no items: the empty state
	none := g.do("GET", menusPath+"/"+empty.ID.String(), "owner-token", nil, nil).Body.String()
	wantAt(t, none, `<p class="hm-empty__title">`, "This menu has no items", "</p>")
	wantAt(t, none, `<p class="hm-muted">`, "Add the first item below.", "</p>")
}

func TestMenuSaveFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, fm := pseudoMenuRig(t)
	m := fm.add("Main", "header")
	path := menusPath + "/" + m.ID.String()
	rows3 := func(op, target string) url.Values {
		f := itemForm("Main", [4]string{"A", "custom", "0", "/a"}, [4]string{"B", "custom", "0", "/b"}, [4]string{"B1", "custom", "1", "/b1"})
		f.Set("_op", op)
		if target != "" {
			f.Set("moveto_target", target)
		}
		return f
	}

	// the 16 structural-edit notices
	for _, tc := range []struct{ op, target, id string }{
		{"add", "", msgMenusNoteAdded}, {"refresh", "", msgMenusNoteLinkUpdated}, {"remove.0", "", msgMenusNoteRemoved},
		{"dup.0", "", msgMenusNoteDuplicated}, {"indent.0", "", msgMenusNoteCannotIndent}, {"indent.1", "", msgMenusNoteIndented},
		{"outdent.0", "", msgMenusNoteAtTop}, {"outdent.2", "", msgMenusNoteMovedOut}, {"up.0", "", msgMenusNoteFirst},
		{"up.1", "", msgMenusNoteMovedUp}, {"down.1", "", msgMenusNoteLast}, {"down.0", "", msgMenusNoteMovedDown},
		{"moveto.0", "", msgMenusNoteChooseTarget}, {"moveto.0", "0", msgMenusNoteUnderSelf}, {"moveto.0", "1", msgMenusNoteMoved},
	} {
		rec := g.do("POST", path, "owner-token", rows3(tc.op, tc.target), nil)
		if got := menuNotice(t, rec.Body.String()); rec.Code != 200 || got != pl.T(tc.id) || got == adminEnglish().T(tc.id) {
			t.Errorf("%s %s: %d notice %q, want %q", tc.op, tc.target, rec.Code, got, pl.T(tc.id))
		}
	}
	deep := itemForm("Main", [4]string{"A", "custom", "0", "/a"}, [4]string{"B", "custom", "0", "/b"}, [4]string{"B1", "custom", "1", "/b"}, [4]string{"B2", "custom", "2", "/b"},
		[4]string{"B3", "custom", "3", "/b"}, [4]string{"B4", "custom", "4", "/b"}, [4]string{"B5", "custom", "5", "/b"})
	deep.Set("_op", "moveto.1")
	deep.Set("moveto_target", "0")
	if got := menuNotice(t, g.do("POST", path, "owner-token", deep, nil).Body.String()); got != pl.T(msgMenusNoteTooDeep) {
		t.Errorf("too deep: %q", got)
	}
	full := itemForm("Main")
	for i := 0; i < maxMenuItems; i++ {
		p := "i." + strconv.Itoa(i) + "."
		full.Set(p+"label", "x")
		full.Set(p+"type", "custom")
		full.Set(p+"url", "/x")
		full.Set(p+"depth", "0")
	}
	full.Set("_op", "add")
	if got := menuNotice(t, g.do("POST", path, "owner-token", full, nil).Body.String()); got != pl.T(msgMenusLimit) {
		t.Errorf("limit notice: %q", got)
	}

	// save errors: the summary, the field error
	save := func(f url.Values) string {
		rec := g.do("POST", path, "owner-token", f, nil)
		if rec.Code != 422 {
			t.Fatalf("want 422, got %d", rec.Code)
		}
		return rec.Body.String()
	}
	body := save(itemForm("  ", [4]string{"A", "custom", "0", "/a"}))
	wantRaw(t, body, `<li><a href="#name">`+P("Name")+`: `+pl.T(msgEntitiesNameEmpty)+`</a></li>`)
	body = save(itemForm(strings.Repeat("a", 101), [4]string{"A", "custom", "0", "/a"}))
	wantRaw(t, body, `<li><a href="#name">`+P("Name")+`: `+pl.T(msgMenusTooLong)+`</a></li>`)
	f := itemForm("Main", [4]string{"A", "custom", "0", "/a"})
	f.Set("location", "nowhere")
	wantRaw(t, save(f), `<li><a href="#location">`+P("Location")+`: `+pl.T(msgMenusLocationInvalid)+`</a></li>`)
	over := itemForm("Main")
	for i := 0; i <= maxMenuItems; i++ {
		p := "i." + strconv.Itoa(i) + "."
		over.Set(p+"label", "x")
		over.Set(p+"type", "custom")
		over.Set(p+"url", "/x")
	}
	wantRaw(t, save(over), `<li><a href="#name">`+P("Name")+`: `+pl.T(msgMenusTooManyItems)+`</a></li>`)

	f = itemForm("Main", [4]string{"", "custom", "0", "/a"}, [4]string{"B", "custom", "0", "javascript:x"}, [4]string{"T", "entity", "0", ""}, [4]string{"U", "archive", "0", ""})
	f.Set("i.2.entity_q", "no such page")
	f.Set("i.3.term_q", "no such tag")
	body = save(f)
	item := func(n int, k string, msg string) string {
		return `<li><a href="#i-` + strconv.Itoa(n) + `-` + k + `">` + pl.T(msgMenusItemN, i18n.A("n", strconv.Itoa(n+1))) + `: ` + msg + `</a></li>`
	}
	wantRaw(t, body, item(0, "label", pl.T(msgMenusLabelRequired)))
	wantRaw(t, body, item(1, "url", pl.T(msgMenusURLInvalid)))
	wantRaw(t, body, item(2, "entity", pl.T(msgMenusEntityRequired)))
	wantRaw(t, body, item(3, "term", pl.T(msgMenusTermRequired)))
	wantRaw(t, body, `<p class="hm-field__error">`+pl.T(msgMenusItemsAttention)+`</p>`)
	wantRaw(t, save(itemForm("Main", [4]string{strings.Repeat("a", 101), "custom", "0", "/a"})), item(0, "label", pl.T(msgMenusTooLong)))

	// the store refuses: the linked page is gone / the save fails / the menu was deleted meanwhile
	ok := itemForm("Main", [4]string{"A", "custom", "0", "/a"})
	fm.replaceErr = menu.ErrEntityMissing
	wantRaw(t, save(ok), `<li><a href="#name">`+P("Name")+`: `+pl.T(msgMenusEntityMissing)+`</a></li>`)
	fm.replaceErr = errBoom
	if rec := g.do("POST", path, "owner-token", ok, nil); rec.Code != 500 {
		t.Errorf("save failure: %d", rec.Code)
	} else {
		wantRaw(t, rec.Body.String(), `<li><a href="#name">`+P("Name")+`: `+pl.T(msgMenusSaveFail)+`</a></li>`)
	}
	fm.replaceErr = menu.ErrMenuNotFound
	gone := g.do("POST", path, "owner-token", ok, nil)
	wantAll(t, gone.Body.String(), "Menu not found", "That menu was deleted.", "Back to menus")
	fm.replaceErr = nil
	rec := g.do("POST", path, "owner-token", ok, nil)
	if rec.Code != 303 || flashText(t, rec) != pl.T(msgMenusSaved) {
		t.Errorf("save: %d flash %q", rec.Code, flashText(t, rec))
	}

	// unknown menu, bad form, the confirm page, the delete
	missing := g.do("GET", menusPath+"/"+uuid.NewString(), "owner-token", nil, nil)
	if missing.Code != 404 {
		t.Fatalf("unknown menu: %d", missing.Code)
	}
	wantAll(t, missing.Body.String(), "Menu not found", "That menu does not exist.", "Back to menus")
	confirm := g.do("GET", path+"/delete", "owner-token", nil, nil).Body.String()
	wantRaw(t, confirm, `<h1>`+pl.T(msgMenusDeleteTitle, i18n.A("name", "Main"))+`</h1>`)
	wantRaw(t, confirm, `<p>`+pl.T(msgMenusDeleteBody)+`</p>`)
	wantAll(t, confirm, "Delete menu")
	del := g.do("POST", path+"/delete", "owner-token", url.Values{}, nil)
	if del.Code != 303 || flashText(t, del) != pl.T(msgMenusDeleted) {
		t.Errorf("delete: %d flash %q", del.Code, flashText(t, del))
	}
	wantAll(t, g.do("POST", path+"/delete", "owner-token", url.Values{}, nil).Body.String(), "Menu not found", "That menu does not exist.")

	// the menus service is off
	off := newRig(t, func(d *Deps) {})
	pseudoDefault(t, off)
	for _, p := range []string{menusPath, menusPath + "/new", menusPath + "/" + uuid.NewString()} {
		rec := off.do("GET", p, "owner-token", nil, nil)
		if rec.Code != 503 {
			t.Fatalf("%s: %d", p, rec.Code)
		}
		wantAll(t, rec.Body.String(), "Not available", "Menus is not available on this server.")
	}
}

func TestMenuPreviewFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	reply := func(g *rig, f url.Values) *httptest.ResponseRecorder {
		return g.do("POST", menusPath+"/preview", "owner-token", f, nil)
	}
	same := func(rec *httptest.ResponseRecorder, code int, id string) {
		t.Helper()
		if want := pl.T(id) + "\n"; rec.Code != code || rec.Body.String() != want || want == adminEnglish().T(id)+"\n" {
			t.Errorf("%s: %d %q, want %d %q", id, rec.Code, rec.Body.String(), code, want)
		}
	}
	form := itemForm("Main", [4]string{"Home", "custom", "0", "/"}, [4]string{"", "custom", "0", "/x"})
	var labels []string
	g := menuPreviewRig(t, func(_ *http.Request, _ string, m *menu.Menu) ([]byte, string, error) {
		for _, it := range m.Items {
			labels = append(labels, it.Label)
		}
		return []byte("x"), "", nil
	})
	pseudoDefault(t, g)
	if rec := reply(g, form); rec.Code != 200 || len(labels) != 2 || labels[1] != pl.T(msgMenusUntitled) || labels[1] == "Untitled item" {
		t.Errorf("untitled label: %d %v", rec.Code, labels)
	}
	big := url.Values{}
	for i := 0; i <= maxMenuItems; i++ {
		p := "i." + strconv.Itoa(i) + "."
		big.Set(p+"label", "x")
		big.Set(p+"type", "custom")
		big.Set(p+"url", "/x")
	}
	same(reply(g, big), http.StatusUnprocessableEntity, msgMenusLimit)
	unreadable := httptest.NewRequest("POST", menusPath+"/preview", strings.NewReader("%zz"))
	unreadable.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	unreadable.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(unreadable, "owner-token", nil)
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, unreadable)
	same(rec, http.StatusBadRequest, msgBuilderFormUnreadable)

	off := menuPreviewRig(t, func(*http.Request, string, *menu.Menu) ([]byte, string, error) { return nil, "", ErrMenuPreviewOff })
	pseudoDefault(t, off)
	same(reply(off, form), http.StatusServiceUnavailable, msgMenusRenderingOff)
	broken := menuPreviewRig(t, func(*http.Request, string, *menu.Menu) ([]byte, string, error) { return nil, "", errBoom })
	pseudoDefault(t, broken)
	same(reply(broken, form), http.StatusInternalServerError, msgMenusPreviewFail)
	none := menuPreviewRig(t, nil)
	pseudoDefault(t, none)
	same(reply(none, form), http.StatusServiceUnavailable, msgMenusPreviewUnavailable)

	// the pickers
	nopick := newRig(t, func(d *Deps) { d.Growth.Menus = newFakeMenus() })
	pseudoDefault(t, nopick)
	same(nopick.do("GET", "/admin/pick/entities?q=a", "owner-token", nil, nil), http.StatusServiceUnavailable, msgMenusPickUnavailable)
	failing := newRig(t, func(d *Deps) { d.Growth.Menus = newFakeMenus(); d.Growth.Pickers = failingPickers{} })
	pseudoDefault(t, failing)
	same(failing.do("GET", "/admin/pick/terms?q=a", "owner-token", nil, nil), http.StatusInternalServerError, msgTranslationsSearchFail)
}
