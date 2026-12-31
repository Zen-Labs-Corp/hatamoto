package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/permtext"
	"hatamoto.dev/sdk"
)

// ErrPluginNotFound, ErrBadGrant and ErrCommunityGrant are what PluginAdmin.Grant answers.
var (
	ErrPluginNotFound = errors.New("plugin not found")
	ErrBadGrant       = errors.New("permission not requested by the plugin")
	// ErrCommunityGrant is a permission a community plugin may not be given.
	ErrCommunityGrant = errors.New("permission not allowed for a community plugin")
)

func (a *Admin) mountPlugins(authed *httpx.Group) {
	owner := authed.Group("", a.RequireCan(authz.ActionPluginManage))
	both := authed.Group("", a.RequireCan(authz.ActionPluginView))
	a.mountMoreSettings(owner)
	a.mountURLSettings(owner)
	owner.HandleFunc("GET /plugins", a.handlePlugins)
	a.mountPluginInstall(owner)
	a.mountPluginBrowse(owner)
	a.mountPluginSecurity(owner)
	a.mountPluginUIScreens(authed)
	a.mountRunPages(owner)
	a.mountPluginEvents(owner)
	a.mountStandingPages(owner)
	a.mountRunProgress(owner)
	a.mountReviewActions(owner)
	// "go" is a literal segment: it wins over {name} in the mux.
	both.HandleFunc("GET /plugins/go", a.handlePluginsGo)
	both.HandleFunc("GET /plugins/{name}", a.handlePluginRedirect)
	both.HandleFunc("GET /plugins/{name}/settings", a.handlePluginSettings)
	both.HandleFunc("GET /plugins/{name}/app", a.handlePluginApp)
	owner.HandleFunc("POST /plugins/{name}/settings", a.handlePluginSettingsSave)
	owner.HandleFunc("GET /plugins/{name}/permissions", a.handlePluginPermissions)
	owner.HandleFunc("POST /plugins/{name}/grant", a.handlePluginGrant)
	owner.HandleFunc("POST /plugins/{name}/mail", a.handlePluginMail)
	owner.HandleFunc("GET /plugins/{name}/versions/{sha}/rollback", a.handlePluginRollbackForm)
	owner.HandleFunc("POST /plugins/{name}/versions/{sha}/rollback", a.handlePluginRollback)
	owner.HandleFunc("POST /plugins/{name}/runs/{run}/start", a.handlePluginRunStart)
}

// pluginURL is the admin path of a plugin's page ("settings", "permissions").
func (a *Admin) pluginURL(name, page string) string {
	return a.adminPath + "/plugins/" + url.PathEscape(name) + "/" + page
}

type permRow struct {
	Name, Help string
	Granted    bool
	// Refused rows are never allowed for this plugin: unticked and disabled.
	Refused bool
	// Removed rows name a permission SDK 0.17 removed: shown, never askable.
	Removed bool
}

// legacyWebhooksPlugin is the former first-party webhooks plugin. Webhooks are core now
// (Settings > Integrations > Webhooks); a row that is still installed gets a notice and a Remove link.
const legacyWebhooksPlugin = "webhooks"

// pluginRow is one line of the plugins list.
type pluginRow struct {
	Name, Description, Version, Href string
	State                            pluginState
	// Legacy marks the old webhooks plugin: "imported" for the project's own signed
	// package whose subscriptions core holds, "pending" for one where that is not
	// proven (no Remove), "other" for any other package of that name. RemoveHref is
	// the owner-only uninstall confirmation. Both are empty on every other row.
	Legacy, RemoveHref string
	// Retired is the label of a former plugin whose feature is core now
	// (trackingMovedLabels); its note points to Settings > Tracking.
	Retired string
	// ScriptsBlocked: the plugin's browser JavaScript is stopped until the
	// owner grants site.scripts. AsksScripts says whether its manifest asks.
	ScriptsBlocked, AsksScripts bool
	// SectionsStopped: some of its sections or partials are not shown for the
	// same reason, or are not registered.
	SectionsStopped bool
	// Update is the newer version the registry offers; "" when none, or when the
	// row takes no update (legacy, blocked, uninstalling, not a package).
	Update string
	// UpdateNew are the permissions that update adds. With none the row has a
	// one-click Update; with some it has "Review update" into the permission prompt.
	UpdateNew []string
	// UpToDate: the registry lists this plugin and offers nothing newer.
	UpToDate bool
	// Revoked is "Disabled: revoked by the registry (reason)" for a package the
	// registry revoked; "" otherwise.
	Revoked string
	// FirstParty marks a package signed by the project's own key; Initial is
	// the letter of the row's neutral tile.
	FirstParty bool
	Initial    string
	// Versions is the Versions disclosure of a package row with two or more kept
	// versions; Notice is the worded automatic rollback of the last 7 days, or the failing update, ("" when none).
	Versions *pluginVersionsView
	Notice   string
	// NoticeHref is the confirm page of the Roll back button a failing-update Notice carries ("" for none).
	NoticeHref, NoticeLabel, NoticeAria string
	// updatable: takesUpdate said yes, so the row may show update state.
	updatable bool
}

