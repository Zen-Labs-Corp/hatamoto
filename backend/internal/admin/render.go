package admin

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/runenv"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/web"
)

// pageSet is one page template plus the shared layouts and partials, parsed
// into its own set so pages never collide on {{define "main"}}. base holds the
// layouts and partials, parsed once and never executed (with embedded templates
// it is shared by every Admin in the process). A page is cloned from it, parsed
// and bound to the Admin's funcs on first use only: html/template escapes a set
// in place the first time it runs, and most pages are never visited. At most
// maxExecSets executable copies are kept per Admin (see execLRU); an evicted
// page is rebuilt on its next visit.
type pageSet struct {
	fsys fs.FS
	file string
	base *template.Template
	fm   template.FuncMap
	lru  *execLRU
	t    *template.Template // guarded by lru.mu
	// pinned sets stay built once used and are not counted against maxExecSets.
	pinned bool
}

// maxExecSets bounds the executable page sets kept alive in the LRU: each is
// about 2 MiB once escaped, and admin pages are visited rarely. Three keeps a
// dashboard -> list -> edit cycle hitting; with two, strict LRU misses on every
// request of such a cycle. The partials and the error pages are pinned instead
// (pageSet.pinned): they are used from every page, so they would evict the
// page being worked on, and they stay built once used.
const maxExecSets = 3

// execLRU tracks the page sets of one Admin that hold an executable copy, most
// recently used last. Its mutex guards the list and every pageSet.t, so a set
// is never evicted while it is being built. A request that already holds a set
// keeps executing it after its pageSet drops the pointer.
type execLRU struct {
	mu   sync.Mutex
	used []*pageSet
}

// touch moves ps to the most recent end of the LRU; lru.mu is held.
func (ps *pageSet) touch() {
	u := ps.lru.used
	for i, o := range u {
		if o == ps {
			u = append(u[:i], u[i+1:]...)
			break
		}
	}
	ps.lru.used = append(u, ps)
}

// tmpl returns this Admin's executable copy of the page set, building it when
// it has none. A pageSet with no file is the layouts and partials alone.
func (ps *pageSet) tmpl() (*template.Template, error) {
	ps.lru.mu.Lock()
	defer ps.lru.mu.Unlock()
	if ps.t != nil {
		if !ps.pinned {
			ps.touch()
		}
		return ps.t, nil
	}
	t, err := ps.base.Clone()
	if err != nil {
		// base is never executed, so Clone cannot fail.
		return nil, fmt.Errorf("admin template %s: %w", ps.file, err)
	}
	if ps.file != "" {
		body, err := fs.ReadFile(ps.fsys, ps.file)
		if err != nil {
			return nil, fmt.Errorf("admin template %s: %w", ps.file, err)
		}
		if _, err := t.New("page").Parse(string(body)); err != nil {
			return nil, fmt.Errorf("admin template %s: %w", ps.file, err)
		}
	}
	ps.t = t.Funcs(ps.fm)
	if ps.pinned {
		return ps.t, nil
	}
	ps.touch()
	for len(ps.lru.used) > maxExecSets {
		ps.lru.used[0].t = nil
		ps.lru.used = ps.lru.used[1:]
	}
	return ps.t, nil
}

// pageSources is what an Admin tree yields without parsing any page: the
// shared base set and the page files by key.
type pageSources struct {
	fsys  fs.FS
	base  *template.Template
	files map[string]string
}

// embedded caches what build derives from the embedded admin tree (no template
// dir): it cannot change within a process. The assets are keyed by admin path,
// the URL prefix they are built for.
var embedded struct {
	once   sync.Once
	srcs   *pageSources
	err    error
	mu     sync.Mutex
	assets map[string]*Assets
}

// Crumb is one breadcrumb.
type Crumb = ui.Crumb

// ViewOnDate is the top bar's "View site on a date" control: the form's action
// and the site's time zone name for the help text.
type ViewOnDate struct{ Action, Zone string }

// SharePreview is the top bar's "Share a preview site" control: the create form's action, the list page and the CSRF token.
type SharePreview struct {
	Action, ListHref, CSRF string
	Lifetimes              []ui.RadioCardItem
}

