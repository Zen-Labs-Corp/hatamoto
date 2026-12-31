package admin

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/permtext"
)

// developerTooltip is what a Developer badge means.
const developerTooltip = "Signed by a registered developer. Not reviewed by Hatamoto."

// pluginsNow is the clock of the plugin pages ("refreshed N ago"); tests pin it.
var pluginsNow = time.Now

// mountPluginBrowse registers the Browse pages and the registry refresh
// (owner only).
func (a *Admin) mountPluginBrowse(owner *httpx.Group) {
	owner.HandleFunc("GET /plugins/browse", a.handleBrowse)
	// The detail page is /plugins/<name>/about, not under /plugins/browse/:
	// GET /plugins/browse/{name} is ambiguous with GET /plugins/{name}/settings
	// and the like, and the mux refuses such a pair at mount.
	owner.HandleFunc("GET /plugins/{name}/about", a.handleBrowseDetail)
	owner.HandleFunc("POST /plugins/check-updates", a.handleCheckUpdates)
}

// browseFacet is one checkbox of the filter column.
type browseFacet struct {
	Value, Label string
	Checked      bool
	// Chip is the label of the removable chip when it differs from Label.
	Chip string
}

// browseCard is one plugin card.
type browseCard struct {
	Name, Title, Author, Description, Href, Initial string
	FirstParty                                      bool
	// Developer marks an entry of the developer index; DeveloperNote is the
	// visible line under the byline (a card is a link, so no tooltip).
	Developer     bool
	DeveloperNote string
	// Action is the label in the card footer: Install, Installed or Update.
	Action string
	// Meta is the muted mono line under the name: the permission count,
	// prefixed "First-party · " for first-party plugins.
	Meta string
}

// browseGroup is one checkbox group of the Filters popover.
type browseGroup struct {
	Name, Label string
	Facets      []browseFacet
}

// browseHideSwitch is the Hide installed switch of the Filters popover. It
// posts hide=1 when on and hide=0 when off.
type browseHideSwitch struct {
	Name, Label, Value, OffValue string
	Checked                      bool
}

// browseToolbar is the data of the single Browse toolbar: publisher
// segmented, Filters popover, sort, and the chips and links under the count.
type browseToolbar struct {
	BaseURL   string
	Segmented ui.Segmented
	// PopoverFilters and PrimaryFilters feed hm/filterbar: the Groups and Hide
	// in popover form, and the sort select.
	PopoverFilters, PrimaryFilters []ui.Filter
	// Groups are the popover checkbox groups (permissions, then categories
	// when any plugin has one); Hide is the switch below them.
	Groups []browseGroup
	Hide   browseHideSwitch
	Sort   ui.Filter
	// Chips are the filters the user set (permissions, categories); the
	// default hide is never a chip.
	Chips     []ui.Chip
	ClearHref string
	// FilterCount is the number of active popover filters, the default hide
	// included, for the Filters button.
	FilterCount int
	// InstalledHidden and InstalledTotal feed the muted line under the count.
	InstalledHidden, InstalledTotal      int
	ShowInstalledHref, HideInstalledHref string
	ShowInstalledActions                 []ui.Button
}

type pluginBrowsePage struct {
	Host, Refreshed string
	Off             bool
	Err             string
	Query           BrowseQuery
	Tiers, Perms    []browseFacet
	Cats            []browseFacet
	HideInstalled   bool
	SortOptions     []ui.Option
	Cards, Featured []browseCard
	Pager           ui.Pagination
	Total           int
	Filtered        bool
	ClearActions    []ui.Button
	Toolbar         browseToolbar
	RefreshReturn   string
}

