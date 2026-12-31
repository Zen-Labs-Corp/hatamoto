package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/render"
)

const (
	maxMenuItems = 200
	maxMenuDepth = 5
	// The menu and menu_items columns: name and label varchar(100), url varchar(500).
	maxNameLen  = 100
	maxLabelLen = 100
	maxURLLen   = 500
)

// Admin text of the menu list, the create form and the menu editor.
var (
	msgMenusTypeEntity         = i18n.AM("admin.menus.type_entity", "A page or post")
	msgMenusTypeCustom         = i18n.AM("admin.menus.type_custom", "A custom address")
	msgMenusTypeArchive        = i18n.AM("admin.menus.type_archive", "A category or tag archive")
	msgMenusNoLink             = i18n.AM("admin.menus.no_link", "No link")
	msgMenusGroupSite          = i18n.AM("admin.menus.group_site", "Site")
	msgMenusGroupUnused        = i18n.AM("admin.menus.group_unused", "Not used by the active theme")
	msgMenusGroupTheme         = i18n.AM("admin.menus.group_theme", "Theme")
	msgMenusNoLocation         = i18n.AM("admin.menus.no_location", "No location")
	msgMenusLocationHeader     = i18n.AM("admin.menus.location_header", "Header")
	msgMenusLocationFooter     = i18n.AM("admin.menus.location_footer", "Footer")
	msgMenusLocationSidebar    = i18n.AM("admin.menus.location_sidebar", "Sidebar")
	msgMenusLocationNone       = i18n.AM("admin.menus.location_none", "None")
	msgMenusLocationUnused     = i18n.AM("admin.menus.location_unused", "{key} - not used by theme")
	msgMenusUnavailable        = i18n.AM("admin.menus.unavailable", "Menus is not available on this server.")
	msgMenusLoadAllFail        = i18n.AM("admin.menus.load_all_fail", "The menus could not be loaded.")
	msgMenusTitle              = i18n.AM("admin.menus.title", "Menus")
	msgMenusLocation           = i18n.AM("admin.menus.location", "Location")
	msgMenusColIdentifier      = i18n.AM("admin.menus.col_identifier", "Identifier")
	msgMenusEmptyTitle         = i18n.AM("admin.menus.empty_title", "No menus yet")
	msgMenusEmptyBody          = i18n.AM("admin.menus.empty_body", "Create a menu, then choose where it appears.")
	msgMenusDeleteMenu         = i18n.AM("admin.menus.delete_menu", "Delete menu")
	msgMenusDeleteRowConfirm   = i18n.AM("admin.menus.delete_row_confirm", "The menu {name} and its items are removed. Pages that show it lose the navigation.")
	msgMenusNameRequired       = i18n.AM("admin.menus.name_required", "Give the menu a name.")
	msgMenusNameTooLongCreate  = i18n.AM("admin.menus.name_too_long_create", "Use up to 100 characters.")
	msgMenusLocationInvalid    = i18n.AM("admin.menus.location_invalid", "Choose one of the listed locations.")
	msgMenusNameTaken          = i18n.AM("admin.menus.name_taken", "A menu with that name already exists. Choose another name.")
	msgMenusCreateFail         = i18n.AM("admin.menus.create_fail", "The menu could not be created. Try again.")
	msgMenusCreated            = i18n.AM("admin.menus.created", "Menu created.")
	msgMenusNewMenu            = i18n.AM("admin.menus.new_menu", "New menu")
	msgMenusLoadFail           = i18n.AM("admin.menus.load_fail", "The menu could not be loaded.")
	msgMenusNotFound           = i18n.AM("admin.menus.not_found", "Menu not found")
	msgMenusNotFoundBody       = i18n.AM("admin.menus.not_found_body", "That menu does not exist.")
	msgMenusBackMenus          = i18n.AM("admin.menus.back_menus", "Back to menus")
	msgMenusDeleteTitle        = i18n.AM("admin.menus.delete_title", "Delete the menu {name}?")
	msgMenusDeleteBody         = i18n.AM("admin.menus.delete_body", "The menu and its items are removed. Pages that show it lose the navigation.")
	msgMenusDeleteFail         = i18n.AM("admin.menus.delete_fail", "The menu could not be deleted.")
	msgMenusDeleted            = i18n.AM("admin.menus.deleted", "Menu deleted.")
	msgMenusPickUnavailable    = i18n.AM("admin.menus.pick_unavailable", "not available")
	msgMenusNoLinkWarning      = i18n.AM("admin.menus.no_link_warning", "This item has no link, so it shows as plain text.")
	msgMenusKindLink           = i18n.AM("admin.menus.kind_link", "Link")
	msgMenusKindEntity         = i18n.AM("admin.menus.kind_entity", "Page or post")
	msgMenusKindArchive        = i18n.AM("admin.menus.kind_archive", "Archive")
	msgMenusShortcuts          = i18n.AM("admin.menus.shortcuts", "Keyboard shortcuts")
	msgMenusItemN              = i18n.AM("admin.menus.item_n", "Item {n}")
	msgMenusEditTitle          = i18n.AM("admin.menus.edit_title", "Edit menu: {name}")
	msgMenusNoteAdded          = i18n.AM("admin.menus.note_added", "Item added. It is not saved yet.")
	msgMenusNoteLinkUpdated    = i18n.AM("admin.menus.note_link_updated", "Link fields updated. It is not saved yet.")
	msgMenusNoteRemoved        = i18n.AM("admin.menus.note_removed", "Item removed with its sub-items. It is not saved yet.")
	msgMenusNoteDuplicated     = i18n.AM("admin.menus.note_duplicated", "Item duplicated. It is not saved yet.")
	msgMenusNoteCannotIndent   = i18n.AM("admin.menus.note_cannot_indent", "This item cannot be indented: it needs an item above it to go under.")
	msgMenusNoteIndented       = i18n.AM("admin.menus.note_indented", "Item indented. It is not saved yet.")
	msgMenusNoteAtTop          = i18n.AM("admin.menus.note_at_top", "This item is already at the top level.")
	msgMenusNoteMovedOut       = i18n.AM("admin.menus.note_moved_out", "Item moved out. It is not saved yet.")
	msgMenusNoteFirst          = i18n.AM("admin.menus.note_first", "This item is already first.")
	msgMenusNoteMovedUp        = i18n.AM("admin.menus.note_moved_up", "Item moved up. It is not saved yet.")
	msgMenusNoteLast           = i18n.AM("admin.menus.note_last", "This item is already last.")
	msgMenusNoteMovedDown      = i18n.AM("admin.menus.note_moved_down", "Item moved down. It is not saved yet.")
	msgMenusNoteChooseTarget   = i18n.AM("admin.menus.note_choose_target", "Choose where to move this item, then use Move to again.")
	msgMenusNoteUnderSelf      = i18n.AM("admin.menus.note_under_self", "An item cannot move under itself.")
	msgMenusNoteTooDeep        = i18n.AM("admin.menus.note_too_deep", "This item has too many levels under it to move there.")
	msgMenusNoteMoved          = i18n.AM("admin.menus.note_moved", "Item moved. It is not saved yet.")
	msgMenusLimit              = i18n.AM("admin.menus.limit", "A menu holds at most 200 items.")
	msgMenusTooManyItems       = i18n.AM("admin.menus.too_many_items", "A menu holds at most 200 items")
	msgMenusTooLong            = i18n.AM("admin.menus.too_long", "Use at most 100 characters")
	msgMenusItemsAttention     = i18n.AM("admin.menus.items_attention", "Some items need attention.")
	msgMenusEntityMissing      = i18n.AM("admin.menus.entity_missing", "One of the linked pages no longer exists. Choose it again.")
	msgMenusDeletedBody        = i18n.AM("admin.menus.deleted_body", "That menu was deleted.")
	msgMenusSaveFail           = i18n.AM("admin.menus.save_fail", "The menu could not be saved. Your changes are still here; try again.")
	msgMenusSaved              = i18n.AM("admin.menus.saved", "Menu saved.")
	msgMenusLabelRequired      = i18n.AM("admin.menus.label_required", "Enter a label")
	msgMenusEntityRequired     = i18n.AM("admin.menus.entity_required", "Choose the page or post this item links to")
	msgMenusTermRequired       = i18n.AM("admin.menus.term_required", "Choose a category or tag")
	msgMenusURLInvalid         = i18n.AM("admin.menus.url_invalid", "Enter a path like /about or an address like https://example.com")
	msgMenusUntitled           = i18n.AM("admin.menus.untitled", "Untitled item")
	msgMenusPreviewUnavailable = i18n.AM("admin.menus.preview_unavailable", "Menu preview is not available.")
	msgMenusRenderingOff       = i18n.AM("admin.menus.rendering_off", "Page rendering is off.")
	msgMenusPreviewFail        = i18n.AM("admin.menus.preview_fail", "The preview could not be rendered.")
)