// View is the root template data of every page. Partials never read it
// implicitly: they take explicit dict arguments.
type View struct {
	// areas is the area set of the Admin that built the view; nil means the shared one.
	areas []*adminArea
	// vw answers what the signed-in user may do; viewer() falls back for test-built Views.
	vw    viewer
	Title string
	// ContinueTo, when set, is an address the page opens by itself (a meta refresh, which the
	// content security policy does not govern): same-origin, or the validated redirect address
	// of an MCP client (ADR 0020 §4).
	ContinueTo string
	Crumbs     []Crumb
	// ViewOnDate is the top bar's "View site on a date" control; nil hides it.
	ViewOnDate *ViewOnDate
	// SharePreview is the top bar's "Share a preview site" control; nil hides it.
	SharePreview *SharePreview
	// Branch is the top bar's branch switcher and the branch strip; nil hides both.
	Branch   *BranchChrome
	SiteName string
	// Brand is the admin branding (name, logo, accent, managed-by line); its
	// Name is SiteName.
	Brand brandView
	// SiteURL is the public site the sidebar's "Open site" button opens.
	SiteURL string
	Lang    string
	// Dir is "ltr" or "rtl", from Lang.
	Dir   string
	Theme string
	// Density is "compact" or "comfortable"; only compact renders an attribute.
	Density string
	Path    string
	// adminPath is the admin URL prefix of the instance that built the view;
	// use prefix(), which falls back to the default for a hand-made View.
	adminPath string
	// loc is the admin text of Lang; the zero value means English.
	loc i18n.Localizer
	// speculation is the instance's prebuilt speculation rules JSON; empty for a hand-made View.
	speculation template.HTML
	// appVersion is the running build as the colophon shows it ("v1.4.2" or
	// "dev build"); read it with AppVersion.
	appVersion string
	Nonce      string
	CSRF       string
	Assets     *Assets
	Scripts    []string // extra vendored scripts, e.g. "sortablejs"
	// AreaCarry is the query the secondary sidebar's links and phone select
	// keep (the analytics range and compare switch); empty elsewhere.
	AreaCarry url.Values
	// Modules are the page's entry modules beyond "@hm/admin", declared by the
	// page template's "modules" block; Render fills them in. The head preloads
	// their static import closure.
	Modules []string
	Flash   *Flash
	User    *CurrentUser
	Nav     []NavEntry // flat; breadcrumbs read it, the sidebar uses NavGroups
	// Section and Tab place the page in the Settings frame (IDs from
	// settingsRegistry); empty means the page is not a Settings page.
	Section, Tab string
	// localeCount is the number of configured locales on a multi-locale site
	// (0 otherwise); the Locales section of the Settings sidebar shows it.
	localeCount int
	// pluginNav is the Plugins subnav, set by NewView on /admin/plugins* pages.
	pluginNav []PluginNavEntry
	// entityNav is the Entities subnav and entityManage whether it links to the
	// entity types settings (owner); renderEntities sets both on the list page.
	entityNav    []EntityNavEntry
	entityManage bool
	Wide         bool // bare layout: wider panel
	// Width is the page column in the shell: "narrow" (one readable form
	// column), "compact" (the same column, kept at that width inside settings),
	// "wide" (tables, grids, charts; the default) or "full"
	// (editors). Render normalises anything else to "wide".
	Width string
	// Refresh, in seconds, reloads the page without JavaScript (a live status
	// page); htmx pages poll instead.
	Refresh int
	// SiteNotices shows the site-level notices (setup, site address, updates, admin address, stats, export, modules).
	SiteNotices bool
	// NoSiteAddress asks the owner to set the site address (emails need it).
	NoSiteAddress bool
	// SetupPending reminds the owner that the wizard was not finished.
	SetupPending bool
	// SkipMarkupHooks keeps the markup scan from adding modules: a page whose
	// markup carries hooks it must not load code for (the builder shell, whose
	// no-JS outline sits in <noscript>) declares what it needs itself.
	SkipMarkupHooks bool
	// UpdateBanner is the owner's update notice (nil when nothing needs
	// attention); NewView fills it for owner GET requests off the Updates page.
	UpdateBanner *UpdateBanner
	// AddressBanner nags the owner about a weak admin address nobody accepted
	// (nil otherwise); NewView fills it for owner GET requests off the Security pages.
	AddressBanner *AddressBanner
	// AccessBanner tells owners and editors the public site is not open to
	// visitors (nil while it is open); NewView fills it on GET requests.
	AccessBanner *AccessBanner
	// ExportBanner tells the owner the last static export failed (nil
	// otherwise); NewView fills it for owner GET requests on the dashboard and
	// the Hosting page.
	ExportBanner *ExportBanner
	// DemoBanner is the public demo notice ("" outside demo mode).
	DemoBanner string
	// StagingBanner is the HATAMOTO_ENV=staging notice ("" otherwise).
	StagingBanner string
	// DemoPitch is the demo's note for this section (HATAMOTO_DEMO_PITCH_FILE),
	// nil outside demo mode or when the file has none for it.
	DemoPitch *DemoPitch
	Data      any // page-specific data
	// ModuleBanners are the owner notices of compiled-in modules (GET only).
	ModuleBanners []ModuleBanner
}

