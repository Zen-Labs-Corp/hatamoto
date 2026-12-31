package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// mountThemes registers the Themes page (it replaces the Next theme screen).
// Browsing, installing, activating and settings are owner only; previewing is
// also open to editors.
func (a *Admin) mountThemes(authed *httpx.Group) {
	owner := authed.Group("", a.RequireCan(authz.ActionThemeManage))
	owner.HandleFunc("GET /theme/themes", a.handleThemes)
	a.mountThemeBrowse(owner)
	owner.HandleFunc("POST /theme/themes/fetch", a.handleThemeFetch)
	owner.HandleFunc("GET /theme/colours", a.handleDesignForm)
	owner.HandleFunc("POST /theme/colours", a.handleDesignSave)
	a.mountFonts(owner)
	owner.HandleFunc("GET "+additionalCSSPath, a.handleAdditionalCSS)
	owner.HandleFunc("POST "+additionalCSSPath, a.handleAdditionalCSSSave)
	owner.HandleFunc("GET /theme/design-system", a.handleTokensForm)
	owner.HandleFunc("POST /theme/design-system", a.handleTokensSave)
	owner.HandleFunc("POST /theme/design-system/reset", a.handleTokensReset)
	owner.HandleFunc("GET /theme/parts", a.handlePartsForm)
	owner.HandleFunc("POST /theme/parts", a.handlePartsSave)
	owner.HandleFunc("GET /theme/presets", a.handlePresetsForm)
	owner.HandleFunc("POST /theme/presets", a.handlePresetsSave)
	owner.HandleFunc("POST /theme/presets/new", a.handlePresetAdd)
	owner.HandleFunc("GET /theme/presets/{name}/delete", a.handlePresetDeleteForm)
	owner.HandleFunc("POST /theme/presets/{name}/delete", a.handlePresetDelete)
	owner.HandleFunc("GET /theme/themes/{name}/activate", a.handleThemeActivateForm)
	owner.HandleFunc("POST /theme/themes/{name}/activate", a.handleThemeActivate)
	owner.HandleFunc("GET /theme/themes/{name}/versions/{sha}/activate", a.handleThemeVersionForm)
	owner.HandleFunc("POST /theme/themes/{name}/versions/{sha}/activate", a.handleThemeVersionActivate)
	owner.HandleFunc("GET /theme/themes/{name}/settings", a.handleThemeSettings)
	owner.HandleFunc("POST /theme/themes/{name}/settings", a.handleThemeSettingsSave)
	owner.HandleFunc("GET /theme/themes/{name}/uninstall", a.handleThemeUninstallForm)
	owner.HandleFunc("POST /theme/themes/{name}/uninstall", a.handleThemeUninstall)
	both := authed.Group("", a.RequireCan(authz.ActionThemePreview))
	both.HandleFunc("GET /preview/theme/{name}", a.handleThemePreview)
}

// themeCard is a theme with the colour strip of its card. Palette always has
// five blocks; Hex is empty when the theme has no colour data, and the block is
// then neutral.
type themeCard struct {
	ThemeInfo
	Palette []themeSwatch
	// Versions is the Versions disclosure (nil: fewer than two kept versions).
	Versions *themeVersionsView
}

type themeSwatch struct {
	Hex string
	X   int // left edge on the 100 wide strip
}

// themePalette is the strip of the live theme: the site's brand colours,
// which the live theme applies. A theme manifest carries no colours, so every
// other theme gets neutral blocks.
func themePalette(t ThemeInfo, cfg *siteconfig.Config) []themeSwatch {
	out := make([]themeSwatch, 5)
	for i := range out {
		out[i].X = i * 20
	}
	if !t.Active || cfg == nil {
		return out
	}
	f := designFrom(cfg)
	colours := []string{f.Primary, f.Secondary, f.Accent, f.Background, f.Text}
	for _, c := range colours {
		if !hexColour.MatchString(c) {
			return out // a half-filled strip would mislead
		}
	}
	for i, c := range colours {
		out[i].Hex = c
	}
	return out
}

