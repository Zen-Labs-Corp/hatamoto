package admin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

// mountLocaleSettings registers the pages of Settings > Locales. Each tab adds
// its routes here.
func (a *Admin) mountLocaleSettings(owner *httpx.Group) {
	owner.HandleFunc("GET /settings/locales", a.handleLocales)
	owner.HandleFunc("GET /settings/locales/new", a.handleLocaleNew)
	owner.HandleFunc("POST /settings/locales/add", a.handleLocaleAdd)
	owner.HandleFunc("POST /settings/locales/entry", a.handleVisitorEntrySave)
	owner.HandleFunc("POST /settings/locales/admin-language", a.handleAdminLanguageDefault)
	owner.HandleFunc("POST /settings/locales/order", a.handleLocaleOrder)
	owner.HandleFunc("GET /settings/locales/business", a.handleBusiness)
	owner.HandleFunc("POST /settings/locales/business/{tag}", a.handleBusinessSave)
	owner.HandleFunc("GET /settings/locales/texts", a.handleLocaleTexts)
	owner.HandleFunc("POST /settings/locales/texts", a.handleLocaleTextsSave)
	owner.HandleFunc("GET /settings/locales/texts/import", a.handleLocaleTextsImportForm)
	owner.HandleFunc("POST /settings/locales/texts/import", a.handleLocaleTextsImport)
	owner.HandleFunc("POST /settings/locales/organisation", a.handleOrgAddressSave)
	owner.HandleFunc("GET /settings/locales/addresses", a.handleAddresses)
	owner.HandleFunc("POST /settings/locales/addresses", a.handleAddressesSave)
	owner.HandleFunc("GET /settings/locales/edit/{tag}", a.handleLocaleEdit)
	owner.HandleFunc("POST /settings/locales/update/{tag}", a.handleLocaleUpdate)
	owner.HandleFunc("GET /settings/locales/packs/install", a.handleLanguagePackInstallForm)
	owner.HandleFunc("POST /settings/locales/packs/install", a.handleLanguagePackInstall)
	owner.HandleFunc("POST /settings/locales/packs/confirm", a.handleLanguagePackConfirm)
	owner.HandleFunc("GET /settings/locales/packs/remove/{name}", a.handleLanguagePackRemoveConfirm)
	owner.HandleFunc("POST /settings/locales/packs/remove/{name}", a.handleLanguagePackRemove)
	owner.HandleFunc("GET /settings/locales/remove/{tag}", a.handleLocaleRemoveConfirm)
	owner.HandleFunc("POST /settings/locales/remove/{tag}", a.handleLocaleRemove)
}

// saveLocales is the one write path of the locale list: validate against the
// running site, store, then clear the rendered pages so a change (a Public
// toggle, say) shows at once. It returns the form error per field ("locales",
// "xdefault") when the input is rejected, and an error when the save itself
// fails. An empty list makes the site single-locale and drops the flags. A nil
// naming leaves the sitemap file naming as stored.
func (a *Admin) saveLocales(ctx context.Context, cfg *siteconfig.Config, entries []siteconfig.LocaleEntry, prefixAll bool, xdef string, naming *string) (map[string]string, error) {
	if len(entries) == 0 {
		entries, xdef, prefixAll = []siteconfig.LocaleEntry{}, "", false
	} else {
		if a.deps.ValidateLocales == nil {
			return map[string]string{"locales": a.ctxLocalizer(ctx).T(msgLocalesUnavailable)}, nil
		}
		var err error
		if entries, xdef, err = a.deps.ValidateLocales(ctx, cfg.Language, entries, prefixAll, xdef); err != nil {
			field := "locales"
			var lf localeFielder
			if errors.As(err, &lf) {
				switch lf.LocaleField() {
				case "x_default_locale":
					field = "xdefault"
				case "countries":
					field = "countries"
				}
			}
			return map[string]string{field: err.Error()}, nil
		}
	}
	if naming != nil && *naming == "legacy" {
		if seg := siteconfig.SitemapFileSegment(entries); seg != "" {
			return map[string]string{"sitemap_naming": a.ctxLocalizer(ctx).T(msgLocalesNamingSegmentClash, i18n.A("segment", strconv.Quote(seg)), i18n.A("file", "sitemap-"+seg+".xml"))}, nil
		}
	}
	in := siteconfig.UpdateInput{Locales: &entries, PrefixAll: &prefixAll, XDefaultLocale: &xdef, SitemapNaming: naming}
	if _, err := a.deps.Site.Update(ctx, in); err != nil {
		return nil, err
	}
	if a.deps.Invalidate != nil {
		a.deps.Invalidate(ctx)
	}
	return nil, nil
}

