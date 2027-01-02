package admin

import (
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// generalData is the General settings page: identity, homepage and email on
// one narrow page. A section a failed save re-renders carries its submitted
// values and errors; the others show saved state.
type generalData struct {
	Ident  *settingsData
	Notify *notifyData
	Home   *homepageData
	URLs   *urlsData

	MailOn bool

	// Branch is set only when the request works on a branch: the keys changed there and the form's item tokens.
	Branch *branchSettingsView

	// Tabs is the in-page strip; IdentNote is the Identity description with
	// its link to Theme colours, built here so the href is escaped once.
	Tabs      []ui.Tab
	IdentNote template.HTML
}

// pinnedBaseURL is the environment-pinned site address for display: scheme,
// host and path only (userinfo, query and fragment dropped so no credential is
// echoed); "" when not pinned.
func (a *Admin) pinnedBaseURL() string {
	if a.deps.PinnedBaseURL == nil {
		return ""
	}
	v := a.deps.PinnedBaseURL()
	if v == "" {
		return ""
	}
	if u, err := url.Parse(v); err == nil && u.Host != "" {
		u.User, u.RawQuery, u.Fragment = nil, "", ""
		return strings.TrimRight(u.String(), "/")
	}
	return v
}

func (a *Admin) handleGeneral(w http.ResponseWriter, r *http.Request) {
	a.renderGeneral(w, r, http.StatusOK, generalData{})
}

// renderGeneral fills every section the caller did not supply from the saved
// settings and renders the page.
func (a *Admin) renderGeneral(w http.ResponseWriter, r *http.Request, status int, g generalData) {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	eff, view, err := a.branchSiteConfig(r.Context(), cfg)
	if err != nil {
		a.serverErrorT(w, r, msgGeneralBranchReadFail, err)
		return
	}
	g.Branch = view
	v := a.newViewT(w, r, msgSetNavGeneral)
	l := v.localizer()
	if g.Ident == nil {
		d := settingsData{Site: siteFormFrom(&eff), LogoURL: eff.LogoURL, FaviconURL: eff.FaviconURL, Tagline: eff.Tagline, Domain: eff.CustomDomain}
		d.Languages, d.Timezones = languageOptions(d.Site.Language), timezoneOptions(d.Site.Timezone)
		g.Ident = &d
	}
	if pin := a.pinnedBaseURL(); pin != "" {
		help := l.T(msgGeneralURLPinned, i18n.A("address", pin))
		if saved := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"); saved != "" && saved != pin {
			help += " " + l.T(msgGeneralURLPinnedKept)
		}
		g.Ident.URLHelp = help
	}
	if g.Notify == nil {
		g.Notify = &notifyData{Value: cfg.NotificationEmail}
	}
	if g.Home == nil {
		h := a.homepageCurrent(r, cfg)
		g.Home = &h
	}
	if g.URLs == nil {
		g.URLs = &urlsData{}
	}
	if g.URLs.Cards == nil {
		g.URLs.Cards = urlsCards(l, cfg.TrailingSlash())
		g.URLs.LegacyWP = cfg.LegacyWPRedirects
	}
	g.MailOn = a.mailConfigured()

	g.Tabs = []ui.Tab{
		{Label: l.T(msgGeneralIdentity), Href: "#identity", Active: true},
		{Label: l.T(msgGeneralHomepage), Href: "#homepage-section"},
	}
	link := `<a href="` + html.EscapeString(a.url("theme", "colours")) + `">` + html.EscapeString(l.T(msgThemeNavColours)) + `</a>`
	g.IdentNote = template.HTML(strings.Replace(html.EscapeString(l.T(msgGeneralIdentNote)), "{link}", link, 1)) //nolint:gosec // pack and English text escaped above; only the link markup is ours

	v.Width = "compact"
	v.Section, v.Tab = "general", "general"
	v.Data = g
	a.Render(w, r, status, "settings/general", v)
}

// lockSiteFields settles the Identity fields a branch cannot change before the form is validated. The page
// disables them, so an absent field takes its live value; a posted one must equal the live value or the save is
// refused with "Switch to Live to change this." It reports whether the save may go on.
func (a *Admin) lockSiteFields(w http.ResponseWriter, r *http.Request, f *siteForm, d *settingsData) bool {
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgGeneralSiteLoadFail, err)
		return false
	}
	live := siteFormFrom(cfg)
	if !r.PostForm.Has("url") {
		f.URL = live.URL
	}
	if !r.PostForm.Has("language") {
		f.Language = live.Language
	}
	if !r.PostForm.Has("timezone") {
		f.Timezone = live.Timezone
	}
	if !r.PostForm.Has("domain") {
		d.Domain = strings.TrimSpace(cfg.CustomDomain)
	}
	got, want := *f, live
	got.validate()
	want.validate()
	if got.URL != want.URL || got.Language != want.Language || got.Timezone != want.Timezone || d.Domain != strings.TrimSpace(cfg.CustomDomain) {
		a.branchRefused(w, r, ErrBranchUnsupported)
		return false
	}
	return true
}

// saveSiteOnBranch stages the changed Identity keys (name, tagline, logo, favicon) as branch items; the live site
// settings are not touched. errs are the validation errors found so far.
func (a *Admin) saveSiteOnBranch(w http.ResponseWriter, r *http.Request, f siteForm, d settingsData, errs map[string]string) {
	if len(errs) > 0 {
		d.Site, d.SiteErrs = f, errs
		a.renderSiteSettings(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	live, err := a.loadSite(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgGeneralSiteLoadFail, err)
		return
	}
	eff, _, err := a.branchSiteConfig(r.Context(), live)
	if err != nil {
		a.serverErrorT(w, r, msgGeneralBranchReadFail, err)
		return
	}
	posted := map[string]string{"company_name": f.Name, "tagline": d.Tagline, "logo_url": d.LogoURL, "favicon_url": d.FaviconURL}
	paths := []string{"company_name", "tagline", "logo_url", "favicon_url"}
	changes, liveVals := textChanges(posted, siteTexts(&eff, paths...), siteTexts(live, paths...))
	if a.stageSettings(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, changeset.SettingObjectSite, liveVals, changes) {
		return
	}
	a.flashT(w, r, "success", msgSavedToBranch)
	http.Redirect(w, r, a.adminPath+"/settings/general#identity", http.StatusSeeOther)
}