type themesPage struct {
	Themes        []themeCard
	AllowUnsigned bool
	// Developer is set while developer packages are allowed: the page says so
	// and offers Turn off.
	Developer bool
	// Actions are the header's Browse themes link and Upload theme button (opens the dialog).
	Actions []ui.Button
	// LookURL opens the Pick your look step of the newest import that matched a design,
	// LookTheme names the old site's theme. Both are empty when there is none.
	LookURL, LookTheme string
}

// latestLookRun finds the newest finished import with a design profile, so the Themes page
// can offer its matched look again. It reads nothing when the owner may not run imports.
func (a *Admin) latestLookRun(ctx context.Context) (url, theme string) {
	if a.deps.Import == nil || !a.can(ctx, authz.ActionImportRun) {
		return "", ""
	}
	runs, err := a.deps.Import.Recent(ctx, 10)
	if err != nil {
		a.logger().Error("list imports for the matched look failed", "err", err)
		return "", ""
	}
	for _, r := range runs {
		if r.Status != importjob.StatusCompleted {
			continue
		}
		full, err := a.deps.Import.Get(ctx, r.ID)
		if err == nil && full.Result != nil && full.Result.Design != nil {
			return a.runURL(r.ID) + "/look", full.Result.Design.Profile.Theme
		}
	}
	return "", ""
}

func (a *Admin) handleThemes(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	themes, err := pk.Themes(r.Context())
	if err != nil {
		a.logger().Error("list themes failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The themes could not be listed.")
		return
	}
	cfg, _ := a.loadSite(r.Context())
	cards := make([]themeCard, len(themes))
	for i, t := range themes {
		cards[i] = themeCard{ThemeInfo: t, Palette: themePalette(t, cfg)}
		if !t.Builtin {
			cards[i].Versions = a.themeVersions(r, pk, t.Name)
		}
	}
	d := themesPage{Themes: cards, AllowUnsigned: pk.AllowUnsigned(r.Context()), Developer: pk.AllowDeveloper(r.Context()),
		Actions: []ui.Button{
			{Label: "Upload theme", Href: a.adminPath + "/plugins/upload?for=theme", Icon: "upload", Attrs: map[string]string{"data-hm-open": "upload-pkg"}},
			{Label: "Browse themes", Href: a.adminPath + "/theme/browse", Variant: "primary", Icon: "search"},
		}}
	d.LookURL, d.LookTheme = a.latestLookRun(r.Context())
	v := a.NewView(w, r, "Theme")
	v.Section, v.Tab = "themes", "themes"
	v.Data = d
	a.Render(w, r, http.StatusOK, "settings/theme", v)
}

// handleThemeFetch installs (or updates) a registry theme. A theme asks for no
// permissions, so there is no prompt; it stays inactive until activated.
func (a *Admin) handleThemeFetch(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name := r.PostFormValue("name")
	data, err := pk.Fetch(r.Context(), "theme", name)
	var sum PackageSummary
	if err == nil {
		sum, err = pk.Inspect(r.Context(), data)
	}
	if err != nil {
		a.refused(w, r, err, a.adminPath+"/theme/themes", "Back to themes")
		return
	}
	a.installTheme(w, r, pk, data, "registry", sum)
}

// handleThemePreview sends the signed-in owner or editor to the public site
// rendered with the theme.
func (a *Admin) handleThemePreview(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	http.Redirect(w, r, pk.PreviewURL(r.PathValue("name")), http.StatusSeeOther)
}

// ---- activation ----

type activateData struct {
	Name    string
	Builtin bool
	Missing []MissingSection
}

func (a *Admin) handleThemeActivateForm(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	missing, err := pk.MissingSections(r.Context(), name)
	if err != nil {
		a.ErrorBack(w, r, http.StatusNotFound, "Theme not found", "That theme is not installed.", a.adminPath+"/theme/themes", "Back to themes")
		return
	}
	v := a.NewView(w, r, "Activate "+name)
	v.Crumbs = a.areaCrumbs("themes", Crumb{Label: name})
	v.Data = activateData{Name: name, Builtin: name == "default", Missing: missing}
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "settings/themeactivate", v)
}