// attention says the row needs the owner: a plugin that failed or is blocked,
// a stopped script, or a section or partial that is not registered.
func (r pluginRow) attention() bool {
	return r.State.Marker == "Failed" || r.ScriptsBlocked || r.SectionsStopped
}

// disabled says the owner turned the plugin off.
func (r pluginRow) disabled() bool { return r.State.Badge.Label == "Disabled" }

// CanUpdate is the one-click state: a newer version that adds no permissions.
func (r pluginRow) CanUpdate() bool { return r.Update != "" && len(r.UpdateNew) == 0 }

// takesUpdate says whether the list offers an update for p at all: only an
// installed package that policy lets run and that is not on its way out. The
// old webhooks plugin is core's now and never updated.
func takesUpdate(p PluginInfo) bool {
	return p.Package != nil && p.Name != legacyWebhooksPlugin && trackingMovedLabels[p.Name] == "" && p.Package.Blocked == "" && !p.Package.Uninstalling
}

// Views of the installed list, the ?view= values of its tabs.
const (
	pluginsViewAll       = "all"
	pluginsViewUpdates   = "updates"
	pluginsViewAttention = "attention"
	pluginsViewDisabled  = "disabled"
)

type pluginsPage struct {
	Plugins []pluginRow
	// Total is how many plugins are installed, before the view and search narrow the list.
	Total int
	// UpdateAll is how many rows have a one-click update; the strip offers
	// "Update all" when it is more than zero. Updates counts every row with a
	// newer version, including those that need a review.
	UpdateAll, Updates int
	UpdatesText        string
	Tabs               []ui.Tab
	View, Q            string
	// Actions are the header's Browse and Upload buttons; Overflow its menu.
	Actions  []ui.Button
	Overflow []ui.Action
	// CanInstall is set when a package manager is wired: browsing, uploading
	// and the package pages exist.
	CanInstall bool
	// Unsigned is the opt-in for unsigned packages; UnsignedUntil says when a
	// timed one ends ("" when it lasts until it is turned off).
	Unsigned      UnsignedState
	UnsignedUntil string
	AllowUnsigned bool
	// Developer is set while developer packages are allowed: the page says so
	// and offers Turn off.
	Developer  bool
	BrowseHref string
	// Filtered is true when a tab other than All or a search narrows the list.
	Filtered bool
}

// pluginHead is what the plugin pages share: the plugin, its status and the
// Settings/Permissions tabs.
type pluginHead struct {
	Plugin PluginInfo
	State  pluginState
	Tabs   []ui.Tab
	// UpdateReview is set when a newer version asks for something new and so
	// was not installed on its own.
	UpdateReview *updateReview
}

// updateReview is the callout of an update that waits for the owner.
type updateReview struct {
	Title, Body, Action string
}

// newUpdateReview words the callout for p; nil unless an update that adds
// permissions is waiting and the plugin may take updates at all.
func (a *Admin) newUpdateReview(p PluginInfo) *updateReview {
	if !takesUpdate(p) || p.Package.Update == "" || len(p.Package.UpdateNew) == 0 {
		return nil
	}
	var asks []string
	for _, st := range permtext.Group(p.Package.UpdateNew, false, false).Can {
		r, n := utf8.DecodeRuneInString(st.Title)
		asks = append(asks, string(unicode.ToLower(r))+st.Title[n:])
	}
	return &updateReview{
		Title:  p.Name + " " + p.Package.Update + " is ready but was not installed automatically.",
		Body:   "It asks for something new: " + strings.Join(asks, "; ") + ". Review it to update. Until then " + p.Version + " keeps running.",
		Action: a.pluginURL(p.Name, "update"),
	}
}