func (a *Admin) handleBrowse(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	reg := pk.Registry(r.Context())
	q := ParseBrowseQuery(r.URL.Query())
	q.Types, q.Feats = nil, nil
	res := RunBrowse(reg.Entries, q)
	base := a.adminPath + "/plugins/browse"
	d := pluginBrowsePage{
		Host: reg.Host, Off: reg.Off, Err: reg.Err, Query: q, HideInstalled: q.HideInstalled,
		Total: res.Total, Filtered: res.Filtered, ClearActions: []ui.Button{{Label: "Clear filters", Href: base}}, RefreshReturn: "browse",
		Tiers: []browseFacet{
			{Value: "first-party", Label: "First-party", Checked: slices.Contains(q.Tiers, "first-party")},
			{Value: "community", Label: "Community", Checked: slices.Contains(q.Tiers, "community")},
		},
		Perms: []browseFacet{
			{Value: browsePermNoNet, Label: "No network access", Checked: slices.Contains(q.Perms, browsePermNoNet)},
			{Value: browsePermNoScripts, Label: "No front-end scripts", Checked: slices.Contains(q.Perms, browsePermNoScripts)},
		},
		SortOptions: []ui.Option{
			{Value: browseSortName, Label: "Name A to Z", Selected: q.Sort == browseSortName},
			{Value: browseSortNameDesc, Label: "Name Z to A", Selected: q.Sort == browseSortNameDesc},
		},
	}
	for _, c := range res.Facets.Categories {
		d.Cats = append(d.Cats, browseFacet{Value: c, Label: c, Checked: slices.Contains(q.Cats, c)})
	}
	groups := []browseGroup{{Name: "perm", Label: "Permissions", Facets: d.Perms}}
	if res.Facets.HasCategories {
		groups = append(groups, browseGroup{Name: "cat", Label: "Category", Facets: d.Cats})
	}
	d.Toolbar = browseToolbarFor(base, q, res, groups, d.SortOptions, reg.DeveloperAvail)
	if !reg.FetchedAt.IsZero() {
		d.Refreshed = agoText(pluginsNow().Sub(reg.FetchedAt))
	}
	res.Pager.BaseURL, res.Pager.Query = base, q.Values()
	d.Pager = res.Pager
	for _, e := range res.Items {
		d.Cards = append(d.Cards, a.browseCard(e))
	}
	for _, e := range res.Featured {
		d.Featured = append(d.Featured, a.browseCard(e))
	}
	v := a.NewView(w, r, "Browse plugins")
	v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: "Browse"}}
	v.Data = d
	a.Render(w, r, http.StatusOK, "plugins/browse", v)
}

// browseToolbarFor builds the toolbar from the parsed query, the result page,
// the popover checkbox groups and the sort options.
// developer adds the Developer publisher when the developer index is offered.
func browseToolbarFor(base string, q BrowseQuery, res BrowsePage, groups []browseGroup, sortOptions []ui.Option, developer bool) browseToolbar {
	href := func(v url.Values) string {
		if len(v) == 0 {
			return base
		}
		return base + "?" + v.Encode()
	}
	hidden, shown := q, q
	hidden.HideInstalled, shown.HideInstalled = true, false
	tb := browseToolbar{
		Segmented: ui.Segmented{Mode: "radio", Label: "Publisher", Name: "tier", Items: []ui.SegmentedItem{
			{Label: "All", Value: "", Pressed: len(q.Tiers) != 1},
			{Label: "First-party", Value: packages.TierFirstParty, Pressed: slices.Equal(q.Tiers, []string{packages.TierFirstParty})},
			{Label: "Community", Value: packages.TierCommunity, Pressed: slices.Equal(q.Tiers, []string{packages.TierCommunity})},
		}},
		Groups:  groups,
		Hide:    browseHideSwitch{Name: "hide", Label: "Hide installed", Value: "1", OffValue: "0", Checked: q.HideInstalled},
		Sort:    ui.Filter{Name: "sort", Label: "Sort", Options: sortOptions},
		BaseURL: base, ClearHref: base, InstalledHidden: res.InstalledHidden, InstalledTotal: res.InstalledTotal,
		ShowInstalledHref: href(shown.Values()), HideInstalledHref: href(hidden.Values()),
	}
	if developer {
		tb.Segmented.Items = append(tb.Segmented.Items, ui.SegmentedItem{Label: "Developer", Value: packages.TierDeveloper, Pressed: slices.Equal(q.Tiers, []string{packages.TierDeveloper})})
	}
	for _, g := range tb.Groups {
		for _, f := range g.Facets {
			if f.Checked {
				tb.Chips = append(tb.Chips, ui.Chip{Label: cmp.Or(f.Chip, f.Label), RemoveHref: href(q.WithoutValue(g.Name, f.Value))})
			}
		}
	}
	tb.PrimaryFilters = []ui.Filter{tb.Sort}
	for _, g := range tb.Groups {
		f := ui.Filter{Name: g.Name, Label: g.Label, Control: "checkbox"}
		for _, fc := range g.Facets {
			f.Options = append(f.Options, ui.Option{Value: fc.Value, Label: fc.Label, Selected: fc.Checked})
		}
		tb.PopoverFilters = append(tb.PopoverFilters, f)
	}
	tb.PopoverFilters = append(tb.PopoverFilters, ui.Filter{Name: tb.Hide.Name, Label: tb.Hide.Label, Control: "switch", Value: tb.Hide.Value, OffValue: tb.Hide.OffValue, Checked: tb.Hide.Checked})
	tb.ShowInstalledActions = []ui.Button{{Label: "Show installed", Href: tb.ShowInstalledHref}}
	tb.FilterCount = len(tb.Chips)
	if q.HideInstalled {
		tb.FilterCount++
	}
	return tb
}