func (a *Admin) handleThemeActivate(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := pk.Activate(r.Context(), name); err != nil {
		a.refused(w, r, err, a.adminPath+"/theme/themes", "Back to themes")
		return
	}
	a.invalidate(r.Context())
	a.SetFlash(w, r, "success", "Theme "+name+" is now live.")
	http.Redirect(w, r, a.adminPath+"/theme/themes", http.StatusSeeOther)
}

func (a *Admin) handleThemeUninstallForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.packageAdmin(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	a.renderConfirm(w, r, confirmData{Title: "Uninstall " + name + "?", Message: "The theme and its settings are removed. Your content is not touched. An active theme cannot be removed: activate another one first.",
		Post: a.adminPath + "/theme/themes/" + name + "/uninstall", Label: "Uninstall", Back: a.adminPath + "/theme/themes", Danger: true})
}

func (a *Admin) handleThemeUninstall(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := pk.Uninstall(r.Context(), "theme", name, false, false); err != nil {
		if errors.Is(err, ErrThemeActive) {
			a.ErrorBack(w, r, http.StatusConflict, "Theme is active", "Activate another theme first, then uninstall this one.", a.adminPath+"/theme/themes", "Back to themes")
			return
		}
		a.logger().Error("uninstall theme failed", "theme", name, "err", err)
		a.ErrorBack(w, r, http.StatusNotFound, "Not uninstalled", "That theme is not installed.", a.adminPath+"/theme/themes", "Back to themes")
		return
	}
	a.SetFlash(w, r, "success", "Theme "+name+" was uninstalled.")
	http.Redirect(w, r, a.adminPath+"/theme/themes", http.StatusSeeOther)
}

// ---- theme settings (a schemaform from the theme's settings_schema) ----

type themeSettingsData struct {
	Name    string
	Form    template.HTML
	Summary []ui.FieldError
	// Branch is set only when the request works on a branch.
	Branch *themeBranchView
	// Actions is the header's History button.
	Actions []ui.Button
}

// themeBranchView is what the theme settings page adds on a branch.
type themeBranchView struct {
	// Items is the hm_branch_items JSON the form posts back.
	Items string
	// Inactive is set for a theme that is not the active one: only the active theme's settings can change on a branch.
	Inactive bool
	// Changed lists the keys changed on the branch, by key.
	Changed []themeBranchChange
}

// themeBranchChange is one theme setting changed on a branch.
type themeBranchChange struct {
	Path, Label, Live string
}

// activeThemeName is the name of the active theme, "" when it cannot be told.
func (a *Admin) activeThemeName(ctx context.Context, pk PackageAdmin) string {
	list, err := pk.Themes(ctx)
	if err != nil {
		a.logger().Warn("list themes for the branch settings failed", "err", err)
		return ""
	}
	for _, t := range list {
		if t.Active {
			return t.Name
		}
	}
	return ""
}

// themeBranchValues applies the branch's theme_settings items for name to live and returns the settings the branch
// shows and the view for the page. Off a branch it returns live and a nil view.
func (a *Admin) themeBranchValues(ctx context.Context, pk PackageAdmin, name string, live map[string]any) (map[string]any, *themeBranchView, error) {
	if branchFrom(ctx) == nil {
		return live, nil, nil
	}
	over, tokens, err := a.branchSettingItems(ctx, changeset.KindThemeSettings, name)
	if err != nil {
		return nil, nil, err
	}
	view := &themeBranchView{Items: tokens, Inactive: name != a.activeThemeName(ctx, pk)}
	eff := maps.Clone(live)
	paths := make([]string, 0, len(over))
	for path := range over {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		it := over[path]
		var p changeset.SettingPayload
		if it.Op != changeset.OpDelete {
			if err := jsonx.Unmarshal(it.Payload, &p, jsonx.StoredLoose); err != nil {
				return nil, nil, fmt.Errorf("failed to read the branch item: %w", err)
			}
		}
		var v any
		if len(p.Value) > 0 {
			if err := jsonx.Unmarshal(p.Value, &v, jsonx.StoredLoose); err != nil {
				return nil, nil, fmt.Errorf("failed to read the branch value of %s: %w", path, err)
			}
			eff[path] = v
		} else {
			delete(eff, path)
		}
		lv, _ := jsonx.Marshal(live[path])
		view.Changed = append(view.Changed, themeBranchChange{Path: path, Label: schemaform.Humanize(path), Live: settingText(lv)})
	}
	return eff, view, nil
}

