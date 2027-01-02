package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

type settingsData struct {
	Summary []ui.FieldError
	// site
	Site       siteForm
	SiteErrs   map[string]string
	Languages  []ui.Option
	Timezones  []ui.Option
	LogoURL    string
	FaviconURL string
	Tagline    string
	Domain     string
	// URLHelp replaces the default field help when PUBLIC_BASE_URL
	// pins the site address; "" keeps the default.
	URLHelp string
}

func (a *Admin) mountSettings(authed *httpx.Group) {
	a.mountSettingsFrame(authed)
	owner := authed.Group("", a.RequireCan(authz.ActionSettingsManage))
	a.mountExportSettings(owner)
	a.mountSearchReplace(owner)
	a.mountPerformanceSettings(owner)
	a.mountSiteAccessSettings(owner)
	a.mountBrandingSettings(owner)
	a.mountVersionRetentionSettings(owner)
	a.mountMediaLimitsSettings(owner)
	a.mountReviewSettings(owner)
	a.mountPublicAPISettings(owner)
	a.mountConnectedApps(owner)
	a.mountSpamSettings(owner)
	a.mountSEOSettings(owner)
	a.mountPrivacySettings(owner)
	a.mountAgeSettings(owner)
	a.mountTrackingSettings(owner)
	a.mountThemeStrings(owner)
	a.mountContactButtonSettings(owner)
	a.mountEmbedSettings(owner)
	a.mountEmailSettings(owner)
	a.mountUpdatesSettings(owner)
	a.mountJobs(owner)
	a.mountHostingSettings(owner)
	a.mountBackupsSettings(owner)
	a.mountChangesSettings(owner)
	a.mountAuditLog(owner)
	a.mountSecuritySettings(owner)
	a.mountLocaleConvert(owner)
	a.mountLocaleSettings(owner)
	owner.HandleFunc("GET /settings/general", a.handleGeneral)
	owner.HandleFunc("POST /settings/general/identity", a.handleSiteSave)
	owner.HandleFunc("POST /settings/general/email", a.handleNotifySave)
	owner.HandleFunc("POST "+launchHidePath, a.handleLaunchChecklistHide)
	owner.HandleFunc("POST "+cspEnforcePath, a.handleCSPEnforce)
	owner.HandleFunc("POST "+cspHidePath, a.handleCSPHide)
	a.mountAPIKeys(owner)
	a.mountWebhooks(owner)
	a.mountModulePages(owner)
}

func (a *Admin) loadSite(ctx context.Context) (*siteconfig.Config, error) {
	return a.deps.Site.Get(ctx)
}

func (a *Admin) renderSiteSettings(w http.ResponseWriter, r *http.Request, status int, d settingsData) {
	d.Languages, d.Timezones = languageOptions(d.Site.Language), timezoneOptions(d.Site.Timezone)
	l := a.requestLocalizer(r)
	for _, k := range []struct{ id, label string }{{"name", msgGeneralSiteName}, {"url", msgGeneralSiteAddress}, {"language", msgGeneralLanguage}, {"timezone", msgGeneralTimezone}, {"logo", msgGeneralLogo}, {"favicon", msgGeneralFavicon}, {"tagline", msgGeneralTagline}, {"domain", msgGeneralCustomDomain}} {
		if m := d.SiteErrs[k.id]; m != "" {
			d.Summary = append(d.Summary, ui.FieldError{ID: k.id, Label: l.T(k.label), Message: m})
		}
	}
	a.renderGeneral(w, r, status, generalData{Ident: &d})
}

func validLogoURL(s string) bool {
	if s == "" || strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return true
	}
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// localeFielder is implemented by the locale validation error of the server,
// which knows which setting it rejected.
type localeFielder interface{ LocaleField() string }

// settingChange is one form field with its stored and its submitted value.
type settingChange struct{ name, was, now string }

// changedFields lists the names of the fields whose value differs. Only names
// reach the audit row, never values.
func changedFields(fields ...settingChange) []string {
	out := []string{}
	for _, f := range fields {
		if f.was != f.now {
			out = append(out, f.name)
		}
	}
	return out
}