func (a *Admin) newPluginHead(r *http.Request, p PluginInfo, tab string, owner bool) pluginHead {
	var tabs []ui.Tab
	if a.mayOpenScreen(r.Context(), p) {
		tabs = append(tabs, ui.Tab{Label: screenLabel(p), Href: a.pluginURL(p.Name, "app"), Active: tab == "app"})
	}
	tabs = append(tabs,
		ui.Tab{Label: "Settings", Href: a.pluginURL(p.Name, "settings"), Active: tab == "settings"},
		ui.Tab{Label: "Permissions", Href: a.pluginURL(p.Name, "permissions"), Active: tab == "permissions"})
	if owner && len(p.Runs) > 0 {
		tabs = append(tabs, ui.Tab{Label: "Runs", Href: a.pluginURL(p.Name, "runs"), Active: tab == "runs"})
	}
	if owner && len(p.Emits)+len(p.Subscribes) > 0 && a.deps.Growth.PluginEvents != nil {
		tabs = append(tabs, ui.Tab{Label: "Events", Href: a.pluginURL(p.Name, "events"), Active: tab == "events"})
	}
	if owner && p.Standing && a.deps.Growth.Standing != nil {
		tabs = append(tabs, ui.Tab{Label: "Automatic updates", Href: a.pluginURL(p.Name, "automatic"), Active: tab == "automatic"})
	}
	return pluginHead{Plugin: p, State: pluginStatus(p), Tabs: tabs, UpdateReview: a.newUpdateReview(p)}
}

func (a *Admin) pluginAdmin(w http.ResponseWriter, r *http.Request) (PluginAdmin, bool) {
	if a.deps.Growth.Plugins == nil {
		a.unavailable(w, r, "Plugins")
		return nil, false
	}
	return a.deps.Growth.Plugins, true
}