func (a *Admin) renderThemeSettings(w http.ResponseWriter, r *http.Request, status int, name string, schema []byte, values map[string]any, errs schemaform.Errors, branchView *themeBranchView) {
	form, err := schemaform.Render(schema, values, schemaform.Options{Errors: errs})
	if err != nil {
		a.logger().Error("render theme settings form failed", "theme", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings form of this theme could not be built.")
		return
	}
	d := themeSettingsData{Name: name, Form: form, Branch: branchView}
	if b := a.historyButton(r.Context(), "theme", name); b != nil {
		d.Actions = []ui.Button{*b}
	}
	for path, msgs := range errs {
		for _, m := range msgs {
			d.Summary = append(d.Summary, ui.FieldError{ID: strings.ReplaceAll(path, ".", "-"), Label: schemaform.Humanize(path[strings.LastIndex(path, ".")+1:]), Message: m})
		}
	}
	v := a.NewView(w, r, "Settings of "+name)
	v.Crumbs = a.areaCrumbs("themes", Crumb{Label: name})
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "settings/themesettings", v)
}

func (a *Admin) themeSchema(w http.ResponseWriter, r *http.Request) (PackageAdmin, string, []byte, bool) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return nil, "", nil, false
	}
	name := r.PathValue("name")
	schema := pk.ThemeSettingsSchema(r.Context(), name)
	if len(schema) == 0 {
		a.ErrorBack(w, r, http.StatusNotFound, "No settings", "That theme is not installed or has no settings.", a.adminPath+"/theme/themes", "Back to themes")
		return nil, "", nil, false
	}
	return pk, name, schema, true
}

