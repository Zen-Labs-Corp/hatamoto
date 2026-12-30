package admin

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// Translations tab text, shared by the tab, the editor panel and the actions
// (the template words live in text_translations.go).
var (
	msgTranslationsSettingsLoad = i18n.AM("admin.translations.settings_load_fail", "The site settings could not be loaded.")
	msgTranslationsLoadFail     = i18n.AM("admin.translations.load_fail", "The translations could not be loaded.")
	msgTranslationsOneLangTitle = i18n.AM("admin.translations.one_language_title", "This site has one language")
	msgTranslationsOneLangBody  = i18n.AM("admin.translations.one_language_body", "Add a second language to keep translated copies of this page side by side.")
	msgTranslationsAddLocale    = i18n.AM("admin.translations.add_locale", "Add a locale")
	msgTranslationsSharedTitle  = i18n.AM("admin.translations.shared_title", "Shared by every locale")
	msgTranslationsSharedBody   = i18n.AM("admin.translations.shared_body", "This page is not tied to one language, so it has no translated copies.")
	msgTranslationsLinkExisting = i18n.AM("admin.translations.link_existing", "Link an existing page")
	msgTranslationsTitle        = i18n.AM("admin.translations.title", "Translations of {name}")
	msgTranslationsIntro        = i18n.AM("admin.translations.intro", "Each language keeps its own copy of this page. The original is the copy the others are compared with.")
	msgTranslationsCopiesCap    = i18n.AM("admin.translations.copies_caption", "Copies of {name} by language")
	msgTranslationsColLanguage  = i18n.AM("admin.translations.col_language", "Language")
	msgTranslationsColAddress   = i18n.AM("admin.translations.col_address", "Address")
	msgTranslationsNoLanguages  = i18n.AM("admin.translations.no_languages", "No languages")
	msgTranslationsNoLangsBody  = i18n.AM("admin.translations.no_languages_body", "Add languages in the site settings.")
	msgTranslationsHidden       = i18n.AM("admin.translations.hidden", "(hidden)")
	msgTranslationsRowCopy      = i18n.AM("admin.translations.row_copy", "{language} copy")
	msgTranslationsNoCopy       = i18n.AM("admin.translations.no_copy", "no copy")
	msgTranslationsNoCopyHidden = i18n.AM("admin.translations.no_copy_hidden", "no copy, hidden")
	msgTranslationsCreateAria   = i18n.AM("admin.translations.create_aria", "Create {language} {tag} copy")
	msgTranslationsOriginal     = i18n.AM("admin.translations.original", "Original")
	msgTranslationsGridCaption  = i18n.AM("admin.translations.grid_caption", "Fields of {name} by language")
	msgTranslationsColField     = i18n.AM("admin.translations.col_field", "Field")
	msgTranslationsSearchTitle  = i18n.AM("admin.translations.search_title", "Search title")
	msgTranslationsOlder        = i18n.AM("admin.translations.older", "{date} (older than original)")
	msgTranslationsHreflangCap  = i18n.AM("admin.translations.hreflang_caption", "What search engines see for {name}")
	msgTranslationsSeeEngines   = i18n.AM("admin.translations.search_engines_see", "Search engines see")
	msgTranslationsNothingYet   = i18n.AM("admin.translations.nothing_yet", "Nothing yet")
	msgTranslationsNothingBody  = i18n.AM("admin.translations.nothing_yet_body", "Search engines see a language once its copy is live and the language is public.")
	msgTranslationsOutOfDate    = i18n.AM("admin.translations.out_of_date", "Out of date")
	msgTranslationsMakeOriginal = i18n.AM("admin.translations.make_original", "Make original")
	msgTranslationsUnlink       = i18n.AM("admin.translations.unlink", "Unlink")
	msgTranslationsUnlinkNote   = i18n.AM("admin.translations.unlink_confirm", "The page stays as it is, but it is no longer listed as a translation.")
	msgTranslationsBack         = i18n.AM("admin.translations.back", "Back to translations")
)

// translationsData feeds entities/translations.
type translationsData struct {
	Name, ID   string
	Tabs       []ui.Tab
	Actions    []ui.Button
	Empty      bool // the page has nothing to compare: EmptyState says why
	EmptyState ui.Empty
	Intro      string
	Copies     ui.Table
	Grid       ui.Table
	Hreflang   ui.Table
	// Link is the "Link an existing page" dialog; nil hides it (no edit rights).
	Link *linkDialog
	// CopyForms are the Create copy dialogs, one per language without a copy;
	// empty when the person may not create copies.
	CopyForms []copyForm
}