// localeEntries is the stored list, or just the default locale on a site that
// has none yet, so the first locale added keeps the site's own language.
func localeEntries(cfg *siteconfig.Config) ([]siteconfig.LocaleEntry, error) {
	if len(cfg.Locales) > 0 {
		return slices.Clone(cfg.Locales), nil
	}
	def, err := entity.NormalizeLocale(cfg.Language)
	if err != nil {
		return nil, err
	}
	return []siteconfig.LocaleEntry{{Tag: def}}, nil
}

// localeForm is the add and edit form of one locale.
type localeForm struct {
	Tag, Segment, Name string
	// Countries is the comma separated country list the edit page shows.
	Countries string
	Public    bool
	// Default marks the default locale: it is always public.
	Default bool
	Errs    map[string]string
	Summary []ui.FieldError
	Action  string
	Catalog []ui.Option
	Title   string
	Submit  string
	Cancel  string
	// Start is "none" or "copies": what a new locale starts with. HasContent
	// shows the choice; a site with no entries has nothing to copy.
	Start      string
	HasContent bool
}

// localesData is the Locales tab.
type localesData struct {
	Table       ui.Table
	Form        localeForm
	Actions     []ui.Button
	ShowConvert bool
	ConvertHref string
	// Entry is the Visitor entry panel; nil on a site with one locale.
	Entry *visitorEntryForm
	// Packs is the Language packs card; nil without a language pack admin.
	Packs *languagePacksCard
	// AdminLanguage is the Admin language default card; nil without the language deps.
	AdminLanguage *adminLanguageCard
}

// localeRowActions are the row menu entries of the locale at index i of n.
func (a *Admin) localeRowActions(l i18n.Localizer, entries []siteconfig.LocaleEntry, i int, def string) []ui.Action {
	e := entries[i]
	base := a.url("settings", "locales")
	acts := []ui.Action{{Label: l.T(msgCommonEdit), Href: base + "/edit/" + e.Tag}}
	move := func(label, dir string, to int) {
		order := make([]string, len(entries))
		for k, x := range entries {
			order[k] = x.Tag
		}
		order[i], order[to] = order[to], order[i]
		acts = append(acts, ui.Action{Label: label, Post: base + "/order", Fields: map[string]string{"order": strings.Join(order, ","), "moved": e.Tag, "dir": dir}})
	}
	if i > 0 {
		move(l.T(msgLocalesMoveUp), "up", i-1)
	}
	if i < len(entries)-1 {
		move(l.T(msgLocalesMoveDown), "down", i+1)
	}
	if e.Tag != def {
		pub := ui.Action{Label: l.T(msgLocalesMakePublic), Post: base + "/update/" + e.Tag, Fields: map[string]string{"public": "true"}}
		if !e.Hidden {
			pub = ui.Action{Label: l.T(msgLocalesHide), Post: base + "/update/" + e.Tag, Fields: map[string]string{"public": "false"}}
		}
		acts = append(acts, pub)
		remove := base + "/remove/" + e.Tag
		acts = append(acts, ui.Action{Label: l.T(msgLocalesRemove), Href: remove, Post: remove, ConfirmLabel: l.T(msgLocalesRemoveLocale), Danger: true, Confirm: removeLocaleWarning(l, e.Tag)})
	}
	return acts
}

