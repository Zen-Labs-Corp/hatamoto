package admin

import (
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

const (
	localeTextsPath = "/settings/locales/texts"
	// localeTextsForm is the id of the form and the prefix of its control ids.
	localeTextsForm = "locale-texts"
	// localeTextsField prefixes the name of each posted text (the key follows).
	localeTextsField = "t_"
)

type localeTextsData struct {
	Summary []ui.FieldError
	Actions []ui.Button
	// Multi shows the locale tabs.
	Multi  bool
	Tabs   []ui.Tab
	Tag    string
	Action string
	Table  ui.Table
}

// textRow is one editable key of a locale.
type textRow struct{ Key, ID, Form, English string }

// textRows lists the editable keys of tag: a plain entry gives one row, a
// plural entry one row per plural form of tag, the bare id for "other".
func textRows(cat *i18n.Catalog, tag string) []textRow {
	var rows []textRow
	for _, e := range cat.Entries() {
		if len(e.Plural) == 0 {
			rows = append(rows, textRow{Key: e.ID, ID: e.ID, Form: "other", English: e.Text})
			continue
		}
		forms := i18n.PluralForms(tag)
		// other first, as the bare id
		forms = append([]string{"other"}, slices.DeleteFunc(slices.Clone(forms), func(f string) bool { return f == "other" })...)
		for _, f := range forms {
			english := e.Text
			if t, ok := e.Plural[f]; ok && f != "other" {
				english = t
			}
			rows = append(rows, textRow{Key: i18n.Key(e.ID, f), ID: e.ID, Form: f, English: english})
		}
	}
	return rows
}

// rowLabel is a key read as words: "core.x:few" is "core.x (few)".
func rowLabel(key string) string {
	id, form := i18n.SplitKey(key)
	if form == "other" {
		return id
	}
	return id + " (" + form + ")"
}

// localeTextsCtx is what both handlers need: the store, its catalog and the
// configured locales.
type localeTextsCtx struct {
	store   I18nOverrides
	cat     *i18n.Catalog
	entries []siteconfig.LocaleEntry
	defTag  string
	multi   bool
}

func (a *Admin) localeTextsContext(w http.ResponseWriter, r *http.Request) (*localeTextsCtx, bool) {
	if a.deps.I18n == nil || a.deps.Site == nil {
		a.unavailable(w, r, "Language texts")
		return nil, false
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.logger().Error("language texts", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language texts could not be loaded.")
		return nil, false
	}
	entries, err := localeEntries(cfg)
	if err != nil {
		a.logger().Error("language texts locales", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The site's locales could not be read.")
		return nil, false
	}
	return &localeTextsCtx{
		store:   a.deps.I18n,
		cat:     a.deps.I18n.Catalog(),
		entries: entries,
		defTag:  defaultTag(cfg, entries),
		multi:   localeSetOf(cfg).Multi(),
	}, true
}

// has reports whether tag is a configured locale (hidden ones included).
func (c *localeTextsCtx) has(tag string) bool {
	return slices.ContainsFunc(c.entries, func(e siteconfig.LocaleEntry) bool { return e.Tag == tag })
}

// pick is the locale a page opens on: a configured ?locale=, else the first
// locale that is not the default, else the default.
func (c *localeTextsCtx) pick(want string) string {
	if c.has(want) {
		return want
	}
	for _, e := range c.entries {
		if e.Tag != c.defTag {
			return e.Tag
		}
	}
	return c.defTag
}

func (a *Admin) handleLocaleTexts(w http.ResponseWriter, r *http.Request) {
	c, ok := a.localeTextsContext(w, r)
	if !ok {
		return
	}
	tag := c.pick(r.URL.Query().Get("locale"))
	stored, err := c.store.List(r.Context(), tag)
	if err != nil {
		a.logger().Error("language texts list", "err", logLine(err))
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language texts could not be loaded.")
		return
	}
	a.renderLocaleTexts(w, r, http.StatusOK, c, tag, stored, stored, nil)
}

func (a *Admin) handleLocaleTextsSave(w http.ResponseWriter, r *http.Request) {
	c, ok := a.localeTextsContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil { // a cut-off body must not read as a partial save
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read. Nothing was saved.")
		return
	}
	tag := r.PostForm.Get("locale")
	if !c.has(tag) {
		def := c.pick("")
		stored, _ := c.store.List(r.Context(), def)
		a.renderLocaleTexts(w, r, http.StatusUnprocessableEntity, c, def, stored, stored,
			[]ui.FieldError{{ID: localeTextsForm, Label: "Locale", Message: "That locale is not configured on this site."}})
		return
	}
	stored, err := c.store.List(r.Context(), tag)
	if err != nil {
		a.logger().Error("language texts list", "err", logLine(err))
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language texts could not be loaded.")
		return
	}
	byKey := map[string]textRow{}
	for _, row := range textRows(c.cat, tag) {
		byKey[row.Key] = row
	}
	posted := map[string]string{} // edited rows only
	origs := map[string]string{}
	set := map[string]string{}
	var clear []string
	var errs []ui.FieldError
	for name, vals := range r.PostForm {
		key, found := strings.CutPrefix(name, localeTextsField)
		if !found || len(vals) == 0 {
			continue
		}
		id := localeTextsForm + "-" + name
		row, known := byKey[key]
		if !known {
			errs = append(errs, ui.FieldError{ID: id, Label: key, Message: "This is not a core text of this version."})
			continue
		}
		text := strings.TrimSpace(vals[0])
		if orig, carried := r.PostForm["orig_"+name]; carried && len(orig) > 0 {
			if text == strings.TrimSpace(orig[0]) {
				continue // untouched: a stale page must not revert it
			}
			origs[key] = strings.TrimSpace(orig[0]) // a refused page keeps the baseline the owner edited from
			posted[key] = text
			if stored[key] != origs[key] && stored[key] != text {
				errs = append(errs, ui.FieldError{ID: id, Label: rowLabel(key), Message: "This text was changed by someone else since you opened the page. Nothing was saved; reload and try again."})
				continue
			}
		}
		posted[key] = text
		if text == "" || text == row.English {
			if _, has := stored[key]; has {
				clear = append(clear, key)
			}
			continue
		}
		entry, _ := c.cat.Lookup(row.ID)
		err := i18n.ValidText(text)
		if err == nil {
			err = i18n.CheckPlaceholders(entry.Text, text, len(entry.Plural) > 0 && row.Form != "other")
		}
		if err == nil {
			err = c.cat.CheckOverride(key, text)
		}
		if err != nil {
			errs = append(errs, ui.FieldError{ID: id, Label: rowLabel(key), Message: sentence(err.Error())})
			continue
		}
		if text != stored[key] {
			set[key] = text
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].ID < errs[j].ID })
	if len(errs) > 0 {
		values := map[string]string{}
		for k, v := range stored {
			values[k] = v
		}
		for k, v := range posted {
			values[k] = v
		}
		bases := map[string]string{}
		for k, v := range stored {
			bases[k] = v
		}
		for k, v := range origs {
			bases[k] = v
		}
		a.renderLocaleTexts(w, r, http.StatusUnprocessableEntity, c, tag, values, bases, errs)
		return
	}
	back := a.adminPath + localeTextsPath + "?locale=" + url.QueryEscape(tag)
	if len(set) == 0 && len(clear) == 0 {
		a.SetFlash(w, r, "success", "No changes to save.")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	slices.Sort(clear)
	if err := c.store.Apply(r.Context(), tag, set, clear); err != nil {
		a.logger().Error("language texts save", "err", logLine(err))
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language texts could not be saved.")
		return
	}
	// Counts only: the owner's text stays out of the audit log.
	a.audit(r, "i18n.texts", tag, map[string]any{"set": len(set), "cleared": len(clear)})
	a.invalidate(r.Context())
	a.SetFlash(w, r, "success", "Language texts saved.")
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// renderLocaleTexts shows the table of tag. values are the field values (the
// posted ones after a refusal), stored the saved overrides.
func (a *Admin) renderLocaleTexts(w http.ResponseWriter, r *http.Request, status int, c *localeTextsCtx, tag string, values, stored map[string]string, errs []ui.FieldError) {
	locale := localeDisplayName(tag)
	d := localeTextsData{
		Summary: errs,
		Actions: []ui.Button{{Label: "Import catalog file", Href: a.adminPath + localeTextsPath + "/import?locale=" + url.QueryEscape(tag), Icon: "upload"}},
		Multi:   c.multi,
		Tag:     tag,
		Action:  a.adminPath + localeTextsPath,
	}
	if c.multi {
		for _, e := range c.entries {
			d.Tabs = append(d.Tabs, ui.Tab{
				Label:  localeDisplayName(e.Tag),
				Href:   a.adminPath + localeTextsPath + "?locale=" + url.QueryEscape(e.Tag),
				Active: e.Tag == tag,
			})
		}
	}
	d.Table = ui.Table{
		ID:      "locale-texts-table",
		Caption: "Core text for " + locale,
		Columns: []ui.Col{
			{Key: "id", Label: "ID", Role: "plain"},
			{Key: "english", Label: "English", Role: "plain"},
			{Key: "text", Label: locale, Role: "title"},
		},
	}
	cellErr := map[string]string{}
	for _, e := range errs {
		cellErr[e.ID] = e.Message
	}
	for _, row := range textRows(c.cat, tag) {
		name := localeTextsField + row.Key
		d.Table.Rows = append(d.Table.Rows, ui.Row{
			ID:    row.Key,
			Label: rowLabel(row.Key),
			Cells: []ui.Cell{
				{Text: row.Key, Mono: true},
				{Text: row.English},
				{Edit: &ui.EditCell{Name: name, Value: values[row.Key], Orig: stored[row.Key], Placeholder: row.English, Control: "text", Form: localeTextsForm,
					Label: locale + ": " + rowLabel(row.Key), Error: cellErr[localeTextsForm+"-"+name]}},
			},
		})
	}
	v := a.NewView(w, r, "Language texts")
	v.Section, v.Tab = "locales", "locale-texts"
	v.Data = d
	a.Render(w, r, status, "settings/locale-texts", v)
}

// logLine strips line breaks from an error that may embed a request value so
// it cannot forge log lines.
func logLine(err error) string {
	s := strings.ReplaceAll(err.Error(), "\n", "")
	return strings.ReplaceAll(s, "\r", "")
}
