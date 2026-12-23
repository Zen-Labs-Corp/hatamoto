package admin

import (
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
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
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	if g.Ident == nil {
		d := settingsData{Site: siteFormFrom(cfg), LogoURL: cfg.LogoURL, FaviconURL: cfg.FaviconURL, Tagline: cfg.Tagline, Domain: cfg.CustomDomain}
		d.Languages, d.Timezones = languageOptions(d.Site.Language), timezoneOptions(d.Site.Timezone)
		g.Ident = &d
	}
	if pin := a.pinnedBaseURL(); pin != "" {
		help := "Set by the server environment (PUBLIC_BASE_URL: " + pin + ")."
		if saved := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"); saved != "" && saved != pin {
			help += " Your saved address is kept but not used."
		}
		g.Ident.URLHelp = help
		g.Ident.DomainHelp = "Stored only. The server's domain and certificate are set up by whoever runs the server."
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
		g.URLs.Cards = urlsCards(cfg.TrailingSlash())
		g.URLs.LegacyWP = cfg.LegacyWPRedirects
	}
	g.MailOn = a.mailConfigured()

	g.Tabs = []ui.Tab{
		{Label: "Identity", Href: "#identity", Active: true},
		{Label: "Homepage", Href: "#homepage-section"},
	}
	g.IdentNote = template.HTML("The name, address and language of your site. Brand colours live in Theme › <a href=\"" +
		html.EscapeString(a.url("theme", "colours")) + "\">Colours and fonts</a>.")

	v := a.NewView(w, r, "General")
	v.Width = "compact"
	v.Section, v.Tab = "general", "general"
	v.Data = g
	a.Render(w, r, status, "settings/general", v)
}