// menuTypes are the kinds of target a menu item can have, as the form names
// them (Label holds the catalog id; typeOptions reads it). They map to menu link types: entity -> entity; custom -> external for
// an absolute address and custom for a path; archive -> archive (a term's
// archive page, stored as its path). An item may have no target yet: it is
// stored as the type chosen and shown with a warning. The form also knows the
// type none (plain text).
var menuTypes = []ui.Option{
	{Value: "entity", Label: msgMenusTypeEntity},
	{Value: "custom", Label: msgMenusTypeCustom},
	{Value: "archive", Label: msgMenusTypeArchive},
}

// menuItemErrKeys are the per-item field errors in the order the summary lists them.
var menuItemErrKeys = []string{"label", "entity", "url", "term", "class", "style", "color", "badge", "icon", "show", "id", "title", "aria", "rel"}

// menuRow is one item as the editor shows it: the tree flattened in reading
// order, with Depth giving the nesting.
type menuRow struct {
	N                int
	Label, Type      string
	Entity, EntityLb string
	EntityQ, TermQ   string // text typed in an unconfirmed search box (no JavaScript)
	URL              string
	Term, TermLb     string
	Depth            int
	NewTab           bool
	Subtree          bool // has sub-items (Remove takes them along)
	TypeIcon, Target string
	NoIndent         bool // already the deepest level allowed, or nothing above to nest under
	NoOutdent        bool
	Types            []ui.Option
	Err              map[string]string
	// Warn is set (not Err) when the item has no link: it saves and renders as text.
	Warn string
	// Class holds the item's own CSS classes. Style, Color and Icon are preset
	// ids of the active theme, Badge a badge preset id, Show is
	// all, desktop or mobile. HTMLID, Title and Aria are the id, title and
	// aria-label attributes, Rel the link relations.
	Class, Style, Color, Badge, Icon, Show string
	HTMLID, Title, Aria                    string
	Rel                                    []string
}

type menuForm struct {
	ID, Name, Location string
	New                bool
	Items              []menuRow
	// Blank is the row the editor script copies when it adds an item without a
	// round trip (the page keeps it in a template, never in the visible form).
	Blank menuRow
	// StyleItems and ColorItems are the theme's styles and colours as the items
	// of the inspector's tile and swatch pickers; empty when the theme has none.
	StyleItems, ColorItems []map[string]any
	Locations              []ui.Option
	// Actions are the header buttons: the shortcuts trigger, shown once the editor script runs.
	Actions  []ui.Button
	Errors   map[string]string
	Summary  []ui.FieldError
	AddType  string
	AddTypes []ui.Option
	Notice   string // structural edit applied but not saved yet
	// NoticeKind is "warning" when the edit was refused (the rows did not
	// change) and "info" otherwise.
	NoticeKind string
	// Decl is what the active theme declares for menu items; zero when it
	// declares nothing, so the editor offers only classes and advanced fields.
	Decl render.MenuDecl
	// MaxDepth and MaxItems are the limits the editor enforces; the page
	// hands them to the script so they are defined once.
	MaxDepth, MaxItems int
}

func (a *Admin) mountMenus(authed *httpx.Group) {
	authed.HandleFunc("GET /theme/menus", a.handleMenus)
	authed.HandleFunc("GET /theme/menus/new", a.handleMenuNew)
	authed.HandleFunc("POST /theme/menus", a.handleMenuCreate)
	authed.HandleFunc("GET /theme/menus/{id}", a.handleMenuEdit)
	authed.HandleFunc("POST /theme/menus/preview", a.handleMenuPreview)
	authed.HandleFunc("POST /theme/menus/{id}", a.handleMenuSave)
	authed.HandleFunc("GET /theme/menus/{id}/delete", a.handleMenuDeleteForm)
	authed.HandleFunc("POST /theme/menus/{id}/delete", a.handleMenuDelete)
	authed.HandleFunc("GET /pick/entities", a.handlePickEntities)
	authed.HandleFunc("GET /pick/terms", a.handlePickTerms)
	authed.HandleFunc("GET /pick/fact-fields", a.handlePickFactFields)
}