func (a *Admin) handleThemeSettings(w http.ResponseWriter, r *http.Request) {
	pk, name, schema, ok := a.themeSchema(w, r)
	if !ok {
		return
	}
	values, err := pk.ThemeSettings(r.Context(), name)
	if err != nil {
		a.logger().Error("load theme settings failed", "theme", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	values, view, err := a.themeBranchValues(r.Context(), pk, name, values)
	if err != nil {
		a.serverError(w, r, "failed to read the branch settings", err)
		return
	}
	a.renderThemeSettings(w, r, http.StatusOK, name, schema, values, nil, view)
}

func (a *Admin) handleThemeSettingsSave(w http.ResponseWriter, r *http.Request) {
	pk, name, schema, ok := a.themeSchema(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	onBranch := branchFrom(r.Context()) != nil
	back := a.adminPath + "/theme/themes/" + name + "/settings"
	if onBranch {
		if a.resetSetting(w, r, authz.ActionThemeManage, changeset.KindThemeSettings, name, back) {
			return
		}
		if name != a.activeThemeName(r.Context(), pk) {
			a.branchRefused(w, r, ErrBranchUnsupported)
			return
		}
	}
	live, err := pk.ThemeSettings(r.Context(), name)
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	prev, view, err := a.themeBranchValues(r.Context(), pk, name, live)
	if err != nil {
		a.serverError(w, r, "failed to read the branch settings", err)
		return
	}
	values, errs := schemaform.Decode(schema, r.PostForm, prev, schemaform.Options{})
	if schemaform.Structural(r.PostForm) {
		a.renderThemeSettings(w, r, http.StatusOK, name, schema, values, nil, view)
		return
	}
	if onBranch {
		if len(errs) > 0 {
			a.renderThemeSettings(w, r, http.StatusUnprocessableEntity, name, schema, values, errs, view)
			return
		}
		a.saveThemeSettingsOnBranch(w, r, name, live, prev, values, back)
		return
	}
	if len(errs) == 0 {
		if errs, err = pk.SaveThemeSettings(r.Context(), name, values); err != nil {
			a.logger().Error("save theme settings failed", "theme", name, "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be saved.")
			return
		}
	}
	if len(errs) > 0 {
		a.renderThemeSettings(w, r, http.StatusUnprocessableEntity, name, schema, values, errs, nil)
		return
	}
	a.invalidate(r.Context())
	changed := []string{}
	for k, v := range values {
		if !reflect.DeepEqual(v, prev[k]) {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	a.audit(r, AuditSettingsUpdated, "theme:"+name, map[string]any{"changed": changed})
	a.SetFlash(w, r, "success", "Settings saved for "+name+".")
	http.Redirect(w, r, a.adminPath+"/theme/themes/"+name+"/settings", http.StatusSeeOther)
}

// saveThemeSettingsOnBranch stages each top-level key of the active theme's settings that differs from what the
// branch shows (prev) as one theme_settings item; live is the stored state, the value a change is compared with to
// drop it. The settings are checked against the theme's schema when the branch is merged, not here.
func (a *Admin) saveThemeSettingsOnBranch(w http.ResponseWriter, r *http.Request, name string, live, prev, values map[string]any, back string) {
	token := func(v any) string {
		raw, _ := jsonx.Marshal(v)
		return changeset.SettingToken(raw)
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var changes []branchSetting
	liveVals := map[string]jsontext.Value{}
	for _, k := range keys {
		if token(values[k]) == token(prev[k]) {
			continue
		}
		raw, err := jsonx.Marshal(values[k])
		if err != nil {
			a.serverError(w, r, "failed to encode the theme setting", err)
			return
		}
		changes = append(changes, branchSetting{Path: k, Value: raw})
		liveVals[k], _ = jsonx.Marshal(live[k])
	}
	if a.stageSettings(w, r, authz.ActionThemeManage, changeset.KindThemeSettings, name, liveVals, changes) {
		return
	}
	a.flashT(w, r, "success", msgSavedToBranch)
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// ---- design: colours, fonts, corner radius ----

type designForm struct {
	Primary, Secondary, Accent, Background, Text string
	Font, HeadingFont                            string
	RadiusSm, RadiusMd, RadiusLg                 string
}

type designData struct {
	Form designForm
	// Fonts is the installed font families; with none, the font pickers are hidden.
	Fonts []fontPick
	// BodyOptions and HeadingOptions are the picker options: each installed
	// font, then Custom stack for the text field below the picker.
	BodyOptions, HeadingOptions []ui.Option
	Errs                        map[string]string
	Summary                     []ui.FieldError
	// Branch is set only when the request works on a branch: the keys changed there and the form's item tokens.
	Branch *branchSettingsView
}

// designPaths maps each design field to the site settings key it is stored in.
var designPaths = map[string]string{
	"primary": "primary_color", "secondary": "theme_extra.colors.secondary", "accent": "theme_extra.colors.accent",
	"background": "theme_extra.colors.background", "text": "theme_extra.colors.text",
	"font": "theme_extra.typography.fontFamily", "heading_font": "theme_extra.typography.headingFamily",
	"radius_sm": "theme_extra.borderRadius.sm", "radius_md": "theme_extra.borderRadius.md", "radius_lg": "theme_extra.borderRadius.lg",
}

// designTexts is the text of every design field of f, by site settings key.
func designTexts(f designForm) map[string]string {
	return map[string]string{
		designPaths["primary"]: f.Primary, designPaths["secondary"]: f.Secondary, designPaths["accent"]: f.Accent,
		designPaths["background"]: f.Background, designPaths["text"]: f.Text,
		designPaths["font"]: f.Font, designPaths["heading_font"]: f.HeadingFont,
		designPaths["radius_sm"]: f.RadiusSm, designPaths["radius_md"]: f.RadiusMd, designPaths["radius_lg"]: f.RadiusLg,
	}
}

// designBranchConfig returns the site settings the design form shows: live, or on a branch live with the branch's
// items applied, and the branch view (nil off a branch) whose live texts are the effective live values, so an
// unset key shows the default it falls back to.
func (a *Admin) designBranchConfig(ctx context.Context) (*siteconfig.Config, *branchSettingsView, error) {
	live, err := a.loadSite(ctx)
	if err != nil {
		return nil, nil, err
	}
	eff, view, err := a.branchSiteConfig(ctx, live)
	if err != nil {
		return nil, nil, err
	}
	if view != nil {
		texts := designTexts(designFrom(live))
		for path, c := range view.Changed {
			c.Live = texts[path]
		}
	}
	return &eff, view, nil
}

var (
	fontPattern   = regexp.MustCompile(`^[A-Za-z0-9 ,'"._-]{1,200}$`)
	radiusPattern = regexp.MustCompile(`^\d{1,3}(\.\d{1,2})?(px|rem|em)$`)
)

func designFrom(cfg *siteconfig.Config) designForm {
	t := siteconfig.DefaultThemeConfig()
	if len(cfg.ThemeExtra) > 0 {
		_ = jsonx.Unmarshal(cfg.ThemeExtra, &t, jsonx.Stored)
	}
	if hexColour.MatchString(cfg.PrimaryColor) {
		t.Colors.Primary = cfg.PrimaryColor
	}
	return designForm{
		Primary: t.Colors.Primary, Secondary: t.Colors.Secondary, Accent: t.Colors.Accent, Background: t.Colors.Background, Text: t.Colors.Text,
		Font: t.Typography.FontFamily, HeadingFont: t.Typography.HeadingFamily,
		RadiusSm: t.BorderRadius.Sm, RadiusMd: t.BorderRadius.Md, RadiusLg: t.BorderRadius.Lg,
	}
}

// fetchMode reports a same-origin JS save (the builder's Site styles drawer): the same validation,
// but the answer is 204 or a JSON 422 and no flash is set, because the page is not reloaded.
func fetchMode(r *http.Request) bool { return r.Header.Get("X-Hm-Fetch") == "1" }

func (f *designForm) validate() map[string]string {
	errs := map[string]string{}
	for id, p := range map[string]*string{"primary": &f.Primary, "secondary": &f.Secondary, "accent": &f.Accent, "background": &f.Background, "text": &f.Text} {
		*p = strings.TrimSpace(*p)
		if !hexColour.MatchString(*p) {
			errs[id] = "Choose a colour"
		}
	}
	for id, p := range map[string]*string{"font": &f.Font, "heading_font": &f.HeadingFont} {
		*p = strings.TrimSpace(*p)
		if !fontPattern.MatchString(*p) {
			errs[id] = "Use letters, numbers, spaces and commas, for example: Inter, sans-serif"
		}
	}
	for id, p := range map[string]*string{"radius_sm": &f.RadiusSm, "radius_md": &f.RadiusMd, "radius_lg": &f.RadiusLg} {
		*p = strings.TrimSpace(*p)
		if !radiusPattern.MatchString(*p) {
			errs[id] = "Use a size like 8px or 0.5rem"
		}
	}
	return errs
}

var designLabels = []struct{ id, label string }{
	{"primary", "Brand colour"}, {"secondary", "Secondary colour"}, {"accent", "Theme accent"}, {"background", "Background colour"}, {"text", "Text colour"},
	{"font", "Body font"}, {"heading_font", "Heading font"}, {"radius_sm", "Small corners"}, {"radius_md", "Medium corners"}, {"radius_lg", "Large corners"},
}

// fontPick is one installed family as an option of the font pickers.
type fontPick struct{ Family, Stack string }

// fontStack is the stack stored when an installed family is chosen.
func fontStack(family string) string { return `"` + family + `", sans-serif` }

// installedFonts lists the installed families, sorted; nil with no font service.
func (a *Admin) installedFonts(ctx context.Context) []fontPick {
	if a.deps.Fonts == nil {
		return nil
	}
	list, err := a.deps.Fonts.List(ctx)
	if err != nil {
		a.logger().Warn("list fonts for the pickers failed", "err", err)
		return nil
	}
	seen := map[string]bool{}
	var out []fontPick
	for _, f := range list {
		if k := strings.ToLower(f.Family); !seen[k] {
			seen[k] = true
			out = append(out, fontPick{Family: f.Family, Stack: fontStack(f.Family)})
		}
	}
	return out
}

// fontChoice is the select value for a stack: the installed family whose
// stack it is exactly, else custom.
func fontChoice(picks []fontPick, stack string) string {
	for _, p := range picks {
		if p.Stack == stack {
			return p.Stack
		}
	}
	return "custom"
}

func fontOptions(picks []fontPick, stack string) []ui.Option {
	choice := fontChoice(picks, stack)
	var out []ui.Option
	for _, p := range picks {
		out = append(out, ui.Option{Value: p.Stack, Label: p.Family, Selected: p.Stack == choice})
	}
	return append(out, ui.Option{Value: "custom", Label: "Custom stack", Selected: choice == "custom"})
}

func (a *Admin) renderDesign(w http.ResponseWriter, r *http.Request, status int, f designForm, errs map[string]string) {
	_, view, err := a.designBranchConfig(r.Context())
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	d := designData{Form: f, Errs: errs, Fonts: a.installedFonts(r.Context()), Branch: view}
	d.BodyOptions, d.HeadingOptions = fontOptions(d.Fonts, f.Font), fontOptions(d.Fonts, f.HeadingFont)
	for _, k := range designLabels {
		if m := errs[k.id]; m != "" {
			d.Summary = append(d.Summary, ui.FieldError{ID: k.id, Label: k.label, Message: m})
		}
	}
	v := a.NewView(w, r, "Colours and fonts")
	v.Section, v.Tab = "colours", "colours"
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "settings/themedesign", v)
}

func (a *Admin) handleDesignForm(w http.ResponseWriter, r *http.Request) {
	cfg, _, err := a.designBranchConfig(r.Context())
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	a.renderDesign(w, r, http.StatusOK, designFrom(cfg), nil)
}

func (a *Admin) handleDesignSave(w http.ResponseWriter, r *http.Request) {
	onBranch := branchFrom(r.Context()) != nil
	if onBranch && a.resetSetting(w, r, authz.ActionThemeManage, changeset.KindSiteSettings, changeset.SettingObjectSite, a.adminPath+"/theme/colours") {
		return
	}
	if onBranch && fetchMode(r) {
		// The builder's Site styles drawer posts no item tokens and reads live values: it stays live only.
		a.branchRefused(w, r, ErrBranchUnsupported)
		return
	}
	f := designForm{
		Primary: r.PostFormValue("primary"), Secondary: r.PostFormValue("secondary"), Accent: r.PostFormValue("accent"),
		Background: r.PostFormValue("background"), Text: r.PostFormValue("text"),
		Font: r.PostFormValue("font"), HeadingFont: r.PostFormValue("heading_font"),
		RadiusSm: r.PostFormValue("radius_sm"), RadiusMd: r.PostFormValue("radius_md"), RadiusLg: r.PostFormValue("radius_lg"),
	}
	if !fetchMode(r) {
		// A picked installed font fills its stack; "custom" or no choice keeps the text field.
		picks := a.installedFonts(r.Context())
		for choice, p := range map[string]*string{"font_choice": &f.Font, "heading_font_choice": &f.HeadingFont} {
			if c := r.PostFormValue(choice); c != "" && fontChoice(picks, c) != "custom" {
				*p = c
			}
		}
	}
	if fetchMode(r) {
		// A JS save posts only the fields it shows: the others keep their stored value (no lost update).
		cfg, _, err := a.designBranchConfig(r.Context())
		if err != nil {
			a.fetchOrError(w, r, http.StatusInternalServerError, "The settings could not be loaded.")
			return
		}
		f = designFrom(cfg)
		for id, p := range map[string]*string{"primary": &f.Primary, "secondary": &f.Secondary, "accent": &f.Accent, "background": &f.Background, "text": &f.Text,
			"font": &f.Font, "heading_font": &f.HeadingFont, "radius_sm": &f.RadiusSm, "radius_md": &f.RadiusMd, "radius_lg": &f.RadiusLg} {
			if _, ok := r.PostForm[id]; ok {
				*p = r.PostForm.Get(id)
			}
		}
	}
	if errs := f.validate(); len(errs) > 0 {
		if fetchMode(r) {
			a.writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": errs})
			return
		}
		a.renderDesign(w, r, http.StatusUnprocessableEntity, f, errs)
		return
	}
	if onBranch {
		a.saveDesignOnBranch(w, r, f)
		return
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	// Merge into the stored theme object: keys this form does not own
	// (header button, social links) are kept; the primary colour lives only in
	// its own column.
	merged := map[string]jsontext.Value{}
	_ = jsonx.Unmarshal(cfg.ThemeExtra, &merged, jsonx.Stored)
	set := func(key string, v any) {
		b, _ := jsonx.Marshal(v)
		merged[key] = b
	}
	set("colors", map[string]string{"secondary": f.Secondary, "accent": f.Accent, "background": f.Background, "text": f.Text})
	set("typography", map[string]string{"fontFamily": f.Font, "headingFamily": f.HeadingFont})
	set("borderRadius", map[string]string{"sm": f.RadiusSm, "md": f.RadiusMd, "lg": f.RadiusLg})
	raw, _ := jsonx.Marshal(merged)
	if _, err := a.deps.Site.Update(r.Context(), siteconfig.UpdateInput{ThemeExtra: raw, PrimaryColor: &f.Primary}); err != nil {
		a.logger().Error("save design failed", "err", err)
		a.fetchOrError(w, r, http.StatusInternalServerError, "The design could not be saved.")
		return
	}
	if before := designFrom(cfg); before.Font != f.Font || before.HeadingFont != f.HeadingFont {
		a.audit(r, "design.fonts", "typography", map[string]any{"body": f.Font, "heading": f.HeadingFont})
	}
	a.invalidate(r.Context())
	if fetchMode(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.SetFlash(w, r, "success", "Colours and fonts saved.")
	http.Redirect(w, r, a.adminPath+"/theme/colours", http.StatusSeeOther)
}

// fetchError answers a fetch-mode failure as JSON {code,error} and reports whether it did; the HTML path keeps the error page.
func (a *Admin) fetchError(w http.ResponseWriter, r *http.Request, status int, message string) bool {
	if !fetchMode(r) {
		return false
	}
	code := map[int]string{http.StatusForbidden: "forbidden", http.StatusInternalServerError: "internal"}[status]
	a.writeJSON(w, status, map[string]string{"code": code, "error": message})
	return true
}

func (a *Admin) fetchOrError(w http.ResponseWriter, r *http.Request, status int, message string) {
	if !a.fetchError(w, r, status, message) {
		a.Error(w, r, status, "Something went wrong", message)
	}
}

// saveDesignOnBranch stages each design field that differs from what the branch shows as one site_settings item;
// the live site settings, the caches and the audit log are not touched.
func (a *Admin) saveDesignOnBranch(w http.ResponseWriter, r *http.Request, f designForm) {
	live, err := a.loadSite(r.Context())
	if err != nil {
		a.fetchOrError(w, r, http.StatusInternalServerError, "The settings could not be loaded.")
		return
	}
	eff, _, err := a.designBranchConfig(r.Context())
	if err != nil {
		a.fetchOrError(w, r, http.StatusInternalServerError, "The settings could not be loaded.")
		return
	}
	changes, liveVals := textChanges(designTexts(f), designTexts(designFrom(eff)), designTexts(designFrom(live)))
	if a.stageSettings(w, r, authz.ActionThemeManage, changeset.KindSiteSettings, changeset.SettingObjectSite, liveVals, changes) {
		return
	}
	if fetchMode(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.flashT(w, r, "success", msgSavedToBranch)
	http.Redirect(w, r, a.adminPath+"/theme/colours", http.StatusSeeOther)
}