// browseCard shapes a registry entry for the card grid.
func (a *Admin) browseCard(e RegistryEntry) browseCard {
	c := browseCard{
		Name: e.Name, Title: e.Title, Author: e.Author, Description: e.Description,
		Href: a.pluginURL(e.Name, "about"), FirstParty: e.Tier == "first-party", Action: "Install",
	}
	if e.Developer {
		c.Developer, c.DeveloperNote = true, developerTooltip
		c.Author = strings.TrimPrefix(e.Author, "@")
	}
	if c.Title == "" {
		c.Title = e.Name
	}
	c.Description = stripTitlePrefix(c.Title, c.Description)
	r, _ := utf8.DecodeRuneInString(c.Title)
	c.Initial = string(unicode.ToUpper(r))
	switch n := len(e.Permissions); {
	case n == 0:
		c.Meta = "No permissions"
	case n == 1:
		c.Meta = "1 permission"
	default:
		c.Meta = fmt.Sprintf("%d permissions", n)
	}
	if len(e.Tags) > 0 {
		c.Meta = "Tag pack · Adds a script"
	}
	switch {
	case c.FirstParty:
		c.Meta = "First-party · " + c.Meta
	case c.Developer:
		c.Meta = "Developer · " + c.Meta
	}
	switch {
	case e.Update:
		c.Action = "Update"
	case e.Installed:
		c.Action = "Installed"
	}
	return c
}