// emptyCell is what a table cell with no value shows, as in the other admin tables.
const emptyCell = "—"

type linkDialog struct{ Action, Src string }

// handleTranslations is the Translations tab of an entry: one row per
// configured locale, a field by locale grid and what search engines see.
func (a *Admin) handleTranslations(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	e.Schema = sc
	ctx := r.Context()
	id := e.ID.String()
	l := a.requestLocalizer(r)
	cfg, err := a.loadSite(ctx)
	if err != nil {
		a.serverErrorT(w, r, msgTranslationsSettingsLoad, err)
		return
	}
	set := localeSetOf(cfg)
	d := translationsData{Name: e.Name, ID: id, Tabs: a.entityTabsFor(ctx, e, "translations")}
	g := a.deps.Content.Groups
	switch {
	case !set.Multi() || g == nil:
		d.Empty = true
		d.EmptyState = ui.Empty{Icon: "globe", Title: l.T(msgTranslationsOneLangTitle), Body: l.T(msgTranslationsOneLangBody),
			Actions: []ui.Button{{Label: l.T(msgTranslationsAddLocale), Href: a.url("settings", "locales")}}}
	case e.Locale == entity.LocaleShared:
		d.Empty = true
		d.EmptyState = ui.Empty{Icon: "globe", Title: l.T(msgTranslationsSharedTitle), Body: l.T(msgTranslationsSharedBody)}
	default:
		members, err := g.Members(ctx, e.ID)
		if err != nil {
			a.serverErrorT(w, r, msgTranslationsLoadFail, err)
			return
		}
		if canEditTranslations(r) {
			base := a.translationsURL(e.ID)
			d.Link = &linkDialog{Action: base + "/link", Src: base + "/candidates"}
			d.Actions = []ui.Button{{Label: l.T(msgTranslationsLinkExisting), Icon: "link", Href: "#link-copy", Attrs: map[string]string{"data-hm-open": "link-copy"}}}
		}
		a.fillTranslations(ctx, l, &d, e, members, set.Default(), set)
	}
	v := a.NewView(w, r, l.T(msgTranslationsTitle, i18n.A("name", e.Name)))
	v.Data = d
	v.Crumbs = a.entityCrumbs(l, e.Name, id, Crumb{Label: l.T(msgEntitiesTabTranslations)})
	a.Render(w, r, http.StatusOK, "entities/translations", v)
}

// copyView is a member with the entity behind it (for the address and the
// attributes) and whether it is older than the original.
type copyView struct {
	m     entity.Member
	e     *entity.Entity
	stale bool
}

// canEditTranslations reports whether the person may change links: the same
// roles the write routes allow.
func canEditTranslations(r *http.Request) bool {
	return canUser(r.Context(), slog.Default(), userFrom(r.Context()), authz.ActionEntityTranslate)
}