func (a *Admin) handlePlugins(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	d := pluginsPage{View: pluginsViewAll, Q: strings.TrimSpace(q.Get("q")), BrowseHref: a.adminPath + "/plugins/browse"}
	if v := q.Get("view"); slices.Contains([]string{pluginsViewUpdates, pluginsViewAttention, pluginsViewDisabled}, v) {
		d.View = v
	}
	var rows []pluginRow
	pkgs := a.deps.Growth.Packages
	var notices map[string]PluginRollbackNotice
	if pkgs != nil {
		notices = pkgs.PluginRollbackNotices(r.Context())
	}
	for _, p := range pa.Plugins() {
		row := pluginRow{Name: p.Name, Description: p.Description, Version: p.Version, Href: a.pluginURL(p.Name, "settings"), State: pluginStatus(p)}
		if r, _ := utf8.DecodeRuneInString(p.Name); r != utf8.RuneError {
			row.Initial = string(unicode.ToUpper(r))
		}
		if p.Name == legacyWebhooksPlugin {
			row.Legacy, row.RemoveHref = "other", a.pluginURL(p.Name, "uninstall")
			if p.Package != nil && p.Package.LegacyFirstParty {
				// Remove is offered only once core holds the subscriptions: removing the
				// plugin earlier would strand them (boot never imports a plugin with no package row).
				row.Legacy = "imported"
				if !p.Package.WebhooksImported {
					row.Legacy, row.RemoveHref = "pending", ""
				}
			}
		}
		if label, ok := trackingMovedLabels[p.Name]; ok {
			row.Retired = label
			if p.Package != nil { // a directory (dev) plugin has no package to uninstall
				row.RemoveHref = a.pluginURL(p.Name, "uninstall")
			}
		}
		if p.Package != nil {
			row.FirstParty = p.Package.FirstParty
			row.Revoked = p.Package.RevokedText()
			row.ScriptsBlocked, row.AsksScripts = p.Package.ScriptsBlocked, p.Package.AsksScripts
			row.SectionsStopped = len(p.Package.MarkupStopped) > 0 || len(p.Package.TemplatesRefused) > 0
			if pkgs != nil {
				row.Versions = a.pluginVersions(r, pkgs, p.Name)
			}
			if n, ok := notices[p.Name]; ok {
				row.Notice = autoRollbackText(a.requestLocalizer(r), n)
				if n.Failing && n.ToSHA != "" {
					row.NoticeHref = a.pluginRollbackPath(p.Name, n.ToSHA)
					row.NoticeLabel = a.T(r, msgPluginVersionsRollback)
					row.NoticeAria = a.T(r, msgPluginVersionsAria, i18n.A("plugin", p.Name), i18n.A("version", n.To))
				}
			}
		}
		if takesUpdate(p) {
			row.updatable = true
			row.Update, row.UpdateNew = p.Package.Update, p.Package.UpdateNew
		}
		rows = append(rows, row)
	}
	var checked time.Time
	if pk := a.deps.Growth.Packages; pk != nil {
		d.CanInstall = true
		d.Unsigned = pk.UnsignedState(r.Context())
		d.AllowUnsigned = d.Unsigned.On
		d.Developer = pk.AllowDeveloper(r.Context())
		if d.Unsigned.On && d.Unsigned.Until != nil {
			d.UnsignedUntil = d.Unsigned.Until.UTC().Format("2 Jan 2006 15:04 UTC")
		}
		reg := pk.Registry(r.Context())
		checked = reg.FetchedAt
		listed := map[string]bool{}
		for _, e := range reg.Entries {
			if e.Kind == "plugin" && e.Installed && !e.Update {
				listed[e.Name] = true
			}
		}
		for i := range rows {
			row := &rows[i]
			row.UpToDate = row.updatable && listed[row.Name] && row.Update == "" && row.Legacy == "" && row.Retired == ""
		}
	}
	counts := map[string]int{pluginsViewAll: len(rows)}
	for _, row := range rows {
		if row.CanUpdate() {
			d.UpdateAll++
		}
		if row.Update != "" {
			counts[pluginsViewUpdates]++
		}
		if row.attention() {
			counts[pluginsViewAttention]++
		}
		if row.disabled() {
			counts[pluginsViewDisabled]++
		}
	}
	d.Total, d.Updates = len(rows), counts[pluginsViewUpdates]
	d.UpdatesText = countNoun(d.Updates, "update") + " ready to install."
	needle := strings.ToLower(d.Q)
	for _, row := range rows {
		keep := true
		switch d.View {
		case pluginsViewUpdates:
			keep = row.Update != ""
		case pluginsViewAttention:
			keep = row.attention()
		case pluginsViewDisabled:
			keep = row.disabled()
		}
		if keep && needle != "" {
			keep = strings.Contains(strings.ToLower(row.Name), needle) || strings.Contains(strings.ToLower(row.Description), needle)
		}
		if keep {
			d.Plugins = append(d.Plugins, row)
		}
	}
	d.Filtered = d.View != pluginsViewAll || d.Q != ""
	d.Tabs = a.pluginsTabs(d, counts)
	if d.CanInstall {
		d.Actions = []ui.Button{
			{Label: "Upload", Href: a.adminPath + "/plugins/upload", Icon: "upload", Attrs: map[string]string{"data-hm-open": "upload-pkg"}},
			{Label: "Browse plugins", Href: d.BrowseHref, Variant: "primary", Icon: "search"},
		}
		check := ui.Action{Label: "Check for updates", Post: a.adminPath + "/plugins/check-updates"}
		if !checked.IsZero() {
			check.Hint = "Last checked " + agoText(pluginsNow().Sub(checked))
		}
		d.Overflow = append(d.Overflow, check)
		if a.deps.AuditLog != nil {
			d.Overflow = append(d.Overflow, ui.Action{Label: "Activity log", Hint: "Installs, updates, permission changes", Href: a.adminPath + auditRel})
		}
		d.Overflow = append(d.Overflow, ui.Action{Label: "Package security", Hint: "Trusted signers and unsigned packages", Href: a.adminPath + "/plugins/security"})
	}
	v := a.NewView(w, r, "Plugins")
	v.Data = d
	a.Render(w, r, http.StatusOK, "settings/plugins", v)
}

// pluginsTabs is the view switch of the installed list; a search carries over.
func (a *Admin) pluginsTabs(d pluginsPage, counts map[string]int) []ui.Tab {
	var tabs []ui.Tab
	for _, t := range []struct{ view, label string }{
		{pluginsViewAll, "All"}, {pluginsViewUpdates, "Updates"}, {pluginsViewAttention, "Needs attention"}, {pluginsViewDisabled, "Disabled"},
	} {
		href := a.adminPath + "/plugins"
		qs := url.Values{}
		if t.view != pluginsViewAll {
			qs.Set("view", t.view)
		}
		if d.Q != "" {
			qs.Set("q", d.Q)
		}
		if len(qs) > 0 {
			href += "?" + qs.Encode()
		}
		tabs = append(tabs, ui.Tab{Label: t.label, Href: href, Count: counts[t.view], Active: d.View == t.view})
	}
	return tabs
}

// pluginState is a plugin's status as the list, the plugin page and the
// subnav show it.
type pluginState struct {
	Badge  ui.Badge
	Active bool
	// Marker is "" when active, "Off" (disabled, uninstalling) or "Failed"
	// (failed, blocked): the subnav's muted note.
	Marker string
}