// DemoPitch is a demo note as the shell renders it.
type DemoPitch struct {
	Key, Title, Body, Footnote string
}

// NavGroups is the sidebar: Nav folded into titled groups.
func (v *View) NavGroups() []NavGroup { return GroupNav(v.Nav) }

// Preloads is the modulepreload list of the page: the static import closure of
// the admin entry plus the page's declared entry modules (see BootModules).
func (v *View) Preloads() []Preload {
	if v.Assets == nil {
		return nil
	}
	p, _ := v.Assets.Preloads(append([]string{"@hm/admin"}, v.Modules...))
	return p
}

// BootModules are the page's own screen modules (top-level "@hm/name"
// specifiers) as <script type="module"> tags. The nested editor modules
// ("@hm/editor/kit", "@hm/canvas/host") are only preloaded: the screen module
// imports them itself.
func (v *View) BootModules() []Preload {
	if v.Assets == nil {
		return nil
	}
	var out []Preload
	for _, m := range v.Modules {
		if strings.Contains(strings.TrimPrefix(m, "@hm/"), "/") {
			continue
		}
		if p, ok := v.Assets.Module(m); ok {
			out = append(out, p)
		}
	}
	return out
}

// pageModules runs the page template's optional "modules" block: a
// whitespace-separated list of import-map specifiers, e.g.
// {{define "modules"}}@hm/editor/kit @hm/editor/slash{{end}}.
func pageModules(t *template.Template, as *Assets) ([]string, error) {
	mt := t.Lookup("modules")
	if mt == nil {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := mt.Execute(&buf, nil); err != nil {
		return nil, err
	}
	mods := strings.Fields(buf.String())
	if as != nil {
		if _, err := as.Preloads(mods); err != nil {
			return nil, err
		}
	}
	return mods, nil
}

// pageScripts runs the page template's optional "scripts" block: a
// whitespace-separated list of classic vendored scripts the page needs beyond
// htmx, e.g. {{define "scripts"}}sortablejs{{end}}.
func pageScripts(t *template.Template) ([]string, error) {
	st := t.Lookup("scripts")
	if st == nil {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := st.Execute(&buf, nil); err != nil {
		return nil, err
	}
	return strings.Fields(buf.String()), nil
}

// markupHooks maps a data-hm-* hook found in a page's markup to the entry
// modules and vendored scripts that give it behaviour. Schemaform output can
// land on any page (entity editor, theme and plugin settings), so the needs
// are read from the rendered HTML instead of listed per page.
var markupHooks = []struct {
	marker  string
	modules []string
	scripts []string
}{
	{`data-hm-editor="tiptap"`, []string{"@hm/editors"}, nil},
	{`data-hm-editor="html"`, []string{"@hm/editors"}, nil},
	{`data-hm-sortable`, []string{"@hm/repeater"}, []string{"sortablejs"}},
	{`data-hm-orderlist`, []string{"@hm/ordering"}, []string{"sortablejs"}},
	{`data-hm-repeater`, []string{"@hm/repeater"}, nil},
	{`data-hm-entityref`, []string{"@hm/entityref"}, nil},
	{`data-hm-media-picker`, []string{"@hm/content"}, nil},
	{`data-hm-pluginframe`, []string{"@hm/pluginframe"}, nil},
}

// addMarkupNeeds adds the modules and scripts body's hooks need and reports
// whether it added any.
func (v *View) addMarkupNeeds(body string) bool {
	added := false
	for _, h := range markupHooks {
		if !strings.Contains(body, h.marker) {
			continue
		}
		for _, m := range h.modules {
			if !slices.Contains(v.Modules, m) {
				v.Modules, added = append(v.Modules, m), true
			}
		}
		for _, s := range h.scripts {
			if !slices.Contains(v.Scripts, s) {
				v.Scripts, added = append(v.Scripts, s), true
			}
		}
	}
	return added
}

// HTMXConfig is the content of <meta name="htmx-config">: nonces for what htmx
// injects, no eval, no script tags, no history snapshots (stale CSRF / secrets).
func (v *View) HTMXConfig() string {
	b, _ := jsonx.Marshal(map[string]any{
		"includeIndicatorStyles": false,
		"inlineScriptNonce":      v.Nonce,
		"inlineStyleNonce":       v.Nonce,
		"allowEval":              false,
		"allowScriptTags":        false,
		"historyCacheSize":       0,
		// Validation errors come back as 422 and are swapped in place; other
		// 4xx/5xx are reported as toasts by the server (HX-Reswap: none).
		"responseHandling": []map[string]any{
			{"code": "204", "swap": false},
			{"code": "[23]..", "swap": true},
			{"code": "422", "swap": true, "error": false},
			{"code": "[45]..", "swap": false, "error": true},
		},
		"refreshOnHistoryMiss": true,
	})
	return string(b)
}

// funcMap is per instance because adminPath closes over the prefix.
func (a *Admin) funcMap() template.FuncMap {
	return template.FuncMap{
		// adminPath() is the prefix; adminPath "users" .ID joins parts under it.
		"adminPath":   func(parts ...string) string { return a.url(parts...) },
		"tr":          adminTr,
		"localized":   localized,
		"trText":      adminTrText,
		"trScript":    adminTrScript,
		"fmtDate":     fmtDate,
		"fmtDateTime": fmtDateTime,
		"fmtTime":     fmtTime,
		"dict": func(kv ...any) (map[string]any, error) {
			if len(kv)%2 != 0 {
				return nil, fmt.Errorf("dict: odd number of arguments")
			}
			m := make(map[string]any, len(kv)/2)
			for i := 0; i < len(kv); i += 2 {
				k, ok := kv[i].(string)
				if !ok {
					return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
				}
				m[k] = kv[i+1]
			}
			return m, nil
		},
		"icon":        iconSVG,
		"callKind":    calloutKind,
		"callIcon":    calloutIcon,
		"streq":       func(a any, b string) bool { s, _ := a.(string); return s == b },
		"required":    required,
		"optgroup":    optGroup,
		"describedby": describedBy,
		"attrs":       attrs,
		"attrmap": func(kv ...string) map[string]string {
			m := make(map[string]string, len(kv)/2)
			for i := 0; i+1 < len(kv); i += 2 {
				m[kv[i]] = kv[i+1]
			}
			return m
		},
		"crumbs": crumbList,
		"list":   func(v ...any) []any { return v },
		"add":    func(a, b int) int { return a + b },
		"sub":    func(a, b int) int { return a - b },
		"join":   strings.Join,
		"cond": func(c bool, a, b any) any {
			if c {
				return a
			}
			return b
		},
	}
}

func (a *Admin) build() error {
	as, err := a.buildAssets()
	if err != nil {
		return fmt.Errorf("admin assets: %w", err)
	}
	var srcs *pageSources
	if a.deps.Dir == "" {
		embedded.once.Do(func() { embedded.srcs, embedded.err = newPageSources(a.adminFS) })
		srcs, err = embedded.srcs, embedded.err
	} else {
		srcs, err = newPageSources(a.adminFS)
	}
	if err != nil {
		return err
	}
	fm := a.funcMap()
	lru := &execLRU{}
	pages := make(map[string]*pageSet, len(srcs.files))
	for key, file := range srcs.files {
		pages[key] = &pageSet{fsys: srcs.fsys, file: file, base: srcs.base, fm: fm, lru: lru, pinned: strings.HasPrefix(key, "errors/")}
	}
	a.modulePageSets(pages, srcs, fm, lru)
	a.mu.Lock()
	a.assets, a.pages, a.loaded = as, pages, true
	a.partials = &pageSet{base: srcs.base, fm: fm, lru: lru, pinned: true}
	a.mu.Unlock()
	return nil
}

// buildAssets builds the asset bundle, once per admin path for the embedded tree.
func (a *Admin) buildAssets() (*Assets, error) {
	if a.deps.Dir != "" {
		return buildAssets(a.adminFS, web.Vendor(), a.adminPath)
	}
	embedded.mu.Lock()
	defer embedded.mu.Unlock()
	if as, ok := embedded.assets[a.adminPath]; ok {
		return as, nil
	}
	as, err := buildAssets(a.adminFS, web.Vendor(), a.adminPath)
	if err != nil {
		return nil, err
	}
	if embedded.assets == nil {
		embedded.assets = map[string]*Assets{}
	}
	embedded.assets[a.adminPath] = as
	return as, nil
}

// newPageSources parses the shared layouts and partials once and lists the
// pages under pages/ without reading them; pageSet.tmpl parses a page on first
// use. The shared templates are parsed with placeholder funcs (only the names
// matter to the parser) and never executed: pageSet.tmpl clones them and binds
// an Admin's real funcs.
func newPageSources(fsys fs.FS) (*pageSources, error) {
	base := template.New("").Funcs((&Admin{}).funcMap())
	for _, dir := range []string{"layouts", "partials"} {
		names, err := fs.Glob(fsys, dir+"/*.html")
		if err != nil {
			return nil, err
		}
		sort.Strings(names)
		for _, n := range names {
			b, err := fs.ReadFile(fsys, n)
			if err != nil {
				return nil, err
			}
			if _, err := base.New(n).Parse(string(b)); err != nil {
				return nil, fmt.Errorf("admin template %s: %w", n, err)
			}
		}
	}
	var pageFiles []string
	err := fs.WalkDir(fsys, "pages", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".html") {
			pageFiles = append(pageFiles, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(pageFiles)
	files := make(map[string]string, len(pageFiles))
	for _, pf := range pageFiles {
		files[strings.TrimSuffix(strings.TrimPrefix(pf, "pages/"), ".html")] = pf
	}
	return &pageSources{fsys: fsys, base: base, files: files}, nil
}

// ensureBuilt builds the assets and page sources the first time the admin is
// used, so a site nobody opens the admin on never holds them. A failed asset
// build is not remembered: every call retries it until it succeeds. A failure
// to parse the embedded page sources is permanent (the tree cannot change
// within a process), so every later call returns it. With a template dir every
// call rebuilds so edits show without a restart.
func (a *Admin) ensureBuilt() error {
	if a.deps.Dir != "" {
		return a.build()
	}
	a.mu.RLock()
	done := a.loaded
	a.mu.RUnlock()
	if done {
		return nil
	}
	a.buildMu.Lock()
	defer a.buildMu.Unlock()
	a.mu.RLock()
	done = a.loaded
	a.mu.RUnlock()
	if done {
		return nil
	}
	return a.build()
}

// state returns the current assets and pages, building them on first use. If the
// build fails it logs the error and returns empty assets and no pages, so every
// page answers 500 until a build succeeds (never, for an embedded build error,
// which is logged once).
func (a *Admin) state() (*Assets, map[string]*pageSet) {
	if err := a.ensureBuilt(); err != nil {
		if a.deps.Dir != "" {
			a.logger().Error("admin build failed", "err", err)
		} else {
			a.buildErrOnce.Do(func() { a.logger().Error("admin build failed; every admin page answers 500", "err", err) })
		}
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.assets == nil {
			return &Assets{}, nil
		}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.assets, a.pages
}

// NewView builds the root view for a request: chrome data from the request
// context and the site config, and the flash message (consumed here).
func (a *Admin) NewView(w http.ResponseWriter, r *http.Request, title string) *View {
	as, _ := a.state()
	ctx := r.Context()
	v := &View{
		Title: title, SiteName: a.deps.SiteNameFallback, Theme: themeOf(r), Density: densityOf(r), Path: r.URL.Path, adminPath: a.adminPath, speculation: a.speculation, appVersion: a.appVersion,
		Nonce: Nonce(ctx), CSRF: csrfToken(ctx), Assets: as, User: userFrom(ctx), vw: a.viewerOf(ctx),
	}
	v.SiteNotices = v.viewer().Can(authz.ActionSettingsManage)
	if runenv.Staging() {
		v.StagingBanner = runenv.Banner
	}
	if a.deps.Demo.Enabled {
		v.DemoBanner = config.DemoBanner
		rel := strings.TrimPrefix(r.URL.Path, a.adminPath)
		if p, ok := a.deps.Demo.DemoPitchFor(rel); ok {
			// The key names the dismissal; "/" in a section/page key becomes "-".
			v.DemoPitch = &DemoPitch{Key: strings.ReplaceAll(p.Key, "/", "-"), Title: p.Title, Body: p.Body, Footnote: config.DemoPitchFootnote}
		}
	}
	if v.SiteName == "" {
		v.SiteName = "Hatamoto"
	}
	var cfg *siteconfig.Config
	if a.deps.Site != nil {
		if c, err := a.deps.Site.Get(ctx); err == nil && c != nil {
			cfg = c
			if cfg.CompanyName != "" {
				v.SiteName = cfg.CompanyName
			}
			if len(cfg.Locales) >= 2 {
				v.localeCount = len(cfg.Locales)
			}
			// Installs from before the wizard have no site address; without it
			// reset and invitation emails are not sent.
			v.SetupPending = cfg.SetupCompletedAt == nil
			v.NoSiteAddress = cfg.SetupCompletedAt != nil && a.deps.BaseURL != nil && a.siteAddress(r) == ""
		}
	}
	v.loc = a.adminLocalizer(ctx, cfg, v.User)
	v.Lang = v.loc.Locale()
	v.Dir = viewDir(v.Lang)
	if a.deps.AsOfLink != nil && v.viewer().Can(authz.ActionAuditRead) {
		zone := "UTC"
		if cfg != nil && cfg.Timezone != "" {
			zone = cfg.Timezone
		}
		v.ViewOnDate = &ViewOnDate{Action: a.adminPath + historyRel + "/view", Zone: zone}
	}
	v.Branch = a.branchChrome(r)
	if a.deps.PreviewSites != nil && v.viewer().Can(authz.ActionPreviewSiteManage) {
		href := a.adminPath + previewSitesRel
		v.SharePreview = &SharePreview{Action: href, ListHref: href, CSRF: csrfToken(ctx), Lifetimes: previewLifetimeItems(previewsite.DefaultLifetime)}
	}
	v.Brand = brandFrom(cfg, v.SiteName, string(as.Tokens))
	v.SiteName = v.Brand.Name
	v.SiteURL = "/"
	if addr := a.siteAddress(r); addr != "" {
		v.SiteURL = addr + "/"
	}
	v.areas = a.areas
	v.Section, v.Tab = areaLocateAmong(a.areaSet(), a.adminPath, r.URL.Path)
	if v.User != nil {
		v.Nav = a.nav.For(v.viewer(), r.URL.Path)
		if v.Lang != "en" {
			localizeNav(v.Nav, v.loc)
		}
		if v.Section == "" && isPluginsPath(a.adminPath, r.URL.Path) {
			v.pluginNav = a.pluginsNavFor(v.viewer(), r.URL.Path)
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		v.Flash = a.takeFlash(w, r)
		v.UpdateBanner = a.updateBanner(r, v.User)
		v.AddressBanner = a.addressBanner(r, v.User)
		v.AccessBanner = a.accessBanner(r, v.User)
		v.ExportBanner = a.exportBanner(r, v.User)
		v.ModuleBanners = a.moduleBanners(r, v.User)
	}
	return v
}

// errRender marks a render that failed before anything was written; the cause
// is already logged.
var errRender = errors.New("admin: render failed")

// Render writes page with status. Normal requests get the whole
// document; an htmx request targeting a region gets only the page's "main"
// block. A template error becomes a 500 page, never a half-written response.
func (a *Admin) Render(w http.ResponseWriter, r *http.Request, status int, page string, v *View) {
	if a.render(w, r, status, page, v) != nil {
		a.httpErrorT(w, r, http.StatusInternalServerError, msgErrInternal)
	}
}

// render is Render that returns an error instead of answering it, so a caller
// can show its own error page. Nothing is written when it returns one.
func (a *Admin) render(w http.ResponseWriter, r *http.Request, status int, page string, v *View) error {
	as, pages := a.state()
	ps, ok := pages[page]
	if !ok {
		a.logger().Error("admin: unknown page", "page", page)
		return errRender
	}
	if len(v.Crumbs) == 0 {
		v.Crumbs = defaultAreaCrumbsIn(a.areaSet(), a.adminPath, v.Path, v.Section, v.Tab, v.Title)
	}
	v.Crumbs = localizeAreaCrumbs(a.areaSet(), a.adminPath, v.Crumbs, v.localizer())
	name := "page"
	if isFragment(r) {
		name = "main"
	}
	tmpl, err := ps.tmpl()
	if err != nil {
		a.logger().Error("admin: page template", "page", page, "err", err)
		return errRender
	}
	mods, err := pageModules(tmpl, as)
	if err != nil {
		a.logger().Error("admin: page modules", "page", page, "err", err)
		return errRender
	}
	v.Modules = mods
	scripts, err := pageScripts(tmpl)
	if err != nil {
		a.logger().Error("admin: page scripts", "page", page, "err", err)
		return errRender
	}
	v.Scripts = append(v.Scripts, scripts...)
	v.Width = pageWidth(v.Width)
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, v); err != nil {
		a.logger().Error("admin: render failed", "page", page, "err", err)
		return errRender
	}
	if name == "page" && !v.SkipMarkupHooks && v.addMarkupNeeds(buf.String()) {
		// The markup carries hooks (schemaform fields) whose scripts the page
		// did not declare: the head is rendered again with them.
		buf.Reset()
		if err := tmpl.ExecuteTemplate(&buf, name, v); err != nil {
			a.logger().Error("admin: render failed", "page", page, "err", err)
			return errRender
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	if path.Ext(r.URL.Path) == "" {
		h.Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
	return nil
}

// pageWidth maps a View.Width to one of the layout widths.
func pageWidth(w string) string {
	switch w {
	case "narrow", "compact", "full":
		return w
	}
	return "wide"
}

// RenderPartial executes one named partial (tests, and handlers that return a
// fragment such as a table row after an htmx action).
func (a *Admin) RenderPartial(name string, data any) (template.HTML, error) {
	a.state() // rebuilds first with a template dir
	a.mu.RLock()
	ps := a.partials
	a.mu.RUnlock()
	if ps == nil {
		return "", fmt.Errorf("admin: no templates loaded")
	}
	tmpl, err := ps.tmpl()
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil //nolint:gosec // produced by html/template
}

// prefix is the admin URL prefix of the view.
func (v *View) prefix() string {
	if v.adminPath == "" {
		return DefaultAdminPath
	}
	return v.adminPath
}

// optGroup is the Group label of a select option, "" for an option type
// without one (hm/select takes any option shape).
func optGroup(o any) string {
	v := reflect.Indirect(reflect.ValueOf(o))
	switch v.Kind() {
	case reflect.Struct:
		if f := v.FieldByName("Group"); f.IsValid() && f.Kind() == reflect.String {
			return f.String()
		}
	case reflect.Map:
		if v.Type().Key().Kind() == reflect.String {
			if f := v.MapIndex(reflect.ValueOf("Group").Convert(v.Type().Key())); f.IsValid() {
				s, _ := f.Interface().(string)
				return s
			}
		}
	}
	return ""
}