// themeLocations is the active theme's title and the locations it declares.
func (a *Admin) themeLocations() (string, []menu.DeclLocation) {
	if a.deps.Content.MenuLocations == nil {
		return "", nil
	}
	return a.deps.Content.MenuLocations()
}

// locationOptions is the Location picker: "No location", the core locations
// under Site (a theme that declares header only supplies the list title), the
// theme's own locations under its title, and the selected location under
// "Not used by the active theme" when it is neither.
func (a *Admin) locationOptions(l i18n.Localizer, selected string) []ui.Option {
	title, decls := a.themeLocations()
	if title == "" {
		title = l.T(msgMenusGroupTheme)
	}
	site := l.T(msgMenusGroupSite)
	out := []ui.Option{
		{Value: "", Label: l.T(msgMenusNoLocation), Selected: selected == ""},
		{Value: menu.LocationHeader, Label: l.T(msgMenusLocationHeader), Selected: selected == menu.LocationHeader, Group: site},
		{Value: menu.LocationFooter, Label: l.T(msgMenusLocationFooter), Selected: selected == menu.LocationFooter, Group: site},
		{Value: menu.LocationSidebar, Label: l.T(msgMenusLocationSidebar), Selected: selected == menu.LocationSidebar, Group: site},
	}
	for _, d := range decls {
		if !menu.IsCoreLocation(d.Name) {
			out = append(out, ui.Option{Value: d.Name, Label: d.Title, Selected: selected == d.Name, Group: title})
		}
	}
	if selected != "" && !menu.IsCoreLocation(selected) && !declares(decls, selected) {
		out = append(out, ui.Option{Value: selected, Label: selected, Selected: true, Group: l.T(msgMenusGroupUnused)})
	}
	return out
}

func existingLocation(m *menu.Menu) string {
	if m.Location == nil {
		return ""
	}
	return *m.Location
}

func declares(decls []menu.DeclLocation, loc string) bool {
	return slices.ContainsFunc(decls, func(d menu.DeclLocation) bool { return d.Name == loc })
}

// locationAllowed reports whether a menu may be saved at loc: none, a core
// location, one the theme declares, or the one it already holds (a location the
// theme stopped declaring stays put until the owner moves it).
func (a *Admin) locationAllowed(loc, current string) bool {
	if !menu.ValidLocation(loc) {
		return false
	}
	if loc == "" || menu.IsCoreLocation(loc) || loc == current {
		return true
	}
	_, decls := a.themeLocations()
	return declares(decls, loc)
}

// typeOptions lists the types, "No link" last, with selected marked.
func typeOptions(l i18n.Localizer, selected string) []ui.Option {
	out := make([]ui.Option, len(menuTypes), len(menuTypes)+1)
	for i, o := range menuTypes {
		o.Label = l.T(o.Label)
		o.Selected = o.Value == selected
		out[i] = o
	}
	return append(out, ui.Option{Value: menu.LinkTypeNone, Label: l.T(msgMenusNoLink), Selected: selected == menu.LinkTypeNone})
}

// locationLabel is the list badge: the declared title, else the capitalised
// key, and for a non-core location the theme does not declare "<key> - not used
// by theme".
func locationLabel(l i18n.Localizer, loc *string, decls []menu.DeclLocation) string {
	if loc == nil || *loc == "" {
		return l.T(msgMenusLocationNone)
	}
	for _, d := range decls {
		if d.Name == *loc {
			return d.Title
		}
	}
	if !menu.IsCoreLocation(*loc) {
		return l.T(msgMenusLocationUnused, i18n.A("key", *loc))
	}
	return coreLocationLabel(l, *loc)
}

// coreLocationLabel is the name of a core location (header, footer, sidebar).
func coreLocationLabel(l i18n.Localizer, key string) string {
	switch key {
	case menu.LocationHeader:
		return l.T(msgMenusLocationHeader)
	case menu.LocationFooter:
		return l.T(msgMenusLocationFooter)
	case menu.LocationSidebar:
		return l.T(msgMenusLocationSidebar)
	}
	return strings.ToUpper(key[:1]) + key[1:]
}

func (a *Admin) handleMenus(w http.ResponseWriter, r *http.Request) {
	if a.deps.Growth.Menus == nil {
		a.unavailableT(w, r, msgMenusUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	menus, err := a.deps.Growth.Menus.ListMenus(r.Context())
	if err != nil {
		a.logger().Error("list menus failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgMenusLoadAllFail)
		return
	}
	created := createdID(r)
	marks := a.branchMarks(r.Context(), changeset.KindMenu)
	t := ui.Table{
		ID: "menus", CreatedID: created, Caption: l.T(msgMenusTitle), BaseURL: a.adminPath + "/theme/menus", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgCommonName)}, {Key: "location", Label: l.T(msgMenusLocation)}, {Key: "slug", Label: l.T(msgMenusColIdentifier)}},
		Empty:   ui.Empty{Icon: "menu", Title: l.T(msgMenusEmptyTitle), Body: l.T(msgMenusEmptyBody)},
	}
	_, decls := a.themeLocations()
	for _, m := range menus {
		id := m.ID.String()
		kind := "neutral"
		if m.Location != nil && *m.Location != "" {
			kind = "info"
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: m.Name, Cells: []ui.Cell{
			{Text: m.Name, Link: a.adminPath + "/theme/menus/" + id},
			{Badge: &ui.Badge{Label: locationLabel(l, m.Location, decls), Kind: kind}},
			{Text: m.Slug, Mono: true},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/theme/menus/" + id},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/theme/menus/" + id + "/delete", Post: a.adminPath + "/theme/menus/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgMenusDeleteMenu),
				Confirm: l.T(msgMenusDeleteRowConfirm, i18n.A("name", m.Name))},
		}})
	}
	t.Rows = pinFirst(t.Rows, created)
	a.markTable(r, &t, marks)
	v := a.newViewT(w, r, msgMenusTitle)
	v.Data = struct {
		Table     ui.Table
		Locations []ui.Option
		Errors    map[string]string
		Name      string
	}{Table: t, Locations: a.locationOptions(l, "")}
	a.Render(w, r, http.StatusOK, "menus/list", v)
}