// pluginStatus derives the state once. Precedence: uninstalling, revoked,
// blocked, turned off, loaded, widget-only, tag pack, failed.
func pluginStatus(p PluginInfo) pluginState {
	switch {
	case p.Package != nil && p.Package.Uninstalling:
		return pluginState{Badge: ui.Badge{Label: "Uninstalling", Kind: "danger"}, Marker: "Off"}
	case p.Package != nil && p.Package.Revoked != "":
		return pluginState{Badge: ui.Badge{Label: "Disabled", Kind: "muted"}, Marker: "Off"}
	case p.Package != nil && p.Package.Blocked != "":
		return pluginState{Badge: ui.Badge{Label: "Blocked", Kind: "danger"}, Marker: "Failed"}
	case p.Package != nil && !p.Package.Enabled:
		return pluginState{Badge: ui.Badge{Label: "Disabled", Kind: "muted"}, Marker: "Off"}
	case p.Loaded:
		return pluginState{Badge: ui.Badge{Label: "Active", Kind: "success"}, Active: true}
	case p.Package != nil && p.Package.WidgetOnly:
		// No wasm to load: its widgets are registered, which is all it does.
		return pluginState{Badge: ui.Badge{Label: "Widgets", Kind: "neutral"}, Active: true}
	case p.Package != nil && p.Package.TagPack:
		// No wasm to load: its tags are published, which is all it does.
		return pluginState{Badge: ui.Badge{Label: "Tag pack", Kind: "neutral"}, Active: true}
	}
	return pluginState{Badge: ui.Badge{Label: "Failed", Kind: "danger"}, Marker: "Failed"}
}

func (a *Admin) findPlugin(pa PluginAdmin, name string) (PluginInfo, bool) {
	for _, p := range pa.Plugins() {
		if p.Name == name {
			return p, true
		}
	}
	return PluginInfo{}, false
}