// handleCheckUpdates re-reads the registry now instead of waiting for the
// cache, then goes back to the page the request came from.
func (a *Admin) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	reg := pk.RefreshRegistry(r.Context())
	switch {
	case reg.Off:
		a.SetFlash(w, r, "info", "No registry is set up, so there is nothing to check.")
	case reg.Err != "":
		a.SetFlash(w, r, "error", "The registry could not be reached.")
	default:
		a.SetFlash(w, r, "success", "Checked for updates.")
	}
	to := a.adminPath + "/plugins"
	switch r.PostFormValue("return") {
	case "browse":
		to += "/browse"
	case "theme-browse":
		to = a.adminPath + "/theme/browse"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// detailPrimary is the header's POST action: Install or Review update.
type detailPrimary struct {
	// Href makes the primary a link (Activate…, Settings) instead of a POST.
	Href   string
	Post   string
	Fields map[string]string
	Label  string
	Icon   string
}

type pluginDetailPage struct {
	Entry    RegistryEntry
	Title    string
	Byline   string
	Badge    *ui.Badge
	About    []string
	Can      []promptStatement
	Tags     []tagCard // tag pack: shown instead of the permission list
	Size     string
	Homepage string
	Source   string
	Primary  *detailPrimary
	Actions  []ui.Button
	// DeveloperNote is the line a developer package carries on its page.
	DeveloperNote string
	// InstallOff replaces Primary with a disabled button and a link to
	// Package security: a developer package while the switch is off.
	InstallOff   *detailPrimary
	SecurityHref string
	// Versions is the Versions disclosure of an installed plugin (nil: nothing to show).
	Versions *pluginVersionsView
}

// handleBrowseDetail is the no-script detail page of a registry plugin. A
// request from the panel (HX-Request) gets the main block only.
func (a *Admin) handleBrowseDetail(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	browse := a.adminPath + "/plugins/browse"
	reg := pk.Registry(r.Context())
	switch {
	case reg.Off:
		a.ErrorBack(w, r, http.StatusNotFound, "No registry is set up", "Set HATAMOTO_REGISTRY_URL to browse packages.", a.adminPath+"/plugins", "Back to plugins")
		return
	case reg.Err != "":
		a.ErrorBack(w, r, http.StatusServiceUnavailable, "The registry is not reachable right now", "Installed plugins keep working. Try again in a moment.", browse, "Back to browse")
		return
	}
	name := r.PathValue("name")
	i := slices.IndexFunc(reg.Entries, func(e RegistryEntry) bool { return e.Kind == "plugin" && e.Name == name })
	if i < 0 {
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "The registry does not list a plugin with that name.", browse, "Back to browse")
		return
	}
	e := reg.Entries[i]
	d := pluginDetailPage{
		Entry: e, Title: e.Title,
		Homepage: httpURL(e.Homepage), Source: httpURL(e.Source),
	}
	if d.Title == "" {
		d.Title = e.Name
	}
	if e.Tier == "first-party" {
		d.Badge = &ui.Badge{Label: "First-party", Plain: true}
	}
	if e.Author != "" {
		d.Byline = "By " + e.Author
	}
	if e.Developer {
		d.Badge = &ui.Badge{Label: "Developer", Plain: true}
		if e.Author != "" {
			d.Byline = "By @" + strings.TrimPrefix(e.Author, "@")
		}
		d.DeveloperNote = developerNote(e.SignerKeyID)
	}
	if e.Size > 0 {
		d.Size = humanSize(e.Size)
	}
	about := e.About
	if about == "" {
		about = stripTitlePrefix(cmp.Or(e.Title, e.Name), e.Description)
	}
	for _, para := range strings.Split(about, "\n") {
		if para = strings.TrimSpace(para); para != "" {
			d.About = append(d.About, para)
		}
	}
	d.Can = promptStatements(permtext.Group(e.Permissions, false, false).Can, nil)
	d.Tags = tagCards(e.Tags)
	fetch := a.adminPath + "/plugins/fetch"
	switch {
	case e.Update:
		d.Primary = &detailPrimary{Post: fetch, Fields: map[string]string{"name": e.Name}, Label: "Review update"}
	case !e.Installed:
		d.Primary = &detailPrimary{Post: fetch, Fields: map[string]string{"name": e.Name}, Label: "Install…"}
	}
	if e.Developer && d.Primary != nil && !pk.AllowDeveloper(r.Context()) {
		// UX only: the server refuses a developer package while the switch is off.
		d.InstallOff, d.Primary = d.Primary, nil
		d.SecurityHref = a.adminPath + "/plugins/security"
	}
	if e.Installed {
		d.Actions = []ui.Button{{Label: "Settings", Href: a.pluginURL(e.Name, "settings")}}
		d.Versions = a.pluginVersions(r, pk, e.Name)
	}
	v := a.NewView(w, r, d.Title)
	v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: "Browse", Href: browse}, {Label: d.Title}}
	v.Data = d
	a.Render(w, r, http.StatusOK, "plugins/browse-detail", v)
}

// developerNote is the line under a developer package's header.
func developerNote(keyID string) string {
	if keyID == "" {
		return "Not reviewed by Hatamoto."
	}
	return "Not reviewed by Hatamoto. Signed by key " + keyID + "."
}

// httpURL returns s when it is an absolute http or https address, else "".
func httpURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

// stripTitlePrefix drops a leading "<title>:" (any case) from a registry
// description, so the card does not repeat its own heading, and capitalises
// the first letter that follows. Anything else is returned trimmed only.
func stripTitlePrefix(title, desc string) string {
	desc = strings.TrimSpace(desc)
	if title == "" || len(desc) <= len(title) || !strings.EqualFold(desc[:len(title)], title) || desc[len(title)] != ':' {
		return desc
	}
	rest := strings.TrimSpace(desc[len(title)+1:])
	if rest == "" {
		return desc
	}
	r, n := utf8.DecodeRuneInString(rest)
	return string(unicode.ToUpper(r)) + rest[n:]
}