func (a *Admin) handleMenuCreate(w http.ResponseWriter, r *http.Request) {
	if a.deps.Growth.Menus == nil {
		a.unavailableT(w, r, msgMenusUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	name, loc := strings.TrimSpace(r.PostFormValue("name")), r.PostFormValue("location")
	f := menuForm{Name: name, Location: loc, New: true, Errors: map[string]string{}}
	switch {
	case name == "":
		f.Errors["name"] = l.T(msgMenusNameRequired)
	case utf8.RuneCountInString(name) > maxNameLen:
		f.Errors["name"] = l.T(msgMenusNameTooLongCreate)
	}
	if !a.locationAllowed(loc, "") {
		f.Errors["location"] = l.T(msgMenusLocationInvalid)
	}
	if len(f.Errors) > 0 {
		a.renderMenuNew(w, r, f)
		return
	}
	in := &menu.CreateMenuInput{Name: name, TakeLocation: true}
	if loc != "" {
		in.Location = &loc
	}
	m, err := a.deps.Growth.Menus.CreateMenu(r.Context(), in)
	switch {
	case a.branchRefused(w, r, err):
		return
	case errors.Is(err, menu.ErrSlugAlreadyExists):
		f.Errors["name"] = l.T(msgMenusNameTaken)
		a.renderMenuNew(w, r, f)
		return
	case err != nil:
		a.logger().Error("create menu failed", "err", err)
		f.Errors["name"] = l.T(msgMenusCreateFail)
		a.renderMenuNew(w, r, f)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditMenuCreated, m.ID.String(), menuAuditDetail(name, loc, -1))
	a.SetFlash(w, r, "success", l.T(msgMenusCreated))
	Redirect(w, r, createdRedirect(a.adminPath+"/theme/menus", m.ID.String()))
}

func (a *Admin) handleMenuNew(w http.ResponseWriter, r *http.Request) {
	if a.deps.Growth.Menus == nil {
		a.unavailableT(w, r, msgMenusUnavailable)
		return
	}
	a.renderMenuNew(w, r, menuForm{New: true})
}

// renderMenuNew shows the no-JS create page; with errors it is a 422 that keeps what was typed.
func (a *Admin) renderMenuNew(w http.ResponseWriter, r *http.Request, f menuForm) {
	l := a.requestLocalizer(r)
	f.Locations = a.locationOptions(l, f.Location)
	status := http.StatusOK
	if len(f.Errors) > 0 {
		status = http.StatusUnprocessableEntity
		labels := map[string]string{"name": msgCommonName, "location": msgMenusLocation}
		for _, k := range []string{"name", "location"} {
			if m := f.Errors[k]; m != "" {
				id := "menu-" + k
				f.Summary = append(f.Summary, ui.FieldError{ID: id, Label: l.T(labels[k]), Message: m})
			}
		}
	}
	v := a.newViewT(w, r, msgMenusNewMenu)
	v.Crumbs = a.areaCrumbs("menus", Crumb{Label: v.T(msgMenusNewMenu)}) // the same trail for /new and the 422 re-render
	v.Data = f
	a.Render(w, r, status, "menus/new", v)
}

// flattenMenu lists the item tree in reading order with depths.
func flattenMenu(l i18n.Localizer, items []*menu.MenuItem, depth int, out *[]menuRow) {
	for _, it := range items {
		row := menuRow{Label: it.Label, Depth: depth, NewTab: it.OpenInNewTab, Subtree: len(it.Children) > 0}
		a := it.Attrs
		row.Style, row.Color, row.Badge, row.Icon, row.Show = a.Style, a.Color, a.Badge, a.Icon, a.ShowOn
		row.HTMLID, row.Title, row.Aria, row.Rel = a.ID, a.Title, a.AriaLabel, a.Rel
		if it.CSSClasses != nil {
			row.Class = *it.CSSClasses
		}
		switch {
		case it.LinkType == menu.LinkTypeNone:
			row.Type = menu.LinkTypeNone
		case it.LinkType == menu.LinkTypeEntity:
			row.Type = "entity"
			if it.EntityID != nil {
				row.Entity = it.EntityID.String()
			}
			if it.EntityName != nil {
				row.EntityLb = *it.EntityName
			}
		case it.LinkType == menu.LinkTypeArchive:
			row.Type = "archive"
			if it.URL != nil {
				row.Term, row.TermLb = *it.URL, *it.URL
			}
		default:
			row.Type = "custom"
			if it.URL != nil {
				row.URL = *it.URL
			}
		}
		row.Warn = menuRowWarning(l, row)
		*out = append(*out, row)
		flattenMenu(l, it.Children, depth+1, out)
	}
}

func (a *Admin) loadMenu(w http.ResponseWriter, r *http.Request) (*menu.Menu, bool) {
	if a.deps.Growth.Menus == nil {
		a.unavailableT(w, r, msgMenusUnavailable)
		return nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		var m *menu.Menu
		if m, err = a.deps.Growth.Menus.GetMenuWithItems(r.Context(), id); err == nil {
			return m, true
		}
		if !errors.Is(err, menu.ErrMenuNotFound) {
			a.logger().Error("load menu failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgMenusLoadFail)
			return nil, false
		}
	}
	a.errorBackT(w, r, http.StatusNotFound, msgMenusNotFound, msgMenusNotFoundBody, a.adminPath+"/theme/menus", msgMenusBackMenus)
	return nil, false
}

// menuRowWarning is the warning of a row that has no target to link to; none
// for a No-link row, which is plain text on purpose.
func menuRowWarning(l i18n.Localizer, r menuRow) string {
	switch {
	case r.Type == menu.LinkTypeNone:
		return ""
	case r.Type == "entity" && r.Entity == "", r.Type == "archive" && r.Term == "", r.Type == "custom" && r.URL == "":
		return l.T(msgMenusNoLinkWarning)
	}
	return ""
}

// menuTarget is the row's type icon and a short summary of where it links, as
// "Page or post · About us". The name is left out when it repeats the item's own title.
func menuTarget(l i18n.Localizer, r menuRow) (icon, target string) {
	icon, kind, name := "link", l.T(msgMenusKindLink), r.URL
	switch r.Type {
	case menu.LinkTypeNone:
		return "minus", l.T(msgMenusNoLink)
	case "entity":
		icon, kind, name = "file-text", l.T(msgMenusKindEntity), r.EntityLb
	case "archive":
		icon, kind, name = "tag", l.T(msgMenusKindArchive), r.TermLb
	}
	if name == "" || name == r.Label {
		return icon, kind
	}
	return icon, kind + " · " + name
}

func (a *Admin) handleMenuEdit(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMenu(w, r)
	if !ok {
		return
	}
	f := menuForm{ID: m.ID.String(), Name: m.Name}
	if m.Location != nil {
		f.Location = *m.Location
	}
	flattenMenu(a.requestLocalizer(r), m.Items, 0, &f.Items)
	a.renderMenuForm(w, r, http.StatusOK, f)
}

// pickerItems lists a theme's presets for a tile or swatch picker, led by the
// "Default" choice that stores nothing, unless the theme declares a Default of
// its own: that one stands in for it (and marks itself as the one an empty value
// shows). A theme with no presets gets no picker.
func pickerItems(l i18n.Localizer, list []render.MenuPreset) []map[string]any {
	if len(list) == 0 {
		return nil
	}
	var out []map[string]any
	own := false
	for _, p := range list {
		own = own || strings.EqualFold(p.Label, "Default")
	}
	if !own {
		out = append(out, map[string]any{"Label": l.T(msgCommonDefault), "Value": ""})
	}
	for _, p := range list {
		it := map[string]any{"Label": p.Label, "Value": p.ID, "Swatch": p.Swatch}
		if strings.EqualFold(p.Label, "Default") {
			it["Attrs"] = map[string]string{"data-hm-empty": ""}
		}
		out = append(out, it)
	}
	return out
}

func (a *Admin) renderMenuForm(w http.ResponseWriter, r *http.Request, status int, f menuForm) {
	l := a.requestLocalizer(r)
	f.Locations = a.locationOptions(l, f.Location)
	f.AddTypes = typeOptions(l, f.AddType)
	f.MaxDepth, f.MaxItems = maxMenuDepth, maxMenuItems
	if a.deps.Content.MenuTheme != nil {
		f.Decl = a.deps.Content.MenuTheme()
	}
	for i := range f.Items {
		f.Items[i].N = i
		if len(f.Items[i].Err) == 0 {
			f.Items[i].Warn = menuRowWarning(l, f.Items[i])
		}
		f.Items[i].Types = typeOptions(l, f.Items[i].Type)
		f.Items[i].Subtree = i+1 < len(f.Items) && f.Items[i+1].Depth > f.Items[i].Depth
		f.Items[i].TypeIcon, f.Items[i].Target = menuTarget(l, f.Items[i])
		f.Items[i].NoOutdent = f.Items[i].Depth == 0
		f.Items[i].NoIndent = i == 0 || f.Items[i].Depth > f.Items[i-1].Depth || f.Items[i].Depth >= maxMenuDepth
	}
	// N is past the last row a menu can hold, so the ids in the copy are unique on the page;
	// the script renumbers the copy when it is added.
	f.Blank = menuRow{N: maxMenuItems, Type: "entity", NoIndent: true, NoOutdent: true}
	f.Blank.Types = typeOptions(l, f.Blank.Type)
	f.Blank.TypeIcon, f.Blank.Target = menuTarget(l, f.Blank)
	f.StyleItems = pickerItems(l, f.Decl.Styles)
	f.ColorItems = pickerItems(l, f.Decl.Colors)
	f.Actions = []ui.Button{{Label: l.T(msgMenusShortcuts), Icon: "help", Attrs: map[string]string{"data-hm-open": "menu-shortcuts", "data-hm-editor-only": "", "hidden": ""}}}
	if b := a.historyButton(r.Context(), "menus", f.ID); b != nil && !f.New {
		f.Actions = append(f.Actions, *b)
	}
	f.Summary = nil
	if m := f.Errors["name"]; m != "" {
		f.Summary = append(f.Summary, ui.FieldError{ID: "name", Label: l.T(msgCommonName), Message: m})
	}
	if m := f.Errors["location"]; m != "" {
		f.Summary = append(f.Summary, ui.FieldError{ID: "location", Label: l.T(msgMenusLocation), Message: m})
	}
	for _, it := range f.Items {
		if len(it.Err) == 0 {
			continue
		}
		label := l.T(msgMenusItemN, i18n.A("n", strconv.Itoa(it.N+1)))
		for _, k := range menuItemErrKeys {
			if m := it.Err[k]; m != "" {
				f.Summary = append(f.Summary, ui.FieldError{ID: "i-" + strconv.Itoa(it.N) + "-" + k, Label: label, Message: m})
			}
		}
	}
	v := a.newViewT(w, r, msgMenusEditTitle, i18n.A("name", f.Name))
	v.Crumbs = a.areaCrumbs("menus", Crumb{Label: f.Name})
	v.Data = f
	a.Render(w, r, status, "menus/edit", v)
}

// parseMenuItems reads the submitted rows (i.N.field), ordered by N.
func parseMenuItems(form url.Values) []menuRow {
	seen := map[int]bool{}
	for k := range form {
		if rest, ok := strings.CutPrefix(k, "i."); ok {
			if n, _, ok := strings.Cut(rest, "."); ok {
				if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < 10000 {
					seen[i] = true
				}
			}
		}
	}
	ns := make([]int, 0, len(seen))
	for n := range seen {
		ns = append(ns, n)
	}
	sort.Ints(ns)
	rows := make([]menuRow, 0, len(ns))
	for _, n := range ns {
		p := "i." + strconv.Itoa(n) + "."
		g := func(k string) string { return strings.TrimSpace(form.Get(p + k)) }
		d, _ := strconv.Atoi(g("depth"))
		typ := g("type")
		if typ != "custom" && typ != "archive" && typ != menu.LinkTypeNone {
			typ = "entity"
		}
		rows = append(rows, menuRow{
			Label: g("label"), Type: typ, Entity: g("entity"), EntityLb: g("entity_prev"), URL: g("url"),
			Term: g("term"), TermLb: g("term_prev"), EntityQ: g("entity_q"), TermQ: g("term_q"), Depth: d, NewTab: g("newtab") != "",
			Class: g("class"), Style: g("style"), Color: g("color"), Badge: g("badge"), Icon: g("icon"), Show: g("show"),
			HTMLID: g("id"), Title: g("title"), Aria: g("aria"), Rel: splitRel(form[p+"rel"]),
		})
	}
	normaliseDepths(rows)
	return rows
}

// splitRel reads the rel values of a row: one field per relation (switches) or
// one comma or space separated field. Duplicates are dropped.
func splitRel(vals []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range vals {
		for _, r := range strings.FieldsFunc(strings.ToLower(v), func(c rune) bool { return c == ',' || c == ' ' }) {
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

// normaliseDepths keeps the tree valid: the first item is top level and an item
// is at most one level below the one before it.
func normaliseDepths(rows []menuRow) {
	prev := -1
	for i := range rows {
		d := rows[i].Depth
		if d < 0 {
			d = 0
		}
		if d > prev+1 {
			d = prev + 1
		}
		if d > maxMenuDepth {
			d = maxMenuDepth
		}
		rows[i].Depth, prev = d, d
	}
}

// blockEnd is the index after row i and its sub-items.
func blockEnd(rows []menuRow, i int) int {
	j := i + 1
	for j < len(rows) && rows[j].Depth > rows[i].Depth {
		j++
	}
	return j
}

// applyMenuOp performs one structural edit named "<op>.<index>" (or "add").
// target is the chosen destination of "moveto": the index of a top-level row, or "top".
func applyMenuOp(l i18n.Localizer, rows []menuRow, op, addType, target string) ([]menuRow, string) {
	if op == "add" {
		if len(rows) >= maxMenuItems {
			return rows, l.T(msgMenusLimit)
		}
		if addType != "custom" && addType != "archive" && addType != menu.LinkTypeNone {
			addType = "entity"
		}
		row := menuRow{Type: addType}
		row.Warn = menuRowWarning(l, row)
		return append(rows, row), l.T(msgMenusNoteAdded)
	}
	if op == "refresh" {
		return rows, l.T(msgMenusNoteLinkUpdated)
	}
	name, idx, ok := strings.Cut(op, ".")
	i, err := strconv.Atoi(idx)
	if !ok || err != nil || i < 0 || i >= len(rows) {
		return rows, ""
	}
	end := blockEnd(rows, i)
	d := rows[i].Depth
	switch name {
	case "remove":
		// The item goes with everything under it.
		return append(rows[:i:i], rows[end:]...), l.T(msgMenusNoteRemoved)
	case "dup":
		if len(rows)+end-i > maxMenuItems {
			return rows, l.T(msgMenusLimit)
		}
		out := make([]menuRow, 0, len(rows)+end-i)
		out = append(out, rows[:end]...)
		for _, r := range rows[i:end] {
			r.Err, r.HTMLID = nil, "" // an id is unique on the page
			out = append(out, r)
		}
		return append(out, rows[end:]...), l.T(msgMenusNoteDuplicated)
	case "moveto":
		return moveMenuBlock(l, rows, i, end, target)
	case "indent":
		if i == 0 || d > rows[i-1].Depth || d >= maxMenuDepth {
			return rows, l.T(msgMenusNoteCannotIndent)
		}
		for k := i; k < end; k++ {
			rows[k].Depth++
		}
		return rows, l.T(msgMenusNoteIndented)
	case "outdent":
		if d == 0 {
			return rows, l.T(msgMenusNoteAtTop)
		}
		// The item and its sub-items go right after the parent's group; the
		// siblings that followed it stay under the parent.
		p := i - 1
		for rows[p].Depth >= d {
			p--
		}
		pend := blockEnd(rows, p)
		out := make([]menuRow, 0, len(rows))
		out = append(out, rows[:i]...)
		out = append(out, rows[end:pend]...)
		for _, r := range rows[i:end] {
			r.Depth--
			out = append(out, r)
		}
		return append(out, rows[pend:]...), l.T(msgMenusNoteMovedOut)
	case "up":
		start := -1
		for k := i - 1; k >= 0; k-- {
			if rows[k].Depth < d {
				break
			}
			if rows[k].Depth == d {
				start = k
				break
			}
		}
		if start < 0 {
			return rows, l.T(msgMenusNoteFirst)
		}
		return swapBlocks(rows, start, i, end), l.T(msgMenusNoteMovedUp)
	case "down":
		if end >= len(rows) || rows[end].Depth != d {
			return rows, l.T(msgMenusNoteLast)
		}
		return swapBlocks(rows, i, end, blockEnd(rows, end)), l.T(msgMenusNoteMovedDown)
	}
	return rows, ""
}

// moveMenuBlock moves rows[i:end] (an item and its sub-items) to the end of the
// group of the top-level row named by target, or to the end of the top level
// for "top".
func moveMenuBlock(l i18n.Localizer, rows []menuRow, i, end int, target string) ([]menuRow, string) {
	t := -1
	if target != "top" {
		n, err := strconv.Atoi(target)
		if err != nil || n < 0 || n >= len(rows) || rows[n].Depth != 0 {
			return rows, l.T(msgMenusNoteChooseTarget)
		}
		if n >= i && n < end {
			return rows, l.T(msgMenusNoteUnderSelf)
		}
		t = n
	}
	newDepth := 0
	if t >= 0 {
		newDepth = 1
	}
	delta := newDepth - rows[i].Depth
	for _, r := range rows[i:end] {
		if r.Depth+delta > maxMenuDepth {
			return rows, l.T(msgMenusNoteTooDeep)
		}
	}
	rest := make([]menuRow, 0, len(rows))
	rest = append(rest, rows[:i]...)
	rest = append(rest, rows[end:]...)
	at := len(rest)
	if t >= 0 {
		if t > i {
			t -= end - i
		}
		at = blockEnd(rest, t)
	}
	out := make([]menuRow, 0, len(rows))
	out = append(out, rest[:at]...)
	for _, r := range rows[i:end] {
		r.Depth += delta
		out = append(out, r)
	}
	return append(out, rest[at:]...), l.T(msgMenusNoteMoved)
}

// swapBlocks exchanges rows[a:b] and rows[b:c].
func swapBlocks(rows []menuRow, a, b, c int) []menuRow {
	out := make([]menuRow, 0, len(rows))
	out = append(out, rows[:a]...)
	out = append(out, rows[b:c]...)
	out = append(out, rows[a:b]...)
	return append(out, rows[c:]...)
}

// menuAuditDetail is the audit detail of a menu write; items < 0 leaves the
// count out and an empty location is not recorded.
func menuAuditDetail(name, location string, items int) map[string]any {
	d := map[string]any{"name": name}
	if location != "" {
		d["location"] = location
	}
	if items >= 0 {
		d["items"] = items
	}
	return d
}

func (a *Admin) handleMenuSave(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMenu(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if err := r.ParseForm(); err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgSEOBuilderBadRequest, msgBuilderFormUnreadable)
		return
	}
	f := menuForm{ID: m.ID.String(), Name: strings.TrimSpace(r.PostFormValue("name")), Location: r.PostFormValue("location"),
		Items: parseMenuItems(r.PostForm), Errors: map[string]string{}, AddType: r.PostFormValue("add_type")}
	if op := r.PostFormValue("_op"); op != "" && op != "save" {
		before := slices.Clone(f.Items)
		f.Items, f.Notice = applyMenuOp(l, f.Items, op, f.AddType, r.PostFormValue("moveto_target"))
		f.NoticeKind = menuNoticeKind(op, f.Notice, before, f.Items)
		normaliseDepths(f.Items)
		f.Errors = nil
		a.renderMenuForm(w, r, http.StatusOK, f)
		return
	}
	if f.Name == "" {
		f.Errors["name"] = l.T(msgEntitiesNameEmpty)
	} else if utf8.RuneCountInString(f.Name) > maxNameLen {
		f.Errors["name"] = l.T(msgMenusTooLong)
	}
	if !a.locationAllowed(f.Location, existingLocation(m)) {
		f.Errors["location"] = l.T(msgMenusLocationInvalid)
	}
	if len(f.Items) > maxMenuItems {
		f.Errors["name"] = l.T(msgMenusTooManyItems)
		a.renderMenuForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	items := a.menuReplaceItems(r.Context(), l, f.Items)
	for _, it := range items.rows {
		if len(it.Err) > 0 {
			f.Errors["items"] = l.T(msgMenusItemsAttention)
		}
	}
	f.Items = items.rows
	if len(f.Errors) > 0 {
		a.renderMenuForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	loc := f.Location
	_, err := a.deps.Growth.Menus.ReplaceMenu(r.Context(), m.ID, &menu.UpdateMenuInput{Name: &f.Name, Location: &loc, TakeLocation: true}, items.out)
	switch {
	case a.branchRefused(w, r, err):
		return
	case errors.Is(err, menu.ErrEntityMissing):
		f.Errors["name"] = l.T(msgMenusEntityMissing)
		a.renderMenuForm(w, r, http.StatusUnprocessableEntity, f)
		return
	case errors.Is(err, menu.ErrMenuNotFound):
		a.errorBackT(w, r, http.StatusNotFound, msgMenusNotFound, msgMenusDeletedBody, a.adminPath+"/theme/menus", msgMenusBackMenus)
		return
	case err != nil:
		// Keep the editor's tree: a failed save never costs the unsaved rows.
		a.logger().Error("save menu failed", "err", err)
		f.Errors["name"] = l.T(msgMenusSaveFail)
		a.renderMenuForm(w, r, http.StatusInternalServerError, f)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditMenuUpdated, m.ID.String(), menuAuditDetail(f.Name, loc, len(items.out)))
	a.SetFlash(w, r, "success", l.T(msgMenusSaved))
	http.Redirect(w, r, a.adminPath+"/theme/menus/"+m.ID.String(), http.StatusSeeOther)
}

// menuNoticeKind is "warning" for a refused structural edit: a message with
// the rows unchanged. refresh is never a refusal.
func menuNoticeKind(op, notice string, before, after []menuRow) string {
	if notice == "" || op == "refresh" {
		return "info"
	}
	if slices.EqualFunc(before, after, func(a, b menuRow) bool { return reflect.DeepEqual(a, b) }) {
		return "warning"
	}
	return "info"
}

type replaceResult struct {
	rows []menuRow
	out  []menu.ReplaceItem
}

// safeMenuURL accepts a site path, an anchor, or an address with a scheme that
// cannot run script. javascript: and data: never get into a menu.
func safeMenuURL(u string) bool {
	if u == "" || utf8.RuneCountInString(u) > maxURLLen || strings.ContainsAny(u, " \t\r\n\\<>\"") {
		return false
	}
	if strings.HasPrefix(u, "//") {
		return false
	}
	if u[0] == '/' || u[0] == '#' || u[0] == '?' {
		return true
	}
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		return p.Host != ""
	case "mailto", "tel":
		return p.Opaque != ""
	}
	return false
}

// menuReplaceItems validates the rows (recording per-field errors on each) and
// builds the ReplaceMenu items: Parent is the index of the nearest earlier item
// one level up.
func (a *Admin) menuReplaceItems(ctx context.Context, l i18n.Localizer, rows []menuRow) replaceResult {
	res := replaceResult{rows: rows}
	parents := make([]int, maxMenuDepth+2)
	for i := range rows {
		it := &rows[i]
		it.Err = map[string]string{}
		if it.Label == "" {
			it.Err["label"] = l.T(msgMenusLabelRequired)
		} else if utf8.RuneCountInString(it.Label) > maxLabelLen {
			it.Err["label"] = l.T(msgMenusTooLong)
		}
		ri := menu.ReplaceItem{Label: it.Label, OpenInNewTab: it.NewTab, Parent: -1}
		if it.Depth > 0 {
			ri.Parent = parents[it.Depth-1]
		}
		parents[it.Depth] = i
		it.Warn = ""
		switch it.Type {
		case menu.LinkTypeNone:
			ri.LinkType = menu.LinkTypeNone
		case "entity":
			ri.LinkType = menu.LinkTypeEntity
			id, label := a.resolvePick(ctx, "entity", it.Entity, it.EntityLb, it.EntityQ)
			switch eid, err := uuid.Parse(id); {
			case id != "" && err == nil:
				ri.EntityID = &eid
				it.Entity, it.EntityLb = id, label
			case id != "" || strings.TrimSpace(it.EntityQ) != "":
				it.Err["entity"] = l.T(msgMenusEntityRequired)
			default:
				it.Warn = l.T(msgMenusNoLinkWarning)
			}
		case "archive":
			ri.LinkType = menu.LinkTypeArchive
			path, label := a.resolvePick(ctx, "term", it.Term, it.TermLb, it.TermQ)
			switch {
			case path != "" && safeMenuURL(path):
				ri.URL = &path
				it.Term, it.TermLb = path, label
			case path != "" || strings.TrimSpace(it.TermQ) != "":
				it.Err["term"] = l.T(msgMenusTermRequired)
			default:
				it.Warn = l.T(msgMenusNoLinkWarning)
			}
		default:
			ri.LinkType = menu.LinkTypeCustom
			switch {
			case it.URL == "":
				it.Warn = l.T(msgMenusNoLinkWarning)
			case safeMenuURL(it.URL):
				if !strings.HasPrefix(it.URL, "/") && !strings.HasPrefix(it.URL, "#") && !strings.HasPrefix(it.URL, "?") {
					ri.LinkType = menu.LinkTypeExternal
				}
				u := it.URL
				ri.URL = &u
			default:
				it.Err["url"] = l.T(msgMenusURLInvalid)
			}
		}
		a.menuItemSettings(it, &ri)
		res.out = append(res.out, ri)
	}
	if res.out == nil {
		res.out = []menu.ReplaceItem{}
	}
	return res
}

// menuItemSettings validates the item's classes and settings, recording each
// problem on the field it belongs to, and copies the valid ones to ri. Preset
// ids are kept even when the active theme does not declare them (the theme may
// change back); the theme ignores what it does not know.
func (a *Admin) menuItemSettings(it *menuRow, ri *menu.ReplaceItem) {
	check := func(key string, at menu.MenuItemAttrs) {
		if err := at.Validate(); err != nil {
			msg := strings.TrimPrefix(err.Error(), menu.ErrInvalidAttrs.Error()+": ")
			it.Err[key] = strings.ToUpper(msg[:1]) + msg[1:] + "."
		}
	}
	check("style", menu.MenuItemAttrs{Style: it.Style})
	check("color", menu.MenuItemAttrs{Color: it.Color})
	check("badge", menu.MenuItemAttrs{Badge: it.Badge})
	check("icon", menu.MenuItemAttrs{Icon: it.Icon})
	check("show", menu.MenuItemAttrs{ShowOn: it.Show})
	check("id", menu.MenuItemAttrs{ID: it.HTMLID})
	check("title", menu.MenuItemAttrs{Title: it.Title})
	check("aria", menu.MenuItemAttrs{AriaLabel: it.Aria})
	check("rel", menu.MenuItemAttrs{Rel: it.Rel})
	if it.Class != "" {
		if classes, err := menu.ValidateCSSClasses(it.Class); err != nil {
			msg := strings.TrimPrefix(err.Error(), menu.ErrInvalidAttrs.Error()+": ")
			it.Err["class"] = strings.ToUpper(msg[:1]) + msg[1:] + "."
		} else if classes != "" {
			it.Class = classes
			ri.CSSClasses = &classes
		}
	}
	ri.Attrs = menu.MenuItemAttrs{Style: it.Style, Color: it.Color, Badge: it.Badge, Icon: it.Icon, ShowOn: it.Show,
		ID: it.HTMLID, Title: it.Title, AriaLabel: it.Aria, Rel: it.Rel}.Normalize()
}

// resolvePick returns the chosen value. A search box left with its original
// text keeps the picked value; edited text (no JavaScript) is looked up and
// must match exactly one result by name or slug (or the value itself).
func (a *Admin) resolvePick(ctx context.Context, kind, value, prevLabel, typed string) (string, string) {
	typed = strings.TrimSpace(typed)
	if value != "" && (typed == "" || typed == prevLabel) {
		return value, prevLabel
	}
	if typed == "" || a.deps.Growth.Pickers == nil {
		return "", ""
	}
	var opts []PickOption
	var err error
	if kind == "term" {
		opts, err = a.deps.Growth.Pickers.SearchTerms(ctx, typed, 10)
	} else {
		opts, err = a.deps.Growth.Pickers.SearchEntities(ctx, typed, 10)
	}
	if err != nil {
		return "", ""
	}
	var hit *PickOption
	for i := range opts {
		o := &opts[i]
		if strings.EqualFold(o.Label, typed) || (o.Slug != "" && strings.EqualFold(o.Slug, strings.TrimPrefix(typed, "/"))) || o.Value == typed {
			if hit != nil {
				return "", "" // ambiguous: ask the editor to pick
			}
			hit = o
		}
	}
	if hit == nil {
		return "", ""
	}
	return hit.Value, hit.Label
}

func (a *Admin) handleMenuDeleteForm(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMenu(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgMenusDeleteTitle, i18n.A("name", m.Name)), Message: l.T(msgMenusDeleteBody),
		Post: a.adminPath + "/theme/menus/" + m.ID.String() + "/delete", Label: l.T(msgMenusDeleteMenu), Back: a.adminPath + "/theme/menus", Danger: true,
	})
}

func (a *Admin) handleMenuDelete(w http.ResponseWriter, r *http.Request) {
	if a.deps.Growth.Menus == nil {
		a.unavailableT(w, r, msgMenusUnavailable)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		err = a.deps.Growth.Menus.DeleteMenu(r.Context(), id)
	}
	switch {
	case a.branchRefused(w, r, err):
		return
	case errors.Is(err, menu.ErrMenuNotFound) || (err != nil && id == uuid.Nil):
		a.errorBackT(w, r, http.StatusNotFound, msgMenusNotFound, msgMenusNotFoundBody, a.adminPath+"/theme/menus", msgMenusBackMenus)
		return
	case err != nil:
		a.logger().Error("delete menu failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgMenusDeleteFail)
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditMenuDeleted, id.String(), nil)
	a.SetFlash(w, r, "success", a.T(r, msgMenusDeleted))
	Redirect(w, r, a.adminPath+"/theme/menus")
}

type pickJSON struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
}

func (a *Admin) handlePickEntities(w http.ResponseWriter, r *http.Request) {
	if schema := strings.TrimSpace(r.URL.Query().Get("schema")); schema != "" {
		sp, ok := a.deps.Growth.Pickers.(SchemaPickers)
		if !ok && a.deps.Growth.Pickers != nil {
			a.writeJSON(w, http.StatusOK, []pickJSON{})
			return
		}
		a.pick(w, r, func(ctx context.Context, q string) ([]PickOption, error) {
			return sp.SearchEntitiesOfSchema(ctx, schema, q, 10)
		})
		return
	}
	a.pick(w, r, func(ctx context.Context, q string) ([]PickOption, error) {
		return a.deps.Growth.Pickers.SearchEntities(ctx, q, 10)
	})
}

func (a *Admin) handlePickTerms(w http.ResponseWriter, r *http.Request) {
	a.pick(w, r, func(ctx context.Context, q string) ([]PickOption, error) {
		return a.deps.Growth.Pickers.SearchTerms(ctx, q, 10)
	})
}

// pick answers the search-select partial: a JSON list of options.
func (a *Admin) pick(w http.ResponseWriter, r *http.Request, search func(context.Context, string) ([]PickOption, error)) {
	if a.deps.Growth.Pickers == nil {
		a.httpErrorT(w, r, http.StatusServiceUnavailable, msgMenusPickUnavailable)
		return
	}
	opts, err := search(r.Context(), strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil {
		a.logger().Error("pick failed", "err", err)
		a.httpErrorT(w, r, http.StatusInternalServerError, msgTranslationsSearchFail)
		return
	}
	out := make([]pickJSON, 0, len(opts))
	for _, o := range opts {
		out = append(out, pickJSON{Value: o.Value, Label: o.Label, Hint: o.Hint})
	}
	a.writeJSON(w, http.StatusOK, out)
}