// handlePluginGrant replaces the plugin's granted permissions with the ticked
// ones (only permissions its manifest asks for are accepted).
func (a *Admin) handlePluginGrant(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if _, found := a.findPlugin(pa, name); !found {
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed.", a.adminPath+"/plugins", "Back to plugins")
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	perms := r.PostForm["permission"]
	if perms == nil {
		perms = []string{}
	}
	switch err := pa.Grant(r.Context(), name, perms); {
	case errors.Is(err, ErrCommunityGrant):
		a.ErrorBack(w, r, http.StatusBadRequest, "Permission not allowed",
			"Plugins from the community registry cannot run scripts on your site or add builder islands. Save the permissions again without it.",
			a.pluginURL(name, "permissions"), "Back to permissions")
		return
	case errors.Is(err, ErrBadGrant):
		a.Error(w, r, http.StatusBadRequest, "Bad request", "That plugin does not ask for one of those permissions.")
		return
	case errors.Is(err, ErrPluginNotFound):
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed.", a.adminPath+"/plugins", "Back to plugins")
		return
	case err != nil:
		a.logger().Error("grant plugin permissions failed", "plugin", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The permissions could not be saved.")
		return
	}
	a.SetFlash(w, r, "success", "Permissions saved for "+name+".")
	http.Redirect(w, r, a.pluginURL(name, "permissions"), http.StatusSeeOther)
}

// ---- plugin page (settings tab) ----

// pluginPageData is the Settings tab: the settings form of a plugin for its
// manager. ScreenLabel names the plugin's own screen tab, when it has one.
type pluginPageData struct {
	pluginHead
	Owner       bool
	HasSchema   bool
	Form        template.HTML
	ScreenLabel string
	Inactive    bool
	Summary     []ui.FieldError
}

// renderPlugin renders the Settings tab of p for the signed-in role. values
// are the form's current values (read only for an owner and a plugin with a
// settings schema).
func (a *Admin) renderPlugin(w http.ResponseWriter, r *http.Request, pa PluginAdmin, status int, p PluginInfo, values map[string]any, errs schemaform.Errors, openPath string) {
	owner := a.canObj(r.Context(), authz.ActionPluginManage, pluginObject(p.Name))
	d := pluginPageData{pluginHead: a.newPluginHead(r, p, "settings", owner), Owner: owner, Inactive: !p.Loaded && (p.Package == nil || (!p.Package.WidgetOnly && !p.Package.TagPack))}
	if a.mayOpenScreen(r.Context(), p) {
		d.ScreenLabel = screenLabel(p)
	}
	if d.Owner && len(p.SettingsSchema) > 0 {
		secrets, unreadable, err := pa.StoredSecrets(r.Context(), p.Name)
		if err != nil {
			a.logger().Error("load plugin secrets state failed", "plugin", p.Name, "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
			return
		}
		form, err := schemaform.Render(p.SettingsSchema, values, schemaform.Options{Errors: errs, OpenPath: openPath, Secrets: secrets, Unreadable: unreadable})
		if err != nil {
			a.logger().Error("render plugin settings form failed", "plugin", p.Name, "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings form of this plugin could not be built.")
			return
		}
		d.HasSchema, d.Form = true, form
	}
	for path, msgs := range errs {
		for _, m := range msgs {
			d.Summary = append(d.Summary, ui.FieldError{ID: strings.ReplaceAll(path, ".", "-"), Label: schemaform.Humanize(path[strings.LastIndex(path, ".")+1:]), Message: m})
		}
	}
	v := a.NewView(w, r, p.Name+" settings")
	v.Width = "narrow"
	v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: p.Name}}
	v.Data = d
	a.Render(w, r, status, "plugins/plugin", v)
}

// handlePluginsGo is the no-JS plugin select: it sends the owner or editor to
// the chosen plugin (an empty value is the list). The target is built from an
// installed plugin's name, never from the query, so an unknown value lands on
// the role's home.
func (a *Admin) handlePluginsGo(w http.ResponseWriter, r *http.Request) {
	role := userFrom(r.Context()).Role
	to := a.adminPath
	manage := a.can(r.Context(), authz.ActionPluginManage)
	if manage {
		to = a.adminPath + "/plugins"
	}
	if pa := a.deps.Growth.Plugins; pa != nil {
		if p, found := a.findPlugin(pa, r.URL.Query().Get("plugin")); found {
			obj := pluginObject(p.Name)
			canManage, canUI := a.canObj(r.Context(), authz.ActionPluginManage, obj), a.canObj(r.Context(), authz.ActionPluginUIAccess, obj)
			if canManage || (canUI && uiAllows(p, role)) {
				to = a.pluginURL(p.Name, pluginHomeTab(p, role, canManage, canUI))
			}
		}
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// handlePluginRedirect sends /admin/plugins/{name} to the plugin's first tab:
// its own screen when the user may open it, else Settings.
func (a *Admin) handlePluginRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, a.pluginHome(r, r.PathValue("name")), http.StatusFound)
}

// pluginHome is the plugin's first tab for the signed-in user. Without a plugin
// service or for an unknown plugin it is Settings (that page answers 503/404).
func (a *Admin) pluginHome(r *http.Request, name string) string {
	tab := "settings"
	if pa := a.deps.Growth.Plugins; pa != nil {
		if p, ok := a.findPlugin(pa, name); ok && a.mayOpenScreen(r.Context(), p) {
			tab = "app"
		}
	}
	return a.pluginURL(name, tab)
}

// pluginAppData is a plugin's own screen: its admin page in the frame.
type pluginAppData struct {
	pluginHead
	Owner bool
	UI    *pluginUIData
}

// handlePluginApp shows the plugin's own screen, the first tab of a plugin
// with an admin page, to the roles its ui admits (anything else answers like
// an unknown plugin).
func (a *Admin) handlePluginApp(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	p, found := a.findPlugin(pa, name)
	manage := a.canObj(r.Context(), authz.ActionPluginManage, pluginObject(name))
	var frame *pluginUIData
	if found && a.mayOpenScreen(r.Context(), p) {
		frame = a.pluginUIFor(r, p, userFrom(r.Context()).Role)
		if frame == nil { // admitted, but the frame could not be built (no session, ticket store down)
			back, label := a.adminPath, "Back to the admin"
			if manage {
				back, label = a.pluginURL(p.Name, "settings"), "Open its settings"
			}
			a.ErrorBack(w, r, http.StatusServiceUnavailable, "The plugin page could not be opened", "Something went wrong on our side. Try again in a moment.", back, label)
			return
		}
	}
	if frame == nil {
		if manage && found { // installed but no screen to open (not running, no ui, or not for them): Settings explains
			http.Redirect(w, r, a.pluginURL(p.Name, "settings"), http.StatusFound)
			return
		}
		if manage {
			a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed, or it is not available to you.", a.adminPath+"/plugins", "Back to plugins")
			return
		}
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed, or it is not available to you.", a.adminPath, "Back to the admin")
		return
	}
	d := pluginAppData{pluginHead: a.newPluginHead(r, p, "app", manage), Owner: manage, UI: frame}
	setCameraPolicy(w, d.UI)
	v := a.NewView(w, r, d.UI.Title) // a wide page: the app lays out for the full column
	if manage {
		v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: p.Name}}
	} else {
		v.Crumbs = []Crumb{{Label: d.UI.Title}}
	}
	v.Data = d
	a.Render(w, r, http.StatusOK, "plugins/app", v)
}

