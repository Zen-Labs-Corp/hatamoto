package admin

import (
	"encoding/json/jsontext"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/themestrings"
)

const (
	themeStringsPath = "/theme/strings"
	// themeStringsForm is the id of the form and the prefix of its control ids.
	themeStringsForm = "theme-strings"
	// themeStringsField prefixes the name of each posted text (the key follows).
	themeStringsField = "s_"
)

func (a *Admin) mountThemeStrings(owner *httpx.Group) {
	owner.HandleFunc("GET "+themeStringsPath, a.handleThemeStrings)
	owner.HandleFunc("POST "+themeStringsPath, a.handleThemeStringsSave)
}

type themeStringsData struct {
	Summary []ui.FieldError
	Theme   string
	// Multi shows the locale tabs.
	Multi  bool
	Tabs   []ui.Tab
	Tag    string
	Locale string
	Action string
	// Empty is set when the theme declares no strings.
	Empty bool
	Table ui.Table
	// Branch is set only when the request works on a branch: the form's item tokens and the texts changed there.
	Branch *themeBranchView
}

// themeStringsCtx is what both handlers need: the site, the active theme and
// the strings it declares, and the configured locales.
type themeStringsCtx struct {
	theme   string
	decl    themestrings.Decl
	entries []siteconfig.LocaleEntry
	defTag  string
	multi   bool
	// stored is what the page shows: the live texts, or on a branch the texts with the branch's changes applied.
	stored themestrings.Overrides
	// live is what the live site stores; the branch changes are compared with it.
	live themestrings.Overrides
	// view is the branch view, nil off a branch.
	view *branchSettingsView
}