// postedFields lists the names of the posted fields, for saves with no stored
// value to compare against.
func postedFields(r *http.Request, names ...string) []string {
	out := []string{}
	for _, n := range names {
		if r.PostForm.Has(n) {
			out = append(out, n)
		}
	}
	return out
}

func (a *Admin) handleSiteSave(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	f := siteForm{Name: r.PostFormValue("name"), URL: r.PostFormValue("url"), Language: r.PostFormValue("language"), Timezone: r.PostFormValue("timezone")}
	d := settingsData{LogoURL: strings.TrimSpace(r.PostFormValue("logo")), FaviconURL: strings.TrimSpace(r.PostFormValue("favicon")), Tagline: strings.TrimSpace(r.PostFormValue("tagline")), Domain: strings.TrimSpace(r.PostFormValue("domain"))}
	if branchFrom(r.Context()) != nil {
		if a.resetSetting(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, changeset.SettingObjectSite, a.adminPath+"/settings/general#identity") {
			return
		}
		if !a.lockSiteFields(w, r, &f, &d) {
			return
		}
	}
	errs := f.validateIn(l)
	if !validLogoURL(d.LogoURL) || utf8.RuneCountInString(d.LogoURL) > 500 {
		errs["logo"] = l.T(msgGeneralErrLogoURL)
	}
	if !validLogoURL(d.FaviconURL) || utf8.RuneCountInString(d.FaviconURL) > 500 || strings.ContainsAny(d.FaviconURL, " \"'<>\\`") {
		errs["favicon"] = l.T(msgGeneralErrLogoURL)
	}
	if utf8.RuneCountInString(d.Tagline) > 200 {
		errs["tagline"] = maxChars(l, 200)
	}
	if !siteconfig.ValidCustomDomain(d.Domain) {
		errs["domain"] = l.T(msgGeneralErrDomain)
	}
	if errs["language"] == "" {
		// The language is the default locale: it must stay one of the locales
		// that Settings > Locales stores.
		cfg, err := a.loadSite(r.Context())
		if err != nil {
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
			return
		}
		if len(cfg.Locales) > 0 && a.deps.ValidateLocales != nil {
			if _, _, err := a.deps.ValidateLocales(r.Context(), f.Language, cfg.Locales, cfg.PrefixAll, cfg.XDefaultLocale); err != nil {
				msg := l.T(msgGeneralErrLanguageLocales, i18n.A("reason", err.Error()), i18n.A("sep", ">"))
				errs["language"] = msg
			}
		}
	}
	if branchFrom(r.Context()) != nil {
		a.saveSiteOnBranch(w, r, f, d, errs)
		return
	}
	d.Site, d.SiteErrs = f, errs
	if len(errs) > 0 {
		a.renderSiteSettings(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	changed := []string{"name", "url", "language", "timezone", "logo", "favicon", "tagline", "domain"}
	if prev, perr := a.loadSite(r.Context()); perr == nil {
		changed = changedFields(
			settingChange{"name", prev.CompanyName, f.Name}, settingChange{"url", prev.PublicBaseURL, f.URL},
			settingChange{"language", prev.Language, f.Language}, settingChange{"timezone", prev.Timezone, f.Timezone},
			settingChange{"logo", prev.LogoURL, d.LogoURL}, settingChange{"favicon", prev.FaviconURL, d.FaviconURL},
			settingChange{"tagline", prev.Tagline, d.Tagline}, settingChange{"domain", prev.CustomDomain, d.Domain})
	}
	in := siteconfig.UpdateInput{CompanyName: &f.Name, PublicBaseURL: &f.URL, Language: &f.Language, Timezone: &f.Timezone, LogoURL: &d.LogoURL, FaviconURL: &d.FaviconURL, Tagline: &d.Tagline, CustomDomain: &d.Domain}
	if _, err := a.deps.Site.Update(r.Context(), in); err != nil {
		a.logger().Error("save site settings failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralSaveFail)
		return
	}
	if a.deps.Invalidate != nil {
		a.deps.Invalidate(r.Context())
	}
	a.audit(r, AuditSettingsUpdated, "identity", map[string]any{"changed": changed})
	a.flashT(w, r, "success", msgGeneralSaved)
	http.Redirect(w, r, a.adminPath+"/settings/general#identity", http.StatusSeeOther)
}

// siteProfile is the stored site-wide profile with the three legacy columns
// applied, so phone, hours note and address are always the saved ones.
func siteProfile(c *siteconfig.Config) (bizprofile.Profile, error) {
	p, err := bizprofile.Parse(c.BusinessProfile)
	if err != nil {
		return p, err
	}
	return bizprofile.FromLegacy(p, c.Phone, c.BusinessHours, c.PostalAddress), nil
}

// profileValues is the form view of a profile.
func profileValues(p bizprofile.Profile) map[string]any {
	raw, _ := jsonx.Marshal(p)
	m := map[string]any{}
	_ = jsonx.Unmarshal(raw, &m, jsonx.Stored)
	triToForm(m)
	return m
}

// valuesProfile reads decoded form values back into a profile.
func valuesProfile(vals map[string]any) (bizprofile.Profile, error) {
	vals = cloneJSON(vals)
	triFromForm(vals)
	raw, err := jsonx.Marshal(vals)
	if err != nil {
		return bizprofile.Profile{}, err
	}
	return bizprofile.Parse(raw)
}

// openAfterAdd names the repeater item a pressed "add" button just created, so
// the re-rendered form opens it: "opening_hours.2".
func openAfterAdd(form map[string][]string, prefix string, vals map[string]any) string {
	for k := range form {
		name, ok := strings.CutPrefix(k, "_add."+prefix)
		if !ok {
			continue
		}
		if items, ok := vals[name].([]any); ok && len(items) > 0 {
			return name + "." + strconv.Itoa(len(items)-1)
		}
	}
	return ""
}

func localeSetOf(c *siteconfig.Config) *entity.LocaleSet {
	entries := make([]entity.LocaleEntry, 0, len(c.Locales))
	for _, e := range c.Locales {
		entries = append(entries, entity.LocaleEntry{Tag: e.Tag, Segment: e.Segment, Name: e.Name, Hidden: e.Hidden})
	}
	set, err := entity.NewLocaleSet(c.Language, entries, c.PrefixAll, c.XDefaultLocale)
	if err != nil {
		return nil
	}
	return set
}

// notifyData is the notification email form of the General page's Email card.
type notifyData struct {
	Value, Error string
	Summary      []ui.FieldError
}

func (a *Admin) handleNotifySave(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	value := strings.TrimSpace(r.PostFormValue("notify"))
	if !siteconfig.ValidNotificationEmail(value) {
		msg := l.T(msgGeneralErrNotifyEmail)
		a.renderGeneral(w, r, http.StatusUnprocessableEntity, generalData{Notify: &notifyData{Value: value, Error: msg,
			Summary: []ui.FieldError{{ID: "notify", Label: l.T(msgGeneralNotifyLabel), Message: msg}}}})
		return
	}
	changed := []string{"notify"}
	if prev, perr := a.loadSite(r.Context()); perr == nil {
		changed = changedFields(settingChange{"notify", prev.NotificationEmail, value})
	}
	if _, err := a.deps.Site.Update(r.Context(), siteconfig.UpdateInput{NotificationEmail: &value}); err != nil {
		a.logger().Error("save notification email failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralNotifySaveFail)
		return
	}
	if a.deps.Invalidate != nil {
		a.deps.Invalidate(r.Context())
	}
	a.audit(r, AuditSettingsUpdated, "notifications", map[string]any{"changed": changed})
	a.flashT(w, r, "success", msgGeneralNotifySaved)
	http.Redirect(w, r, a.adminPath+"/settings/general#email", http.StatusSeeOther)
}