// pluginPermsData is the Permissions tab.
type pluginPermsData struct {
	pluginHead
	Perms        []permRow
	GrantedCount int
	// Askable counts the permissions that can be ticked (Perms minus Refused).
	Askable   int
	HooksText string
	// Granted is the "N of M allowed" gauge; nil when the plugin asks for nothing.
	Granted *ui.Progress
	// HasMail shows the Mail card: the plugin declares mail.send (granted or not).
	HasMail     bool
	MailPerHour string
	MailSent    int
	Summary     []ui.FieldError
	Errs        map[string]string
}

func (a *Admin) handlePluginPermissions(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	p, found := a.findPlugin(pa, r.PathValue("name"))
	if !found {
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed.", a.adminPath+"/plugins", "Back to plugins")
		return
	}
	a.renderPermissions(w, r, http.StatusOK, pa, p, nil, "")
}

// renderPermissions draws the Permissions tab. A refused Mail card save comes
// back through it with the field errors and the typed value.
func (a *Admin) renderPermissions(w http.ResponseWriter, r *http.Request, status int, pa PluginAdmin, p PluginInfo, errs []ui.FieldError, typed string) {
	d := pluginPermsData{pluginHead: a.newPluginHead(r, p, "permissions", true), HooksText: strings.Join(p.Hooks, ", "), Summary: errs, Errs: map[string]string{}}
	for _, e := range errs {
		d.Errs[e.ID] = e.Message
	}
	if d.HasMail = slices.Contains(p.Permissions, "mail.send"); d.HasMail {
		perHour, sent := pa.MailQuota(p.Name)
		d.MailPerHour, d.MailSent = strconv.Itoa(perHour), sent
		if errs != nil {
			d.MailPerHour = typed
		}
	}
	for _, perm := range p.Permissions {
		removed := sdk.RemovedPermission(sdk.Permission(perm))
		refused := removed || !sdk.ValidGrant(sdk.Permission(perm)) || slices.Contains(p.Refused, perm)
		g := !refused && slices.Contains(p.Granted, perm)
		d.Perms = append(d.Perms, permRow{Name: perm, Help: permtext.Help(perm), Granted: g, Refused: refused, Removed: removed})
		switch {
		case refused:
		case g:
			d.GrantedCount++
			d.Askable++
		default:
			d.Askable++
		}
	}
	if n := d.Askable; n > 0 {
		d.Granted = &ui.Progress{Label: "Permissions allowed", Kind: "neutral", Value: fmt.Sprintf("%d of %d", d.GrantedCount, n), Pct: float64(d.GrantedCount) / float64(n) * 100}
	}
	v := a.NewView(w, r, p.Name+" permissions")
	v.Width = "narrow"
	v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: p.Name, Href: a.pluginURL(p.Name, "settings")}, {Label: "Permissions"}}
	v.Data = d
	a.Render(w, r, status, "plugins/permissions", v)
}

const maxMailPerHour = 3600

// handlePluginMail saves the owner's recipients-per-hour quota for a plugin's
// mail.send. The plugin can read it, never change it.
func (a *Admin) handlePluginMail(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	p, found := a.findPlugin(pa, name)
	if !found || !slices.Contains(p.Permissions, "mail.send") {
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed or does not send mail.", a.adminPath+"/plugins", "Back to plugins")
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	typed := strings.TrimSpace(r.PostForm.Get("mail-per-hour"))
	n, err := strconv.Atoi(typed)
	if err != nil || n < 1 || n > maxMailPerHour {
		msg := fmt.Sprintf("Enter a whole number from 1 to %d.", maxMailPerHour)
		a.renderPermissions(w, r, http.StatusUnprocessableEntity, pa, p, []ui.FieldError{{ID: "mail-per-hour", Label: "Recipients per hour", Message: msg}}, typed)
		return
	}
	old, _ := pa.MailQuota(name)
	if err := pa.SetMailQuota(r.Context(), name, n); err != nil {
		a.logger().Error("save plugin mail quota failed", "plugin", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The mail quota could not be saved.")
		return
	}
	a.audit(r, "plugin.mail_quota", "plugin:"+name, map[string]any{"from": old, "to": n})
	a.SetFlash(w, r, "success", "Mail quota saved for "+name+".")
	http.Redirect(w, r, a.pluginURL(name, "permissions"), http.StatusSeeOther)
}

func (a *Admin) pluginWithSettings(w http.ResponseWriter, r *http.Request) (PluginAdmin, PluginInfo, bool) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return nil, PluginInfo{}, false
	}
	p, found := a.findPlugin(pa, r.PathValue("name"))
	if !found || len(p.SettingsSchema) == 0 {
		a.ErrorBack(w, r, http.StatusNotFound, "No settings", "That plugin is not installed or has no settings.", a.adminPath+"/plugins", "Back to plugins")
		return nil, PluginInfo{}, false
	}
	return pa, p, true
}