func (a *Admin) themeStringsContext(w http.ResponseWriter, r *http.Request) (*themeStringsCtx, bool) {
	if a.deps.Site == nil || a.deps.Growth.Packages == nil {
		a.unavailable(w, r, "Theme strings")
		return nil, false
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.logger().Error("theme strings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The theme strings could not be loaded.")
		return nil, false
	}
	eff, view, err := a.branchSiteConfig(r.Context(), cfg)
	if err != nil {
		a.logger().Error("theme strings branch", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The theme strings could not be loaded.")
		return nil, false
	}
	entries, err := localeEntries(cfg)
	if err != nil {
		a.logger().Error("theme strings locales", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The site's locales could not be read.")
		return nil, false
	}
	pk := a.deps.Growth.Packages
	theme := "default"
	if themes, err := pk.Themes(r.Context()); err == nil {
		for _, t := range themes {
			if t.Active {
				theme = t.Name
			}
		}
	}
	decl, _ := pk.ThemeStrings(r.Context(), theme)
	return &themeStringsCtx{
		theme:   theme,
		decl:    decl,
		entries: entries,
		defTag:  defaultTag(cfg, entries),
		multi:   localeSetOf(cfg).Multi(),
		stored:  themestrings.ParseOverrides(eff.ThemeExtra),
		live:    themestrings.ParseOverrides(cfg.ThemeExtra),
		view:    view,
	}, true
}

// has reports whether tag is a configured locale (hidden ones included).
func (c *themeStringsCtx) has(tag string) bool {
	for _, e := range c.entries {
		if e.Tag == tag {
			return true
		}
	}
	return false
}

func (a *Admin) handleThemeStrings(w http.ResponseWriter, r *http.Request) {
	c, ok := a.themeStringsContext(w, r)
	if !ok {
		return
	}
	tag := r.URL.Query().Get("locale")
	if !c.has(tag) || !c.multi {
		tag = c.defTag
	}
	a.renderThemeStrings(w, r, http.StatusOK, c, tag, c.stored.For(c.theme, tag), nil)
}

func (a *Admin) handleThemeStringsSave(w http.ResponseWriter, r *http.Request) {
	c, ok := a.themeStringsContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil { // a cut-off body would read as "clear every string"
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read. Nothing was saved.")
		return
	}
	tag := r.PostForm.Get("locale")
	if branchFrom(r.Context()) != nil && c.has(tag) {
		back := a.adminPath + themeStringsPath + "?locale=" + url.QueryEscape(tag)
		if a.resetSetting(w, r, authz.ActionThemeManage, changeset.KindSiteSettings, changeset.SettingObjectSite, back) {
			return
		}
	}
	if !c.has(tag) {
		a.renderThemeStrings(w, r, http.StatusUnprocessableEntity, c, c.defTag, c.stored.For(c.theme, c.defTag),
			[]ui.FieldError{{ID: themeStringsForm, Label: "Locale", Message: "That locale is not configured on this site."}})
		return
	}
	posted := map[string]string{}
	var errs []ui.FieldError
	for name, vals := range r.PostForm {
		key, found := strings.CutPrefix(name, themeStringsField)
		if !found || len(vals) == 0 {
			continue
		}
		id := themeStringsForm + "-" + name
		if _, declared := c.decl[key]; !declared {
			errs = append(errs, ui.FieldError{ID: id, Label: key, Message: "The theme does not declare this string."})
			continue
		}
		text := strings.TrimSpace(vals[0])
		if text == "" {
			continue
		}
		posted[key] = text
		if err := themestrings.ValidText(text); err != nil {
			errs = append(errs, ui.FieldError{ID: id, Label: themeStringLabel(key), Message: err.Error()})
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].ID < errs[j].ID })
	if len(errs) > 0 {
		a.renderThemeStrings(w, r, http.StatusUnprocessableEntity, c, tag, posted, errs)
		return
	}

	if branchFrom(r.Context()) != nil {
		a.saveThemeStringsOnBranch(w, r, c, tag, posted)
		return
	}

	// Replace this theme's texts for the tag; other themes, other locales and
	// stored keys the theme no longer declares stay as they are. The whole
	// document is written back, so two owners saving at once can lose one save.
	doc := c.stored
	if doc == nil {
		doc = themestrings.Overrides{}
	}
	if doc[c.theme] == nil {
		doc[c.theme] = map[string]map[string]string{}
	}
	next := map[string]string{}
	cleared := 0
	for k, v := range doc[c.theme][tag] {
		if _, declared := c.decl[k]; declared {
			if _, kept := posted[k]; !kept && v != "" {
				cleared++
			}
			continue
		}
		next[k] = v
	}
	for k, v := range posted {
		next[k] = v
	}
	if len(next) == 0 {
		delete(doc[c.theme], tag)
	} else {
		doc[c.theme][tag] = next
	}
	if len(doc[c.theme]) == 0 {
		delete(doc, c.theme)
	}
	raw, err := jsonx.Marshal(doc, jsonx.HTMLSafe)
	if err == nil {
		err = a.deps.Site.PatchThemeExtra(r.Context(), themestrings.ExtraKey, raw)
	}
	if err != nil {
		a.logger().Error("theme strings save", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The theme strings could not be saved.")
		return
	}
	// Counts only: the owner's text stays out of the audit log.
	a.audit(r, "theme.strings", c.theme, map[string]any{"locale": tag, "set": len(posted), "cleared": cleared})
	a.invalidate(r.Context())
	a.SetFlash(w, r, "success", "Theme strings saved.")
	http.Redirect(w, r, a.adminPath+themeStringsPath+"?locale="+url.QueryEscape(tag), http.StatusSeeOther)
}

// themeStringPath is the site settings key of the override text of key for the theme and locale tag.
func themeStringPath(theme, tag, key string) string {
	return "theme_extra." + themestrings.ExtraKey + "." + theme + "." + tag + "." + key
}

// saveThemeStringsOnBranch stages each declared string of the tag whose text differs from what the branch shows as
// one site_settings item: a set text is an upsert, a cleared one a delete. A text equal to the live one drops the
// key's item. posted holds the non-blank texts; the whole document is never written, and stored keys the theme no
// longer declares are never touched.
func (a *Admin) saveThemeStringsOnBranch(w http.ResponseWriter, r *http.Request, c *themeStringsCtx, tag string, posted map[string]string) {
	keys := make([]string, 0, len(c.decl))
	for k := range c.decl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	shown, live := c.stored.For(c.theme, tag), c.live.For(c.theme, tag)
	var changes []branchSetting
	liveVals := map[string]jsontext.Value{}
	for _, k := range keys {
		if posted[k] == shown[k] {
			continue
		}
		path := themeStringPath(c.theme, tag, k)
		change := branchSetting{Path: path}
		switch {
		case posted[k] == "" && live[k] == "":
			change.Value = jsontext.Value("null") // equal to live (no text): drops the item
		case posted[k] == "":
			change.Delete = true
		default:
			change.Value, _ = jsonx.Marshal(posted[k])
		}
		if live[k] != "" {
			liveVals[path], _ = jsonx.Marshal(live[k])
		}
		changes = append(changes, change)
	}
	if a.stageSettings(w, r, authz.ActionThemeManage, changeset.KindSiteSettings, changeset.SettingObjectSite, liveVals, changes) {
		return
	}
	a.flashT(w, r, "success", msgSavedToBranch)
	http.Redirect(w, r, a.adminPath+themeStringsPath+"?locale="+url.QueryEscape(tag), http.StatusSeeOther)
}

// themeStringLabel is a key read as words: "pager_next" is "pager next".
func themeStringLabel(key string) string { return strings.ReplaceAll(key, "_", " ") }

func (a *Admin) renderThemeStrings(w http.ResponseWriter, r *http.Request, status int, c *themeStringsCtx, tag string, values map[string]string, errs []ui.FieldError) {
	locale := localeDisplayName(tag)
	d := themeStringsData{
		Summary: errs,
		Theme:   c.theme,
		Multi:   c.multi,
		Tag:     tag,
		Locale:  locale,
		Action:  a.adminPath + themeStringsPath,
		Empty:   len(c.decl) == 0,
	}
	if c.multi {
		for _, e := range c.entries {
			d.Tabs = append(d.Tabs, ui.Tab{
				Label:  localeDisplayName(e.Tag),
				Href:   a.adminPath + themeStringsPath + "?locale=" + url.QueryEscape(e.Tag),
				Active: e.Tag == tag,
			})
		}
	}
	keys := make([]string, 0, len(c.decl))
	for k := range c.decl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	changed := map[string]bool{}
	if c.view != nil {
		d.Branch = &themeBranchView{Items: c.view.Items}
		for _, k := range keys {
			if ch, ok := c.view.Changed[themeStringPath(c.theme, tag, k)]; ok {
				changed[k] = true
				d.Branch.Changed = append(d.Branch.Changed, themeBranchChange{Path: themeStringPath(c.theme, tag, k), Label: themeStringLabel(k), Live: ch.Live})
			}
		}
	}
	d.Table = ui.Table{
		ID:      "theme-strings-table",
		Caption: "Strings of the " + c.theme + " theme",
		Columns: []ui.Col{
			{Key: "key", Label: "Where", Role: "plain"},
			{Key: "default", Label: "Theme default", Role: "plain"},
			{Key: "text", Label: locale, Role: "title"},
		},
	}
	cellErr := map[string]string{}
	for _, e := range errs {
		cellErr[e.ID] = e.Message
	}
	for _, k := range keys {
		name := themeStringsField + k
		text := values[k]
		keyCell := ui.Cell{Text: k, Mono: true}
		if changed[k] {
			keyCell.Tag = &ui.Badge{Label: a.T(r, msgSettingChanged), Kind: "info"}
		}
		d.Table.Rows = append(d.Table.Rows, ui.Row{
			ID:    k,
			Label: themeStringLabel(k),
			Cells: []ui.Cell{
				keyCell,
				{Text: c.decl[k]},
				{Edit: &ui.EditCell{Name: name, Value: text, Orig: text, Control: "text", Form: themeStringsForm,
					Label: locale + ": " + themeStringLabel(k), Error: cellErr[themeStringsForm+"-"+name]}},
			},
		})
	}
	v := a.NewView(w, r, "Theme strings")
	v.Section, v.Tab = "theme-strings", "theme-strings"
	v.Data = d
	a.Render(w, r, status, "settings/theme-strings", v)
}