func (a *Admin) localesTable(r *http.Request, cfg *siteconfig.Config) ui.Table {
	l := a.requestLocalizer(r)
	set := localeSetOf(cfg)
	multi := set.Multi()
	entries := cfg.Locales
	if !multi {
		// A single-locale site lists its own language and nothing else.
		if def, err := localeEntries(cfg); err == nil {
			entries = def
		}
	}
	defTag := set.Default()
	if !multi && len(entries) > 0 {
		defTag = entries[0].Tag
	}
	stored, err := bizprofile.ParseLocales(cfg.LocaleProfiles)
	if err != nil {
		stored = nil
	}
	t := ui.Table{
		ID: "locales", Caption: l.T(msgLocalesTableCaption), BaseURL: a.url("settings", "locales"), CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "locale", Label: l.T(msgLocalesColLocale)}, {Key: "address", Label: l.T(msgLocalesColAddress)}, {Key: "status", Label: l.T(msgLocalesColVisitors)}, {Key: "countries", Label: l.T(msgLocalesCountries)}, {Key: "business", Label: l.T(msgLocalesColBusiness)}},
		Empty:   ui.Empty{Icon: "globe", Title: l.T(msgLocalesEmptyTitle), Body: l.T(msgLocalesEmptyBody)},
	}
	for i, e := range entries {
		name := e.Name
		if name == "" {
			name = localeDisplayName(e.Tag)
		}
		first := ui.Cell{Text: name, Sub: e.Tag}
		switch isXDefault := e.Tag == cfg.XDefaultLocale; {
		case e.Tag == defTag && isXDefault:
			first.Tag = &ui.Badge{Label: l.T(msgLocalesBadgeDefaultXDefault), Kind: "neutral"}
		case e.Tag == defTag:
			first.Tag = &ui.Badge{Label: l.T(msgCommonDefault), Kind: "neutral"}
		case isXDefault:
			first.Tag = &ui.Badge{Label: l.T(msgLocalesBadgeXDefault), Kind: "neutral"}
		}
		if multi {
			first.Link = a.url("settings", "locales", "edit", e.Tag)
		}
		addr := ui.Cell{Text: "/", Sub: l.T(msgLocalesNoPrefix)}
		if p := set.Prefix(e.Tag); p != "" {
			addr = ui.Cell{Text: p + "/"}
		} else if !multi && e.Segment != "" {
			addr = ui.Cell{Text: "/" + e.Segment + "/"}
		}
		vis := ui.Badge{Label: l.T(msgLocalesPublic), Kind: "success"}
		if e.Hidden {
			vis = ui.Badge{Label: l.T(msgLocalesBadgeHidden), Kind: "warning"}
		}
		badgeID, kind := localeBadgeID(stored[e.Tag])
		label := l.T(badgeID)
		if e.Tag == defTag {
			label, kind = l.T(msgLocalesBadgeOrganisation), "success" // the default locale's business is the organisation
		}
		row := ui.Row{ID: e.Tag, Label: name, Cells: []ui.Cell{first, addr, {Badge: &vis}, {Text: strings.Join(e.Countries, ", ")}, {Badge: &ui.Badge{Label: label, Kind: kind}}}}
		if multi {
			row.Actions = a.localeRowActions(l, entries, i, defTag)
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

func (a *Admin) handleLocales(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	a.renderLocalesEntry(w, r, http.StatusOK, cfg, a.newVisitorEntryForm(a.requestLocalizer(r), cfg.VisitorEntry.Enabled, cfg.VisitorEntry.KeepLocale, cfg.VisitorEntry.Paths, cfg.VisitorEntry.LegacyCookie, ""))
}

// renderLocalesEntry renders the Locales tab with entry as the Visitor entry
// panel, which only a site with two or more locales shows.
func (a *Admin) renderLocalesEntry(w http.ResponseWriter, r *http.Request, status int, cfg *siteconfig.Config, entry visitorEntryForm) {
	a.renderLocales(w, r, status, cfg, entry, false)
}

// renderLocales is renderLocalesEntry, with the Admin language card showing its
// refusal when languageInvalid is set.
func (a *Admin) renderLocales(w http.ResponseWriter, r *http.Request, status int, cfg *siteconfig.Config, entry visitorEntryForm, languageInvalid bool) {
	l := a.requestLocalizer(r)
	d := localesData{
		Table:       a.localesTable(r, cfg),
		Form:        a.newLocaleForm(r, false),
		Actions:     []ui.Button{{Label: l.T(msgLocalesAddSubmit), Variant: "primary", Icon: "plus", Href: a.url("settings", "locales", "new"), Attrs: map[string]string{"data-hm-open": "add-locale"}}},
		ShowConvert: a.convertCandidates(r, cfg),
		ConvertHref: a.convertURL(),
		Packs:       a.languagePacksCard(r),
	}
	if len(cfg.Locales) >= 2 {
		d.Entry = &entry
	}
	v := a.newViewT(w, r, msgSetNavLocales)
	v.Section, v.Tab = "locales", "locales"
	d.AdminLanguage = a.adminLanguageCard(r, v, cfg, languageInvalid)
	v.Data = d
	a.Render(w, r, status, "settings/locales", v)
}

func (a *Admin) newLocaleForm(r *http.Request, public bool) localeForm {
	l := a.requestLocalizer(r)
	return localeForm{Public: public, Start: "none", HasContent: a.hasEntities(r.Context()), Action: a.url("settings", "locales", "add"), Catalog: commonLocales(), Title: l.T(msgLocalesAddTitle), Submit: l.T(msgLocalesAddSubmit)}
}

// handleLocaleNew is the page behind the header's Add locale link: what a
// browser without JavaScript sees instead of the dialog.
func (a *Admin) handleLocaleNew(w http.ResponseWriter, r *http.Request) {
	a.renderLocaleNew(w, r, http.StatusOK, a.newLocaleForm(r, false))
}

func (a *Admin) renderLocaleNew(w http.ResponseWriter, r *http.Request, status int, f localeForm) {
	v := a.newViewT(w, r, msgLocalesAddTitle)
	v.Width = "narrow"
	v.Section, v.Tab = "locales", "locales"
	v.Crumbs = a.areaCrumbs("locales", Crumb{Label: v.T(msgLocalesAddTitle)})
	v.Data = f
	a.Render(w, r, status, "settings/locale-new", v)
}

// localeFormErrs places the errors saveLocales reports on the fields of the
// add and edit forms. A rejected list is about the address prefix, the only
// part of an entry the validator can refuse; a rejected search engine default
// goes to xdefaultField, the field the owner changed to cause it.
func localeFormErrs(errs map[string]string, xdefaultField string) map[string]string {
	out := map[string]string{}
	if m := errs["locales"]; m != "" {
		out["segment"] = m
	}
	if m := errs["xdefault"]; m != "" {
		out[xdefaultField] = m
	}
	if m := errs["countries"]; m != "" {
		out["countries"] = m
	}
	return out
}

// localeSummary lists the errors of f the way the form shows them.
func localeSummary(l i18n.Localizer, errs map[string]string) []ui.FieldError {
	var out []ui.FieldError
	for _, k := range []struct{ key, label string }{{"tag", l.T(msgLocalesTag)}, {"segment", l.T(msgLocalesSegment)}, {"name", l.T(msgLocalesName)}, {"countries", l.T(msgLocalesCountries)}, {"public", l.T(msgLocalesPublic)}} {
		if m := errs[k.key]; m != "" {
			out = append(out, ui.FieldError{ID: "locale-" + k.key, Label: k.label, Message: m})
		}
	}
	return out
}

func (a *Admin) handleLocaleAdd(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	f := a.newLocaleForm(r, r.PostFormValue("public") == "true")
	f.Start = r.PostFormValue("start")
	f.Tag, f.Segment, f.Name = strings.TrimSpace(r.PostFormValue("tag")), strings.TrimSpace(r.PostFormValue("segment")), strings.TrimSpace(r.PostFormValue("name"))
	fail := func(errs map[string]string) {
		f.Errs, f.Summary = errs, localeSummary(l, errs)
		a.renderLocaleNew(w, r, http.StatusUnprocessableEntity, f)
	}
	tag, nerr := entity.NormalizeLocale(f.Tag)
	if nerr != nil {
		fail(map[string]string{"tag": l.T(msgLocalesErrTagInvalid)})
		return
	}
	entries, err := localeEntries(cfg)
	if err != nil {
		fail(map[string]string{"tag": l.T(msgLocalesErrNoLanguage, i18n.A("place", settingsPlace(l, msgSetNavGeneral)))})
		return
	}
	for _, e := range entries {
		if e.Tag == tag {
			fail(map[string]string{"tag": l.T(msgLocalesErrTagExists)})
			return
		}
	}
	if utf8.RuneCountInString(f.Name) > 80 {
		fail(map[string]string{"name": l.T(msgLocalesErrNameLong)})
		return
	}
	seg := strings.ToLower(f.Segment)
	if seg == "" {
		seg = strings.ToLower(tag)
	}
	entries = append(entries, siteconfig.LocaleEntry{Tag: tag, Segment: seg, Name: f.Name, Hidden: !f.Public})
	errs, err := a.saveLocales(r.Context(), cfg, entries, cfg.PrefixAll, cfg.XDefaultLocale, nil)
	if err != nil {
		a.logger().Error("add locale failed", "locale", tag, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLocalesAddFail)
		return
	}
	if len(errs) > 0 {
		fail(localeFormErrs(errs, "tag"))
		return
	}
	msg, kind := l.T(msgLocalesAdded, i18n.A("name", localeDisplayName(tag))), "success"
	if f.Start == "copies" && f.HasContent {
		more, k := a.startWithCopies(r, tag)
		msg, kind = msg+" "+more, k
	}
	a.SetFlash(w, r, kind, msg)
	http.Redirect(w, r, a.url("settings", "locales"), http.StatusSeeOther)
}

func (a *Admin) handleLocaleOrder(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	order := strings.Split(r.PostFormValue("order"), ",")
	byTag := make(map[string]siteconfig.LocaleEntry, len(cfg.Locales))
	for _, e := range cfg.Locales {
		byTag[e.Tag] = e
	}
	entries := make([]siteconfig.LocaleEntry, 0, len(order))
	known := true
	for _, tag := range order {
		e, ok := byTag[tag]
		if !ok {
			known = false
			break
		}
		delete(byTag, tag)
		entries = append(entries, e)
	}
	if len(cfg.Locales) < 2 || !known || len(entries) != len(cfg.Locales) || len(byTag) != 0 {
		a.errorT(w, r, http.StatusUnprocessableEntity, msgLocalesNotSaved, msgLocalesOrderInvalid)
		return
	}
	done := l.T(msgLocalesOrderSaved)
	if moved, dir := r.PostFormValue("moved"), r.PostFormValue("dir"); (dir == "up" || dir == "down") && slices.ContainsFunc(entries, func(e siteconfig.LocaleEntry) bool { return e.Tag == moved }) {
		id := msgLocalesMovedUp
		if dir == "down" {
			id = msgLocalesMovedDown
		}
		done = l.T(id, i18n.A("name", localeDisplayName(moved)))
	}
	a.saveLocaleList(w, r, cfg, entries, done, "locales", map[string]any{"op": "order"})
}

// saveLocaleList stores entries and answers the Locales tab: a flash and a
// redirect on success, an error page when the list is rejected or not saved.
func (a *Admin) saveLocaleList(w http.ResponseWriter, r *http.Request, cfg *siteconfig.Config, entries []siteconfig.LocaleEntry, done, target string, detail map[string]any) {
	errs, err := a.saveLocales(r.Context(), cfg, entries, cfg.PrefixAll, cfg.XDefaultLocale, nil)
	if err != nil {
		a.logger().Error("save locales failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLocalesSaveFail)
		return
	}
	if msg := errs["locales"] + errs["xdefault"] + errs["countries"]; msg != "" {
		a.Error(w, r, http.StatusUnprocessableEntity, a.T(r, msgLocalesNotSaved), msg)
		return
	}
	a.audit(r, AuditSettingsUpdated, target, detail)
	a.SetFlash(w, r, "success", done)
	http.Redirect(w, r, a.url("settings", "locales"), http.StatusSeeOther)
}

// localeIndex finds the stored locale named by the {tag} of the request, on a
// site with two or more locales.
func (a *Admin) localeIndex(w http.ResponseWriter, r *http.Request) (*siteconfig.Config, int, bool) {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return nil, 0, false
	}
	if localeSetOf(cfg).Multi() {
		tag := r.PathValue("tag")
		for i, e := range cfg.Locales {
			if e.Tag == tag {
				return cfg, i, true
			}
		}
	}
	a.errorT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgLocalesNoSuch)
	return nil, 0, false
}

func (a *Admin) editLocaleForm(l i18n.Localizer, cfg *siteconfig.Config, e siteconfig.LocaleEntry) localeForm {
	return localeForm{
		Tag: e.Tag, Segment: e.Segment, Name: e.Name, Countries: strings.Join(e.Countries, ", "), Public: !e.Hidden, Default: e.Tag == localeSetOf(cfg).Default(),
		Action: a.url("settings", "locales", "update", e.Tag), Title: localeDisplayName(e.Tag), Submit: l.T(msgLocalesSaveSubmit), Cancel: a.url("settings", "locales"),
	}
}

func (a *Admin) renderLocaleEdit(w http.ResponseWriter, r *http.Request, status int, f localeForm) {
	v := a.NewView(w, r, f.Title)
	v.Width = "narrow"
	v.Section, v.Tab = "locales", "locales"
	v.Crumbs = a.areaCrumbs("locales", Crumb{Label: f.Title})
	v.Data = f
	a.Render(w, r, status, "settings/locale-edit", v)
}

func (a *Admin) handleLocaleEdit(w http.ResponseWriter, r *http.Request) {
	cfg, i, ok := a.localeIndex(w, r)
	if !ok {
		return
	}
	a.renderLocaleEdit(w, r, http.StatusOK, a.editLocaleForm(a.requestLocalizer(r), cfg, cfg.Locales[i]))
}

// handleLocaleUpdate changes the fields the request carries: the edit page
// posts all of them, a row action only public. The tag itself never changes.
func (a *Admin) handleLocaleUpdate(w http.ResponseWriter, r *http.Request) {
	cfg, i, ok := a.localeIndex(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if r.ParseForm() != nil {
		a.errorT(w, r, http.StatusBadRequest, msgLocalesBadRequest, msgLocalesFormUnreadable)
		return
	}
	entries := slices.Clone(cfg.Locales)
	e := &entries[i]
	if r.PostForm.Has("name") {
		e.Name = strings.TrimSpace(r.PostFormValue("name"))
	}
	if r.PostForm.Has("segment") {
		e.Segment = strings.ToLower(strings.TrimSpace(r.PostFormValue("segment")))
	}
	if r.PostForm.Has("countries") {
		// An empty field clears the list; a row menu action never posts it.
		e.Countries = strings.FieldsFunc(strings.ToUpper(r.PostFormValue("countries")), func(c rune) bool { return c == ',' || c == ' ' })
	}
	if r.PostForm.Has("public") {
		e.Hidden = r.PostFormValue("public") != "true"
	}
	if r.PostForm.Has("segment") {
		// A save from the edit page: a default locale kept without a prefix may
		// leave it empty, every other locale falls back to its tag.
		if e.Segment == "" && e.Tag != localeSetOf(cfg).Default() {
			e.Segment = strings.ToLower(e.Tag)
		}
	}
	errs, err := a.saveLocales(r.Context(), cfg, entries, cfg.PrefixAll, cfg.XDefaultLocale, nil)
	if err != nil {
		a.logger().Error("update locale failed", "locale", e.Tag, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLocalesLocaleSaveFail)
		return
	}
	if len(errs) > 0 {
		if !r.PostForm.Has("segment") && !r.PostForm.Has("name") {
			// A row menu action: there is no form to show the message on.
			notSaved := l.T(msgLocalesNotSavedReason, i18n.A("reason", errs["locales"]+errs["xdefault"]+errs["countries"]))
			a.SetFlash(w, r, "error", fullStop(notSaved))
			http.Redirect(w, r, a.url("settings", "locales"), http.StatusSeeOther)
			return
		}
		f := a.editLocaleForm(l, cfg, *e)
		f.Errs = localeFormErrs(errs, "public")
		f.Summary = localeSummary(l, f.Errs)
		a.renderLocaleEdit(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	a.audit(r, AuditSettingsUpdated, "locale:"+e.Tag, map[string]any{"op": "update", "changed": postedFields(r, "name", "segment", "countries", "public")})
	a.flashT(w, r, "success", msgLocalesSaved, i18n.A("name", localeDisplayName(e.Tag)))
	http.Redirect(w, r, a.url("settings", "locales"), http.StatusSeeOther)
}

// removeLocaleWarning is what removing a locale does, shown before it happens.
func removeLocaleWarning(l i18n.Localizer, tag string) string {
	return l.T(msgLocalesRemoveWarning, i18n.A("name", localeDisplayName(tag)))
}

// removableLocale finds the locale of the request and refuses the two that
// cannot go: the default locale, and the one search engines are pointed at.
func (a *Admin) removableLocale(w http.ResponseWriter, r *http.Request) (*siteconfig.Config, int, bool) {
	cfg, i, ok := a.localeIndex(w, r)
	if !ok {
		return nil, 0, false
	}
	tag := cfg.Locales[i].Tag
	switch l := a.requestLocalizer(r); {
	case tag == localeSetOf(cfg).Default():
		a.errorT(w, r, http.StatusUnprocessableEntity, msgLocalesNotRemoved, msgLocalesRemoveDefaultRefused, i18n.A("place", settingsPlace(l, msgSetNavGeneral)))
	case tag == cfg.XDefaultLocale:
		a.errorT(w, r, http.StatusUnprocessableEntity, msgLocalesNotRemoved, msgLocalesRemoveXDefaultRefused, i18n.A("name", localeDisplayName(tag)), i18n.A("place", l.T(msgSetTabLocaleAddresses)))
	default:
		return cfg, i, true
	}
	return nil, 0, false
}

func (a *Admin) handleLocaleRemoveConfirm(w http.ResponseWriter, r *http.Request) {
	cfg, i, ok := a.removableLocale(w, r)
	if !ok {
		return
	}
	tag := cfg.Locales[i].Tag
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgLocalesRemoveTitle, i18n.A("name", localeDisplayName(tag))), Label: l.T(msgLocalesRemoveLocale), Danger: true, Message: removeLocaleWarning(l, tag),
		Post: a.url("settings", "locales", "remove", tag), Back: a.url("settings", "locales"),
	})
}

// handleLocaleRemove drops the locale from the list. When only the default
// would be left it stores an empty list: the site becomes single-locale.
func (a *Admin) handleLocaleRemove(w http.ResponseWriter, r *http.Request) {
	cfg, i, ok := a.removableLocale(w, r)
	if !ok {
		return
	}
	tag := cfg.Locales[i].Tag
	entries := slices.Delete(slices.Clone(cfg.Locales), i, i+1)
	if len(entries) < 2 {
		entries = nil
	}
	a.saveLocaleList(w, r, cfg, entries, a.T(r, msgLocalesRemoved, i18n.A("name", localeDisplayName(tag))), "locale:"+tag, map[string]any{"op": "remove"})
}

// addressesData is the Addresses and search engines tab.
type addressesData struct {
	Default       string
	PrefixAll     bool
	XDefault      []ui.Option
	SitemapNaming []ui.Option
	Errs          map[string]string
	Summary       []ui.FieldError
	Multi         bool
	Empty         ui.Empty
	// Place names Settings > General in the reader's language.
	Place string
}

// sitemapNamingOptions offers the two sitemap file layouts.
func sitemapNamingOptions(l i18n.Localizer, current string) []ui.Option {
	return []ui.Option{
		{Value: "group", Label: l.T(msgLocalesNamingGroup), Selected: current == "group"},
		{Value: "legacy", Label: l.T(msgLocalesNamingLegacy), Selected: current == "legacy"},
	}
}

// xDefaultOptions offers Automatic and every public locale, never a hidden one.
func xDefaultOptions(l i18n.Localizer, cfg *siteconfig.Config, current string) []ui.Option {
	out := []ui.Option{{Value: "", Label: l.T(msgLocalesXDefaultAutomatic), Selected: current == ""}}
	for _, e := range cfg.Locales {
		if !e.Hidden {
			out = append(out, ui.Option{Value: e.Tag, Label: localeDisplayName(e.Tag) + " (" + e.Tag + ")", Selected: e.Tag == current})
		}
	}
	return out
}

func (a *Admin) renderAddresses(w http.ResponseWriter, r *http.Request, status int, cfg *siteconfig.Config, prefixAll bool, xdef, naming string, errs map[string]string) {
	l := a.requestLocalizer(r)
	d := addressesData{
		Default: localeDisplayName(localeSetOf(cfg).Default()), PrefixAll: prefixAll, XDefault: xDefaultOptions(l, cfg, xdef), SitemapNaming: sitemapNamingOptions(l, naming),
		Errs: errs, Multi: len(cfg.Locales) > 1, Place: settingsPlace(l, msgSetNavGeneral),
		Empty: ui.Empty{Icon: "globe", Title: l.T(msgLocalesAddressesEmptyHead),
			Body:    l.T(msgLocalesAddressesEmptyBody),
			Actions: []ui.Button{{Label: l.T(msgLocalesAddTitle), Variant: "primary", Href: a.url("settings", "locales", "new")}}},
	}
	for _, k := range []struct{ key, id string }{{"locales", msgLocalesSegment}, {"xdefault", msgLocalesXDefault}, {"sitemap_naming", msgLocalesSitemapNaming}} {
		if m := errs[k.key]; m != "" {
			d.Summary = append(d.Summary, ui.FieldError{ID: "locale-" + k.key, Label: l.T(k.id), Message: m})
		}
	}
	v := a.newViewT(w, r, msgSetTabLocaleAddresses)
	v.Section, v.Tab = "locales", "locale-addresses"
	v.Data = d
	a.Render(w, r, status, "settings/locales-addresses", v)
}

func (a *Admin) handleAddresses(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	a.renderAddresses(w, r, http.StatusOK, cfg, cfg.PrefixAll, cfg.XDefaultLocale, cmp.Or(cfg.SitemapNaming, "group"), nil)
}

// handleAddressesSave stores the two flags with the stored locales unchanged,
// so hidden flags and names survive.
func (a *Admin) handleAddressesSave(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	if len(cfg.Locales) < 2 {
		a.errorT(w, r, http.StatusUnprocessableEntity, msgLocalesNotSaved, msgLocalesAddressesSecond)
		return
	}
	prefixAll, xdef := r.PostFormValue("prefix_all") == "true", strings.TrimSpace(r.PostFormValue("xdefault"))
	naming := strings.TrimSpace(r.PostFormValue("sitemap_naming"))
	if naming == "" {
		naming = cmp.Or(cfg.SitemapNaming, "group")
	}
	if naming != "group" && naming != "legacy" {
		a.renderAddresses(w, r, http.StatusUnprocessableEntity, cfg, prefixAll, xdef, naming, map[string]string{"sitemap_naming": a.T(r, msgLocalesNamingChoose)})
		return
	}
	errs, err := a.saveLocales(r.Context(), cfg, cfg.Locales, prefixAll, xdef, &naming)
	if err != nil {
		a.logger().Error("save addresses failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralSaveFail)
		return
	}
	if len(errs) > 0 {
		a.renderAddresses(w, r, http.StatusUnprocessableEntity, cfg, prefixAll, xdef, naming, errs)
		return
	}
	a.audit(r, AuditSettingsUpdated, "addresses", map[string]any{"changed": changedFields(
		settingChange{"prefix_all", strconv.FormatBool(cfg.PrefixAll), strconv.FormatBool(prefixAll)},
		settingChange{"xdefault", cfg.XDefaultLocale, xdef},
		settingChange{"sitemap_naming", cmp.Or(cfg.SitemapNaming, "group"), naming})})
	a.flashT(w, r, "success", msgLocalesAddressesSaved)
	http.Redirect(w, r, a.url("settings", "locales", "addresses"), http.StatusSeeOther)
}