// handlePluginSettings shows a plugin's Settings tab to its manager, for every
// installed plugin. An editor whose plugin UI admits them is sent to the
// plugin's screen; anything else answers like an unknown plugin.
func (a *Admin) handlePluginSettings(w http.ResponseWriter, r *http.Request) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return
	}
	role := userFrom(r.Context()).Role
	p, found := a.findPlugin(pa, r.PathValue("name"))
	obj := pluginObject(r.PathValue("name"))
	manage := a.canObj(r.Context(), authz.ActionPluginManage, obj)
	if !found || (!manage && !(a.canObj(r.Context(), authz.ActionPluginUIAccess, obj) && uiAllows(p, role))) {
		if manage {
			a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed, or it is not available to you.", a.adminPath+"/plugins", "Back to plugins")
			return
		}
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed, or it is not available to you.", a.adminPath, "Back to the admin")
		return
	}
	if !manage {
		http.Redirect(w, r, a.pluginURL(p.Name, "app"), http.StatusFound)
		return
	}
	var values map[string]any
	if len(p.SettingsSchema) > 0 {
		var err error
		if values, err = pa.Settings(r.Context(), p.Name); err != nil {
			a.logger().Error("load plugin settings failed", "plugin", p.Name, "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
			return
		}
	}
	a.renderPlugin(w, r, pa, http.StatusOK, p, values, nil, "")
}

// pluginSettingsChanged names the settings whose value differs from the stored
// one. A write-only secret is posted empty to keep it, so it counts only when
// a new value was typed or the clear box was ticked. Values never leave here.
func pluginSettingsChanged(schema []byte, prev, values map[string]any) []string {
	writeOnly := map[string]bool{}
	if root, err := schemaform.ParseSchema(schema); err == nil {
		for _, prop := range root.Props {
			writeOnly[prop.Name] = prop.Node.WriteOnly
		}
	}
	out := []string{}
	for k, v := range values {
		if writeOnly[k] {
			if s, isStr := v.(string); isStr && s == "" {
				continue
			}
		} else if reflect.DeepEqual(v, prev[k]) {
			continue
		}
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (a *Admin) handlePluginSettingsSave(w http.ResponseWriter, r *http.Request) {
	pa, p, ok := a.pluginWithSettings(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	prev, err := pa.Settings(r.Context(), p.Name)
	if err != nil {
		a.logger().Error("load plugin settings failed", "plugin", p.Name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	values, errs := schemaform.Decode(p.SettingsSchema, r.PostForm, prev, schemaform.Options{})
	// A ticked "clear" box removes a write-only value (null); an empty field
	// keeps it. Typed secrets are never sent back to the page.
	if root, perr := schemaform.ParseSchema(p.SettingsSchema); perr == nil {
		for _, prop := range root.Props {
			if prop.Node.WriteOnly && r.PostForm.Get(prop.Name+"__clear") == "1" {
				values[prop.Name] = nil
			}
		}
	}
	if schemaform.Structural(r.PostForm) {
		a.renderPlugin(w, r, pa, http.StatusOK, p, values, nil, "")
		return
	}
	// No separate schema check here: write-only secrets are posted empty, and
	// SaveSettings restores them from the stored settings before it validates.
	if len(errs) == 0 {
		errs, err = pa.SaveSettings(r.Context(), p.Name, values)
		if err != nil {
			a.logger().Error("save plugin settings failed", "plugin", p.Name, "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be saved.")
			return
		}
	}
	if len(errs) > 0 {
		a.renderPlugin(w, r, pa, http.StatusUnprocessableEntity, p, values, errs, "")
		return
	}
	a.invalidate(r.Context())
	a.audit(r, "plugin.settings", "plugin:"+p.Name, map[string]any{"keys": pluginSettingsChanged(p.SettingsSchema, prev, values)})
	a.SetFlash(w, r, "success", "Settings saved for "+p.Name+".")
	http.Redirect(w, r, a.pluginURL(p.Name, "settings"), http.StatusSeeOther)
}