func (a *Admin) fillTranslations(ctx context.Context, l i18n.Localizer, d *translationsData, e *entity.Entity, members []entity.Member, defaultLocale string, set *entity.LocaleSet) {
	grouped := len(members) > 1
	if !grouped {
		members = []entity.Member{{ID: e.ID, Locale: e.Locale, Slug: e.Slug, Name: e.Name, Status: string(e.Status),
			CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, ContentChangedAt: e.UpdatedAt}}
	}
	orig := entity.OriginalOf(members, defaultLocale)
	loc := a.siteLocation(ctx)
	byLocale := map[string]*copyView{}
	for _, m := range members {
		cv := &copyView{m: m, e: e, stale: grouped && entity.OutOfDate(m, *orig)}
		if m.ID != e.ID && a.deps.Content.Entities != nil {
			// A copy that cannot be loaded shows no address or attributes,
			// not the data of the page being viewed.
			cv.e = nil
			if other, err := a.deps.Content.Entities.GetEntity(ctx, m.ID); err == nil {
				other.Schema = e.Schema
				cv.e = other
			}
		}
		byLocale[m.Locale] = cv
	}

	d.Intro = l.T(msgTranslationsIntro)
	d.Copies = ui.Table{
		ID: "translations-copies", Caption: l.T(msgTranslationsCopiesCap, i18n.A("name", e.Name)), CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "locale", Label: l.T(msgTranslationsColLanguage)}, {Key: "address", Label: l.T(msgTranslationsColAddress)}, {Key: "status", Label: l.T(msgEntitiesStatus)}},
		Empty:   ui.Empty{Icon: "globe", Title: l.T(msgTranslationsNoLanguages), Body: l.T(msgTranslationsNoLangsBody)},
	}
	tags := set.Tags()
	seen := map[string]bool{}
	for _, tag := range tags {
		seen[tag] = true
	}
	for _, m := range members { // a copy whose locale was removed from the settings still shows
		if !seen[m.Locale] {
			tags = append(tags, m.Locale)
		}
	}
	for _, tag := range tags {
		cv := byLocale[tag]
		name := set.Name(tag)
		if name == "" {
			name = localeDisplayName(tag)
		}
		lang := ui.Cell{Text: name, Sub: tag}
		if set.IsHidden(tag) {
			lang.Suffix = l.T(msgTranslationsHidden)
		}
		row := ui.Row{ID: tag, Label: l.T(msgTranslationsRowCopy, i18n.A("language", name))}
		if cv == nil {
			text := l.T(msgTranslationsNoCopy)
			if set.IsHidden(tag) {
				text = l.T(msgTranslationsNoCopyHidden)
			}
			row.Cells = []ui.Cell{lang, {Text: emptyCell}, {Text: text}}
			if d.Link != nil && a.deps.Content.Copier != nil && entity.CanCopy(e) {
				f := a.newCopyForm(ctx, l, e, tag, members, grouped, set)
				d.CopyForms = append(d.CopyForms, f)
				row.Actions = []ui.Action{{Label: l.T(msgEntitiesCreate), Href: f.NewURL, Open: f.DialogID, Button: true, AriaLabel: l.T(msgTranslationsCreateAria, i18n.A("language", name), i18n.A("tag", tag))}}
			}
			d.Copies.Rows = append(d.Copies.Rows, row)
			continue
		}
		if grouped && cv.m.ID == orig.ID {
			lang.Tag = &ui.Badge{Label: l.T(msgTranslationsOriginal), Kind: "info"}
		}
		row.Cells = []ui.Cell{lang, {Text: a.copyAddress(ctx, cv.e), Clip: true}, a.statusCell(l, cv)}
		row.Actions = a.copyActions(l, e, cv.m, grouped, cv.m.ID == orig.ID, d.Link != nil)
		d.Copies.Rows = append(d.Copies.Rows, row)
	}

	d.Grid = ui.Table{ID: "translations-grid", Caption: l.T(msgTranslationsGridCaption, i18n.A("name", e.Name)), Columns: []ui.Col{{Key: "field", Label: l.T(msgTranslationsColField)}}}
	var titleRow, addrRow, seoRow, statusRow, updatedRow, editRow []ui.Cell
	titleRow, addrRow, seoRow, statusRow, updatedRow, editRow = []ui.Cell{{Text: l.T(msgEntitiesTitle)}}, []ui.Cell{{Text: l.T(msgTranslationsColAddress)}}, []ui.Cell{{Text: l.T(msgTranslationsSearchTitle)}}, []ui.Cell{{Text: l.T(msgEntitiesStatus)}}, []ui.Cell{{Text: l.T(msgEntitiesUpdated)}}, []ui.Cell{{Text: l.T(msgCommonOpen)}}
	for _, tag := range tags { // settings order, as in the copies table
		cv := byLocale[tag]
		if cv == nil {
			continue
		}
		d.Grid.Columns = append(d.Grid.Columns, ui.Col{Key: cv.m.Locale, Label: cv.m.Locale})
		titleRow = append(titleRow, ui.Cell{Text: cv.m.Name})
		addrRow = append(addrRow, ui.Cell{Text: a.copyAddress(ctx, cv.e), Clip: true})
		seo := ""
		if cv.e != nil {
			seo = seoFrom(attrsMap(cv.e.Attributes)).Title
		}
		if seo == "" {
			seo = emptyCell
		}
		seoRow = append(seoRow, ui.Cell{Text: seo})
		statusRow = append(statusRow, ui.Cell{Text: statusLabel(l, cv.m.Status)})
		upd := fmtDateTime(cv.m.UpdatedAt.In(loc))
		if cv.stale {
			upd = l.T(msgTranslationsOlder, i18n.A("date", upd))
		}
		updatedRow = append(updatedRow, ui.Cell{Text: upd})
		editRow = append(editRow, ui.Cell{Text: l.T(msgCommonEdit), Link: a.adminPath + "/entities/" + cv.m.ID.String()})
	}
	for i, cells := range [][]ui.Cell{titleRow, addrRow, seoRow, statusRow, updatedRow, editRow} {
		d.Grid.Rows = append(d.Grid.Rows, ui.Row{ID: []string{"title", "address", "seo", "status", "updated", "edit"}[i], Label: cells[0].Text, Cells: cells})
	}

	d.Hreflang = ui.Table{
		ID: "translations-hreflang", Caption: l.T(msgTranslationsHreflangCap, i18n.A("name", e.Name)),
		Columns: []ui.Col{{Key: "hreflang", Label: l.T(msgTranslationsSeeEngines)}, {Key: "address", Label: l.T(msgTranslationsColAddress)}},
		Empty:   ui.Empty{Icon: "globe", Title: l.T(msgTranslationsNothingYet), Body: l.T(msgTranslationsNothingBody)},
	}
	// Same order and x-default rule as the renderer (server.xDefaultHref):
	// settings order; the x-default locale, else (when none is set) the
	// default locale, else the first live copy.
	xdef, first, def := "", "", ""
	for _, tag := range set.PublicTags() {
		cv := byLocale[tag]
		if cv == nil || cv.e == nil || cv.m.Status != string(entity.StatusPublished) {
			continue
		}
		addr := a.copyAddress(ctx, cv.e)
		// "hreflang <tag>" and "x-default" are attribute values, not prose.
		d.Hreflang.Rows = append(d.Hreflang.Rows, ui.Row{ID: "hl-" + tag, Label: tag, Cells: []ui.Cell{{Text: "hreflang " + tag}, {Text: addr, Clip: true}}})
		if first == "" {
			first = addr
		}
		if tag == set.Default() {
			def = addr
		}
		if tag == set.XDefault() {
			xdef = addr
		}
	}
	if xdef == "" && set.XDefault() == "" {
		xdef = def
	}
	if xdef == "" {
		xdef = first
	}
	if xdef != "" {
		d.Hreflang.Rows = append(d.Hreflang.Rows, ui.Row{ID: "hl-x-default", Label: "x-default", Cells: []ui.Cell{{Text: "hreflang x-default"}, {Text: xdef, Clip: true}}})
	}
}

// copyActions are the row actions of one copy: Edit, and for those who may
// change links, Make original (not on the original) and Unlink (not on a page
// without translations).
func (a *Admin) copyActions(l i18n.Localizer, page *entity.Entity, m entity.Member, grouped, isOriginal, canEdit bool) []ui.Action {
	id := m.ID.String()
	actions := []ui.Action{{Label: l.T(msgCommonEdit), Href: a.adminPath + "/entities/" + id}}
	if !canEdit || !grouped {
		return actions
	}
	base := a.translationsURL(page.ID)
	if !isOriginal {
		actions = append(actions, ui.Action{Label: l.T(msgTranslationsMakeOriginal), Post: base + "/original", Fields: map[string]string{"member": id}})
	}
	return append(actions, ui.Action{Label: l.T(msgTranslationsUnlink), Danger: true, Href: base + "/unlink?member=" + id, Post: base + "/unlink?member=" + id,
		Confirm: l.T(msgTranslationsUnlinkNote), ConfirmLabel: l.T(msgTranslationsUnlink)})
}

func (a *Admin) copyAddress(ctx context.Context, e *entity.Entity) string {
	if e != nil && a.deps.Content.PublicPath != nil {
		if p := a.deps.Content.PublicPath(ctx, e); p != "" {
			return p
		}
	}
	return emptyCell
}

func statusLabel(l i18n.Localizer, s string) string {
	switch s {
	case "published":
		return l.T(msgVersionsLive)
	case "draft":
		return l.T(msgEntitiesStatusDraft)
	case "scheduled":
		return l.T(msgEntitiesStatusScheduled)
	case "archived":
		return l.T(msgEntitiesStatusArchived)
	case "":
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] // unknown data: shown as stored
}

// statusCell is the status of a copy: Live, or its other status, with an
// "Out of date" mark when it is older than the original.
func (a *Admin) statusCell(l i18n.Localizer, cv *copyView) ui.Cell {
	kind := "neutral"
	if cv.m.Status == string(entity.StatusPublished) {
		kind = "success"
	}
	label := statusLabel(l, cv.m.Status)
	if cv.stale && cv.m.Status == string(entity.StatusPublished) {
		return ui.Cell{Badge: &ui.Badge{Label: l.T(msgTranslationsOutOfDate), Kind: "warning"}}
	}
	c := ui.Cell{Badge: &ui.Badge{Label: label, Kind: kind}}
	if cv.stale {
		c.Tag = &ui.Badge{Label: l.T(msgTranslationsOutOfDate), Kind: "warning"}
	}
	return c
}
