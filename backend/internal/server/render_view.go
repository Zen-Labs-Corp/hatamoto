package server

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/shortcode"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/urlpattern"
)

// buildPageView assembles the render.PageView for a resolved route: the
// route's page data (pageViewFromRoute) plus site-wide data (name, logo,
// navigation, footer, theme tokens) and the form definitions its
// contact_form sections need, and on entity pages every active form. A NotFound route yields a sectionless view that
// still carries the site chrome for the themed 404.
func (s *Server) buildPageView(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
	v := pageViewFromRoute(rr, s.publicBaseURL(r), requestPath(r))
	v.TrailingSlash = s.urlSnapshot(ctx).TrailingSlash()
	v.PageNum = min(listingPage(r), render.MaxQueryPage)
	// Tracking params never reach the template, so cached bytes cannot echo them.
	v.Params = withoutTracking(r.URL.Query())
	v.Submitted = r.URL.Query().Get("submitted") == "1"
	v.FormError = r.URL.Query().Get("form_error") == "1"

	site, err := s.buildSiteView(ctx)
	if err != nil {
		return nil, err
	}
	v.Site = site
	v.SEO = s.seoSettings(ctx)
	if err := s.fillView(ctx, r, rr, v); err != nil {
		return nil, err
	}
	if rr != nil && rr.NotFound && rr.Locale == "" {
		// A 404 is built from an empty route: take the locale from the path.
		// A hidden locale answers like any unknown path unless previewed.
		set := s.urlSnapshot(ctx).Locales()
		if tag, _, ok := set.Resolve(requestPath(r)); ok && (!set.IsHidden(tag) || hiddenLocalesServed(ctx)) {
			rr.Locale = tag
		}
	}
	s.applyLocale(ctx, rr, v, v.BaseURL)
	s.applyStrings(ctx, v)
	v.Contact = s.pageContact(ctx, v.Locale)
	formSecs := formSections(v.Sections, v.Doc)
	// Entity text attributes (body, schema richtext fields) may hold shortcodes.
	for _, slug := range shortcodeFormSlugs(v.Attrs) {
		formSecs = append(formSecs, render.Section{Type: "contact_form", Content: map[string]any{"form_slug": slug}})
	}
	v.Forms = s.formsForSections(ctx, formSecs, v.Params)
	s.entityForms(ctx, v)
	v.EntityLinks = s.entityLinkTargets(ctx, v)
	v.Uncacheable = new(bool)
	s.fillComments(ctx, r, rr, v)
	v.PagedLoop, v.LoopOutOfRange = new(bool), new(bool)
	v.Related = s.relatedFunc(ctx, v.EntityID, v.SchemaSlug, v.Uncacheable)
	v.Series = s.seriesFunc(ctx, v.SchemaSlug, v.Attrs, v.Uncacheable)
	if v.Entity != nil {
		v.PostsByAuthor = s.postsByAuthorFunc(ctx, v.Entity.Slug, v.Page.Name, v.PageNum, v.Uncacheable, v.PagedLoop, v.LoopOutOfRange)
	}
	return v, nil
}

// siteGraphPreview is the site-wide JSON-LD graph as the public pages emit
// it: the same site view (logo size included) and render.site_graph filter,
// on the homepage path.
func (s *Server) siteGraphPreview(r *http.Request) (map[string]any, error) {
	ctx := r.Context()
	site, err := s.buildSiteView(ctx)
	if err != nil {
		return nil, err
	}
	v := &render.PageView{BaseURL: s.publicBaseURL(r), Path: "/", Site: site, SEO: s.seoSettings(ctx)}
	return render.SiteGraph(ctx, pluginhost.SiteGraphFilter(s.hooks), v), nil
}

// seoSettings returns the site's SEO templates from the cached store, or nil
// when there is no store. A read error serves the last good copy or the
// defaults (see seo.Store.Get) and is logged once.
func (s *Server) seoSettings(ctx context.Context) *seo.Settings {
	if s.seoStore == nil {
		return nil
	}
	set, err := s.seoStore.Get(ctx)
	if err != nil {
		s.seoLogOnce.Do(func() { s.logger.Warn("seo settings unavailable, using the last good copy or defaults", "error", err) })
	}
	return &set
}

// seoSettingsOrErr is seoSettings for callers that must not guess: it returns
// the read error instead of falling back to defaults. A warm or stale-but-real
// cached copy still counts as a successful read (the store reports no error).
func (s *Server) seoSettingsOrErr(ctx context.Context) (*seo.Settings, error) {
	if s.seoStore == nil {
		return nil, nil
	}
	set, err := s.seoStore.Get(ctx)
	if err != nil {
		return nil, err
	}
	return &set, nil
}

// requestPath is the request path without a trailing slash ("/" stays "/").
func requestPath(r *http.Request) string {
	p := r.URL.Path
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// pageViewFromRoute maps a routeResult to the page-level part of a PageView.
// It touches no database; URLs come from the loaders' canonical
// output (the URL registry), never from string concatenation here.
func pageViewFromRoute(rr *routeResult, baseURL, path string) *render.PageView {
	v := &render.PageView{BaseURL: baseURL, Path: path}
	switch {
	case rr == nil || rr.NotFound:
	case rr.Page != nil:
		p := rr.Page
		v.Page = pageMeta(p.Meta)
		setCrumbs(v, p.Breadcrumb)
		v.NoBreadcrumbLD = p.NoBreadcrumbLD
		v.JSONLD = append(jsonLDDocs(p.JSONLD), p.ExtraJSONLD...)
		v.AICrawlerComment = p.AICrawlerComment
		if e := p.Entity; e != nil {
			v.Page.Name = e.Name
			applyAttributeMeta(&v.Page, e.Attributes, baseURL)
			if seo.EntryNoIndex(e.Metadata, nil) {
				v.Page.NoIndex = true
			}
			v.EntityID = e.ID.String()
			if e.Schema != nil {
				v.SchemaSlug = e.Schema.Slug
			}
			v.Sections, v.Doc = contentFromAttributes(e.Attributes, e.ID.String())
			v.Attrs = attrsForView(e.Attributes)
			v.PublishedAt, v.UpdatedAt = timeVal(e.PublishedAt), e.UpdatedAt
		}
	case rr.Archive != nil:
		v.Page = render.PageMeta{
			Name: rr.Archive.Title, Title: rr.Archive.Title, Description: rr.Archive.Description,
			CanonicalURL: rr.CanonicalURL,
		}
		v.SchemaSlug = rr.Archive.SchemaSlug
	}
	if v.Page.CanonicalURL == "" && rr != nil {
		v.Page.CanonicalURL = rr.CanonicalURL
	}
	return v
}

// attrsForView decodes stored attributes into a fresh map for the layout
// (unmarshalling into a new map is a deep copy, so a template cannot touch the
// stored value). page_sections and page_doc are dropped: they are already in
// PageView.Sections / PageView.Doc.
func attrsForView(raw jsontext.Value) map[string]any {
	var m map[string]any
	if len(raw) == 0 || jsonx.Unmarshal(raw, &m, jsonx.Stored) != nil {
		return nil
	}
	delete(m, "page_sections")
	delete(m, "page_doc")
	return m
}

// contentFromAttributes reads the page content, preferring attributes.page_doc.
// A v1-expressible doc feeds the legacy section pipeline (plugin filter, forms,
// links unchanged); a builder-only doc is returned as the doc. A missing doc
// falls back to page_sections (legacy pages the CLI has not converted yet). A
// stored doc that fails validation renders an empty body: the page_sections
// mirror is frozen and could show removed content (entityID names the page in
// the warning; empty for an unsaved preview).
func contentFromAttributes(attrs jsontext.Value, entityID string) ([]render.Section, *builder.Doc) {
	if doc := docFromAttributes(attrs, entityID); doc != nil {
		if secs, ok := builder.ToSections(doc); ok {
			out := make([]render.Section, 0, len(secs))
			for _, s := range secs {
				out = append(out, render.Section{ID: s.ID, Type: s.Type, Title: s.Title, Content: s.Content, IsVisible: s.IsVisible, SortOrder: s.SortOrder})
			}
			return out, nil
		}
		return nil, doc
	}
	if hasPageDoc(attrs) {
		return nil, nil
	}
	return sectionsFromAttributes(attrs), nil
}

// hasPageDoc reports whether attrs carries a non-null page_doc key.
func hasPageDoc(attrs jsontext.Value) bool {
	var w map[string]jsontext.Value
	if len(attrs) == 0 || jsonx.Unmarshal(attrs, &w, jsonx.StoredLoose) != nil {
		return false
	}
	raw := w["page_doc"]
	return len(raw) != 0 && string(raw) != "null"
}

// docFromAttributes decodes and validates attributes.page_doc; nil when absent
// or invalid.
func docFromAttributes(attrs jsontext.Value, entityID string) *builder.Doc {
	// Exact key lookup: a struct tag would also match "Page_Doc".
	var w map[string]jsontext.Value
	if len(attrs) == 0 || jsonx.Unmarshal(attrs, &w, jsonx.StoredLoose) != nil {
		return nil
	}
	raw := w["page_doc"]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	doc, err := builder.Parse(raw)
	if err != nil {
		// The page renders an empty body: leave a trace for the operator.
		slog.Warn("stored page_doc is invalid, rendering an empty body", "entity_id", entityID, "error", err)
		return nil
	}
	return doc
}

// viewSections is the sections plus the component nodes of a doc as sections,
// for readers that look at component content only (forms, entity links).
func viewSections(sections []render.Section, doc *builder.Doc) []render.Section {
	if doc == nil {
		return sections
	}
	out := append([]render.Section(nil), sections...)
	for _, n := range builder.Components(doc) {
		typ, _ := n.P["type"].(string)
		title, _ := n.P["title"].(string)
		content, _ := n.P["content"].(map[string]any)
		out = append(out, render.Section{ID: n.ID, Type: typ, Title: title, Content: content})
	}
	return out
}

// formSections is viewSections plus one contact_form entry per native form
// widget of the doc and per [form slug="..."] shortcode in the section
// content and doc props, so formsForSections loads the forms of all three.
func formSections(sections []render.Section, doc *builder.Doc) []render.Section {
	out := viewSections(sections, doc)
	seen := map[string]bool{}
	add := func(id, slug string) {
		if slug == "" || seen[slug] {
			return
		}
		seen[slug] = true
		out = append(out, render.Section{ID: id, Type: "contact_form", Content: map[string]any{"form_slug": slug}})
	}
	for _, n := range builder.NodesOfKind(doc, "form") {
		slug, _ := n.P["slug"].(string)
		add(n.ID, slug)
	}
	for _, sec := range sections {
		for _, slug := range shortcodeFormSlugs(sec.Content) {
			add(sec.ID, slug)
		}
	}
	if doc != nil {
		var walk func(ns []*builder.Node)
		walk = func(ns []*builder.Node) {
			for _, n := range ns {
				if n == nil {
					continue
				}
				for _, slug := range shortcodeFormSlugs(n.P) {
					add(n.ID, slug)
				}
				walk(n.C)
			}
		}
		walk(doc.Nodes)
	}
	return out
}

// shortcodeFormSlugs returns the form slugs of every [form] shortcode found in
// the strings of v (maps, slices and strings, any depth).
func shortcodeFormSlugs(v any) []string {
	switch x := v.(type) {
	case string:
		return shortcode.Slugs(x, "form")
	case map[string]any:
		var out []string
		for _, e := range x {
			out = append(out, shortcodeFormSlugs(e)...)
		}
		return out
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, shortcodeFormSlugs(e)...)
		}
		return out
	}
	return nil
}

func timeVal(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// truthy reads a stored boolean flag, tolerating the string "true".
func truthy(v any) bool { return v == true || v == "true" }

// applyAttributeMeta lets the entity's own SEO attributes win over what the
// loader put in the meta: loadHomepage, unlike loadPublicPage, falls back to
// the entity name and drops no_index. The JSON API is untouched; this only
// shapes the rendered head.
func applyAttributeMeta(m *render.PageMeta, attrs jsontext.Value, baseURL string) {
	var a struct {
		MetaTitle string `json:"meta_title"`
		// Decoded as any: a stored "true" string must not fail the whole decode.
		MetaTitleExact any    `json:"meta_title_exact"`
		MetaDesc       string `json:"meta_description"`
		CanonicalURL   string `json:"canonical_url"`
		OGTitle        string `json:"og_title"`
		OGDesc         string `json:"og_description"`
		SEO            struct {
			Robots string `json:"robots"`
		} `json:"seo"`
	}
	if len(attrs) == 0 || jsonx.Unmarshal(attrs, &a, jsonx.StoredLoose) != nil {
		return
	}
	if t := strings.TrimSpace(a.MetaTitle); t != "" {
		m.Title, m.TitleSet = t, true
		m.TitleExact = truthy(a.MetaTitleExact)
	}
	m.DescriptionSet = strings.TrimSpace(a.MetaDesc) != ""
	if c := canonicalFromAttribute(a.CanonicalURL, baseURL); c != "" {
		m.CanonicalURL = c
	}
	if t := strings.TrimSpace(a.OGTitle); t != "" {
		m.OGTitle = t
	}
	if d := strings.TrimSpace(a.OGDesc); d != "" {
		m.OGDescription = d
	}
	if seo.EntryNoIndex(nil, attrs) {
		m.NoIndex = true
	}
	m.RobotsRaw = a.SEO.Robots
}

// canonicalFromAttribute turns the SEO panel's canonical address into the
// link's href: a full http(s) address as it is, a site path on the site's own
// origin. Anything else is ignored (the page keeps its own address).
func canonicalFromAttribute(raw, baseURL string) string {
	c := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(c, "https://"), strings.HasPrefix(c, "http://"):
		if u, err := url.Parse(c); err == nil && u.Host != "" {
			return c
		}
	case strings.HasPrefix(c, "/") && !strings.HasPrefix(c, "//") && !strings.ContainsAny(c, "\\ \r\n"):
		return strings.TrimRight(baseURL, "/") + c
	}
	return ""
}

func pageMeta(m PageMeta) render.PageMeta {
	return render.PageMeta{
		Title: m.Title, Description: m.Description, OGImage: m.OGImage,
		CanonicalURL: m.CanonicalURL, NoIndex: m.NoIndex,
	}
}

// setCrumbs gives v the trail in, and says whether its home crumb takes the
// theme's localised label (see BreadcrumbItem.defaultHome).
func setCrumbs(v *render.PageView, in []BreadcrumbItem) {
	v.Breadcrumb = crumbs(in)
	v.HomeCrumbDefault = len(in) > 0 && in[0].defaultHome
}

func crumbs(in []BreadcrumbItem) []render.Crumb {
	out := make([]render.Crumb, 0, len(in))
	for _, b := range in {
		out = append(out, render.Crumb{Name: b.Label, URL: b.Href})
	}
	return out
}

func jsonLDDocs(doc map[string]interface{}) []jsontext.Value {
	if len(doc) == 0 {
		return nil
	}
	b, err := jsonx.Marshal(doc)
	if err != nil {
		return nil
	}
	return []jsontext.Value{b}
}

// sectionsFromAttributes reads attributes.page_sections. Ordering, visibility
// and sanitising are the render pipeline's job; this only decodes, one item at
// a time, so a malformed sibling costs that section and not the page.
func sectionsFromAttributes(attrs jsontext.Value) []render.Section {
	secs := builder.SectionsFromJSON(attrs, false)
	if secs == nil {
		return nil
	}
	out := make([]render.Section, 0, len(secs))
	for _, s := range secs {
		out = append(out, render.Section{ID: s.ID, Type: s.Type, Title: s.Title, Content: s.Content, IsVisible: s.IsVisible, SortOrder: s.SortOrder})
	}
	return out
}

// buildSiteView loads the site-wide data every page shares.
func (s *Server) buildSiteView(ctx context.Context) (render.SiteView, error) {
	cfg, err := s.siteConfig.Get(ctx)
	if err != nil {
		return render.SiteView{}, fmt.Errorf("site config: %w", err)
	}
	d := s.siteDerivedFor(cfg)
	theme := d.themeCopy()
	links := s.newNavLinks(ctx)
	menus := s.menusAt(ctx, "header", "footer")
	headerNav, _ := s.navOf(ctx, menus["header"], links)
	footerNav, _ := s.navOf(ctx, menus["footer"], links)
	site := render.SiteView{
		Name:       cfg.CompanyName,
		Tagline:    cfg.Tagline,
		LogoURL:    cfg.LogoURL,
		FaviconURL: cfg.FaviconURL,
		Tokens:     themeTokens(theme),
		Nav:        headerNav,
		FooterNav:  footerNav,
		Language:   siteLanguage(cfg),
		Phone:      cfg.Phone,
		Hours:      cfg.BusinessHours,
	}
	d.apply(&site)
	if d.orgErr != nil {
		s.logger.Warn("render: invalid business profile dropped from the organization", "error", d.orgErr)
	}
	site.LogoWidth, site.LogoHeight = s.logoSizes.size(ctx, site.Org.LogoObject, s.logoSearch(), site.LogoURL)
	site.Fonts, site.FontPreload = s.fontFaces(ctx, theme)
	if d.designErr != nil {
		s.logger.Warn("render: invalid builder design settings dropped", "error", d.designErr)
	}
	if _, ok := s.urlSnapshot(ctx).Config(feedPostSchema); ok {
		site.Feeds = []render.FeedLink{
			{Title: site.Name, Type: "application/rss+xml", Href: "/feed.xml"},
			{Title: site.Name + " (Atom)", Type: "application/atom+xml", Href: "/atom.xml"},
		}
	}
	if c := theme.HeaderCTA; c != nil && c.Text != "" && c.URL != "" {
		site.HeaderCTA = &render.Link{Label: c.Text, URL: c.URL}
	}
	return site, nil
}

// siteSettings decodes the theme_config blob (theme settings) for .Site.Settings.
// Nil when unset or malformed.
func siteSettings(raw jsontext.Value) map[string]any {
	var m map[string]any
	if len(raw) == 0 || jsonx.Unmarshal(raw, &m, jsonx.Stored) != nil {
		return nil
	}
	return m
}

// themeTokens maps the site theme onto inline --hm-* overrides. Values equal to
// the stock DefaultThemeConfig are dropped: they are what an untouched install
// (or an admin form saved without edits) carries, and emitting them would pin
// light colours over the stylesheet's dark-mode variant. The
// theme's own CSS supplies the defaults; only owner-chosen values go inline.
func themeTokens(t siteconfig.ThemeConfig) render.ThemeTokens {
	d := siteconfig.DefaultThemeConfig()
	set := func(v, def string) string {
		if strings.EqualFold(strings.TrimSpace(v), def) {
			return ""
		}
		return v
	}
	return render.ThemeTokens{
		Primary: set(t.Colors.Primary, d.Colors.Primary), Background: set(t.Colors.Background, d.Colors.Background), Text: set(t.Colors.Text, d.Colors.Text),
		Font: set(t.Typography.FontFamily, d.Typography.FontFamily), FontHeading: set(t.Typography.HeadingFamily, d.Typography.HeadingFamily),
		RadiusSm: set(t.BorderRadius.Sm, d.BorderRadius.Sm), RadiusMd: set(t.BorderRadius.Md, d.BorderRadius.Md), RadiusLg: set(t.BorderRadius.Lg, d.BorderRadius.Lg),
	}
}

// socialLinks reads the optional theme_config "socialLinks" object
// ({"twitter": "https://..."}) in name order.
func socialLinks(raw jsontext.Value) []render.Link {
	var doc struct {
		Links map[string]string `json:"socialLinks"`
	}
	if len(raw) == 0 || jsonx.Unmarshal(raw, &doc, jsonx.Stored) != nil {
		return nil
	}
	names := make([]string, 0, len(doc.Links))
	for n, u := range doc.Links {
		if u != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]render.Link, 0, len(names))
	for _, n := range names {
		out = append(out, render.Link{Label: n, URL: doc.Links[n]})
	}
	return out
}

// menuNav returns the menu at location as render nav items; a missing menu or
// a lookup error yields no items (the page still renders).
func (s *Server) menuNav(ctx context.Context, location string, links *navLinks) []render.NavItem {
	nav, _ := s.menuNavFound(ctx, location, links)
	return nav
}

// menuNavFound is menuNav that also reports whether a menu sits at location,
// so an existing menu with no items stays distinguishable from none.
func (s *Server) menuNavFound(ctx context.Context, location string, links *navLinks) ([]render.NavItem, bool) {
	return s.navOf(ctx, s.menusAt(ctx, location)[location], links)
}

// menusAt loads the menus at locations (with their items) in one round trip.
// If the batch fails each location is loaded on its own, so one bad lookup
// cannot blank the others; a location that still fails is left out and the
// page renders without it.
func (s *Server) menusAt(ctx context.Context, locations ...string) map[string]*menu.Menu {
	if s.menuService == nil {
		return nil
	}
	ms, err := s.menuService.GetMenusWithItemsByLocations(ctx, locations)
	if err == nil {
		return ms
	}
	ms = make(map[string]*menu.Menu, len(locations))
	for _, loc := range locations {
		m, err := s.menuService.GetMenuByLocation(ctx, loc)
		if err != nil || m == nil {
			continue
		}
		if full, err := s.menuService.GetMenuWithItems(ctx, m.ID); err == nil && full != nil {
			ms[loc] = full
		}
	}
	return ms
}

// navOf maps a loaded menu (nil: none at that location) to nav items and
// reports whether a menu exists.
func (s *Server) navOf(ctx context.Context, m *menu.Menu, links *navLinks) ([]render.NavItem, bool) {
	if m == nil {
		return nil, false
	}
	if o := stagedFrom(ctx); o != nil { // changeset preview only
		if items, ok := o.menuItems(ctx, links, m.ID); ok {
			return links.items(items), true
		}
	}
	return links.items(m.Items), true
}

// formsForSections loads the active form definition behind every
// contact_form section (content.form_slug, legacy formSlug), keyed by slug. Unknown or inactive
// forms are left out; the section renders its "unavailable" note.
func (s *Server) formsForSections(ctx context.Context, sections []render.Section, q url.Values) map[string]render.FormView {
	var forms map[string]render.FormView
	if s.formService == nil {
		return nil
	}
	var captcha *captchaWidget // loaded on the first form that needs it
	for _, sec := range sections {
		if sec.Type != "contact_form" {
			continue
		}
		slug := contactFormSlug(sec.Content)
		if slug == "" {
			continue
		}
		if _, done := forms[slug]; done {
			continue
		}
		f, err := s.formService.GetFormBySlug(ctx, slug)
		if err != nil || f == nil || f.Status != form.StatusActive {
			continue
		}
		if forms == nil {
			forms = map[string]render.FormView{}
		}
		forms[slug] = s.formViewFor(ctx, f, q, &captcha)
	}
	return forms
}

// formViewFor is formView plus the spam-check widget; *captcha is loaded on
// the first form that needs it and shared across calls.
func (s *Server) formViewFor(ctx context.Context, f *form.Form, q url.Values, captcha **captchaWidget) render.FormView {
	v := formView(f, q)
	if f.Settings.EnableCaptcha {
		if *captcha == nil {
			*captcha = s.captchaWidgetFor(ctx)
		}
		if c := *captcha; c.provider != "" {
			v.Captcha, v.CaptchaProvider, v.CaptchaSiteKey = true, c.provider, c.siteKey
		}
	}
	return v
}

// entityForms adds every active form, keyed by slug, to an entity page's
// view so its layout can embed one (.Forms["listing-enquiry"]) without a
// contact_form section. Forms the sections already loaded are kept. The form
// model has no private flag: inactive and archived forms stay absent, as for
// sections. Non-entity views are left alone.
func (s *Server) entityForms(ctx context.Context, v *render.PageView) {
	if v.EntityID == "" || s.formService == nil {
		return
	}
	if s.renderEngine != nil && !s.renderEngine.ReadsForms() {
		return
	}
	list, err := s.formService.ListForms(ctx, form.StatusActive)
	if err != nil {
		s.logger.WarnContext(ctx, "entity forms unavailable", "error", err)
		return
	}
	var captcha *captchaWidget
	for _, f := range list {
		if f == nil || f.Status != form.StatusActive {
			continue
		}
		if _, done := v.Forms[f.Slug]; done {
			continue
		}
		if v.Forms == nil {
			v.Forms = map[string]render.FormView{}
		}
		v.Forms[f.Slug] = s.formViewFor(ctx, f, v.Params, &captcha)
	}
}

// captchaWidget is what a form needs to show the spam check; the zero value
// means no widget.
type captchaWidget struct{ provider, siteKey string }

// captchaWidgetFor returns the provider and site key to render, or the zero
// value when no provider is set up or its secret cannot be read: the server
// accepts such forms unchecked, so showing a widget would be a dead end.
func (s *Server) captchaWidgetFor(ctx context.Context) *captchaWidget {
	if s.spam == nil {
		return &captchaWidget{}
	}
	set, err := s.spam.Settings.Get(ctx)
	if err != nil || !s.spam.CaptchaUsable(set) || set.SiteKey == "" {
		return &captchaWidget{}
	}
	return &captchaWidget{provider: set.Provider, siteKey: set.SiteKey}
}

// contactFormSlug resolves a contact_form section's form the way the render
// pipeline does: canonical form_slug first, the legacy formSlug alias only
// when it is empty. Both may be stored (the editor keeps the old key).
func contactFormSlug(content map[string]any) string {
	if slug, _ := content["form_slug"].(string); slug != "" {
		return slug
	}
	slug, _ := content["formSlug"].(string)
	return slug
}

// formView maps a form definition to its render view; q is the page's query
// string (nil-safe) that fills fields carrying a prefill parameter.
func formView(f *form.Form, q url.Values) render.FormView {
	fields := append([]form.FormField(nil), f.Fields...)
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Position < fields[j].Position })
	v := render.FormView{
		Slug: f.Slug, Name: f.Name,
		SubmitLabel: f.Settings.SubmitButtonText, SuccessNotice: f.Settings.SuccessMessage, SuccessURL: f.Settings.SuccessRedirectURL,
	}
	idToName := make(map[string]string, len(fields))
	for _, fld := range fields {
		idToName[fld.ID] = fld.Name
	}
	for _, fld := range fields {
		rf := render.FormField{
			Name: fld.Name, Label: fld.Label, Type: fld.Type, Required: fld.Required,
			Placeholder: fld.Placeholder, HelpText: fld.HelpText,
			Width: fld.Width, Text: fld.Text, Link: fld.Link,
		}
		if rf.Width == "" {
			rf.Width = "full"
		}
		if fld.Type == form.FieldTypeFile {
			rf.Accept = fld.FileAccept()
			rf.Hint = strings.ReplaceAll(rf.Accept, ",", ", ") + " · " + strconv.Itoa(fld.FileMaxMB()) + " MB"
		}
		// The server always requires consent, so the form shows it that way.
		if fld.Type == form.FieldTypeConsent {
			rf.Required = true
		}
		if fld.Hidden != nil {
			rf.Hidden = true
			if fld.Hidden.Source == "static" {
				rf.HiddenValue = fld.Hidden.Value
			}
		}
		// Reserved names are skipped even for forms written outside the designer.
		if p := fld.Prefill; p != nil && !form.ReservedParam(p.Param) {
			if val, ok := form.PrefillValue(fld, q.Get(strings.TrimSpace(p.Param))); ok {
				rf.Value = val
			}
		}
		if l := fld.Logic; l != nil {
			if src := idToName[l.FieldID]; src != "" {
				rf.LogicField, rf.LogicOp, rf.LogicValue = src, l.Op, l.Value
			}
		}
		for _, o := range fld.Options {
			rf.Options = append(rf.Options, render.FormOption{Value: o.Value, Label: o.Label})
		}
		v.Fields = append(v.Fields, rf)
	}
	return v
}

// navLinks builds nav hrefs through the URL registry. The homepage entity
// links to "/".
type navLinks struct {
	snap *entity.URLSnapshot
	// homeID is the homepage id. When loadHome is set it is read on first use
	// through home(), so a render whose menus never link an entity pays no
	// homepage lookup.
	homeID   uuid.UUID
	loadHome func() uuid.UUID
	homeOnce sync.Once
	// ctx and repo load the target of a menu item whose pattern needs more
	// than the slug (ancestors, publication date). repo may be nil.
	ctx  context.Context
	repo menuTargetRepo
	// decl is the live theme's menu declaration; the zero value resolves no
	// style, colour, badge or icon.
	decl render.MenuDecl
}

// menuTargetRepo is the slice of the public repository navLinks needs.
type menuTargetRepo interface {
	resolveRepo
	GetPublishedByID(ctx context.Context, id uuid.UUID) (*entity.Entity, error)
}

func (s *Server) newNavLinks(ctx context.Context) *navLinks {
	return s.newNavLinksWith(ctx, s.urlSnapshot(ctx))
}

// newNavLinksWith is newNavLinks over a snapshot the caller already holds.
func (s *Server) newNavLinksWith(ctx context.Context, snap *entity.URLSnapshot) *navLinks {
	repo := entity.NewPostgresPublicRepository(s.db)
	l := &navLinks{snap: snap, ctx: ctx, repo: repo}
	if s.renderEngine != nil {
		l.decl = s.renderEngine.MenuDecl()
	}
	l.loadHome = func() uuid.UUID {
		if home, err := repo.GetHomepage(ctx); err == nil && home != nil {
			return home.ID
		}
		return uuid.Nil
	}
	return l
}

// home is the homepage id, loaded on first use.
func (l *navLinks) home() uuid.UUID {
	l.homeOnce.Do(func() {
		if l.loadHome != nil {
			l.homeID = l.loadHome()
		}
	})
	return l.homeID
}

// page is the link for a published "page" entity; false leaves it out.
func (l *navLinks) page(p *entity.Entity) (string, bool) {
	return pageNavHref(l.ctx, l.snap, l.repo, l.home(), p)
}

// items maps menu items; entity links resolve through the registry.
func (l *navLinks) items(in []*menu.MenuItem) []render.NavItem {
	out := make([]render.NavItem, 0, len(in))
	for _, it := range in {
		n := render.NavItem{Label: it.Label, Href: l.menuHref(it)}
		if it.LinkType == menu.LinkTypeNone {
			n.Href = "#"
		}
		n.NoLink = it.LinkType == menu.LinkTypeNone || n.Href == "#" || n.Href == ""
		if it.OpenInNewTab {
			n.Target = "_blank"
		}
		l.decorate(&n, it)
		n.Children = l.items(it.Children)
		if len(n.Children) == 0 {
			n.Children = nil
		}
		out = append(out, n)
	}
	return out
}

// decorate copies the item's classes and settings onto n. Preset ids the
// theme does not declare are ignored, so a theme switch never leaves a stale
// class or badge behind.
func (l *navLinks) decorate(n *render.NavItem, it *menu.MenuItem) {
	a := it.Attrs
	var classes []string
	if it.CSSClasses != nil {
		classes = strings.Fields(*it.CSSClasses)
	}
	for _, c := range []string{l.decl.ClassFor("style", a.Style), l.decl.ClassFor("color", a.Color)} {
		classes = append(classes, strings.Fields(c)...)
	}
	switch a.ShowOn {
	case "desktop", "mobile":
		n.Show = a.ShowOn
		classes = append(classes, "hm-show-"+a.ShowOn)
	}
	n.Class = strings.Join(classes, " ")
	n.ID, n.Title, n.AriaLabel = a.ID, a.Title, a.AriaLabel
	n.Rel = strings.Join(a.Rel, " ")
	for _, b := range l.decl.Badges {
		if a.Badge != "" && b.ID == a.Badge {
			n.Badge, n.BadgeClass = b.Label, b.Class
		}
	}
	for _, ic := range l.decl.Icons {
		if a.Icon != "" && ic.ID == a.Icon {
			n.Icon = ic.ID
		}
	}
}

func (l *navLinks) menuHref(it *menu.MenuItem) string {
	// An archive item with a schema (a theme default, the seeds) follows the
	// schema's archive path, so it stays right if that changes. Its stored URL
	// (kept for older binaries) is used only when the schema no longer resolves.
	if it.LinkType == menu.LinkTypeArchive && it.SchemaSlug != nil && *it.SchemaSlug != "" {
		if cfg, ok := l.snap.Config(*it.SchemaSlug); ok && cfg.ArchivePath != "" {
			return l.snap.Public(cfg.ArchivePath)
		}
		if it.URL == nil || *it.URL == "" {
			return "#"
		}
	}
	if it.URL != nil && *it.URL != "" || it.EntitySlug == nil || *it.EntitySlug == "" {
		return getMenuItemHref(it)
	}
	if it.EntityID != nil && *it.EntityID == l.home() {
		return "/"
	}
	schema := "page"
	if it.EntitySchemaSlug != nil && *it.EntitySchemaSlug != "" {
		schema = *it.EntitySchemaSlug
	}
	// An entity-keyed URL (parent, path, date tokens) or an attribute override
	// needs the loaded entity; every other schema builds from the slug alone,
	// so a menu costs one query per such item and none otherwise.
	if l.repo != nil && it.EntityID != nil && l.snap.NeedsEntityURL(schema) {
		if ent, err := l.repo.GetPublishedByID(l.ctx, *it.EntityID); err == nil && ent.Schema != nil {
			return relatedLocator(l.ctx, l.snap, l.repo, schema)(ent)
		}
	}
	if path, found, err := l.snap.BuildURL(schema, nil, urlpattern.Vars{Slug: *it.EntitySlug}); err == nil && found {
		return l.snap.Public(path)
	}
	return getMenuItemHref(it)
}

// pageNavHref is the registry-built link for a published "page" entity.
func pageNavHref(ctx context.Context, snap *entity.URLSnapshot, repo resolveRepo, homeID uuid.UUID, p *entity.Entity) (string, bool) {
	if p.ID == homeID {
		return "/", true
	}
	path, found, err := snap.BuildURL("page", entity.FlattenAttributes(p.Attributes), snap.VarsFor(p, ancestorSlugs(ctx, snap, repo, p, "page")))
	if err != nil || !found {
		return "", false
	}
	return snap.Public(path), true
}

// siteLanguage is the BCP 47 site language, "en" when unset.
func siteLanguage(cfg *siteconfig.Config) string {
	if l := strings.TrimSpace(cfg.Language); l != "" {
		return l
	}
	return "en"
}

// orgView maps the site-wide business profile to the Organization extras. The
// three legacy contact columns are applied first so they stay the single source.
func orgView(cfg *siteconfig.Config) (render.OrgView, error) {
	p, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return render.OrgView{}, err
	}
	p = bizprofile.FromLegacy(p, cfg.Phone, cfg.BusinessHours, cfg.PostalAddress)
	same := slices.Clone(p.SameAs)
	if u, err := url.Parse(p.Address.GBPURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && !slices.Contains(same, p.Address.GBPURL) {
		same = append(same, p.Address.GBPURL)
	}
	return render.OrgView{
		LegalName: p.Name, TaxID: p.TaxID, Fax: p.Fax, Email: p.Email, POBox: p.Address.POBox,
		SameAs: same, Rating: ratingView(p.Rating),
		Description: p.Description, AlternateName: p.AlternateName, Slogan: p.Slogan,
		FoundingDate: p.FoundingDate, EmployeesMin: p.EmployeesMin, EmployeesMax: p.EmployeesMax,
		VATID: p.VATID, LogoObject: p.LogoObject,
		Currency: p.Currency, AdditionalProperties: propertyViews(p.AdditionalProperties),
		BusinessDetails: businessDetails(p),
	}, nil
}

// orgAddressMode is the site-wide choice of the Organization address on locale
// pages. An unreadable profile gives "", the site-wide address everywhere.
func orgAddressMode(cfg *siteconfig.Config) string {
	p, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return ""
	}
	return p.OrgAddress
}

func ratingView(r bizprofile.Rating) render.Rating {
	return render.Rating{Value: r.Value, Count: r.Count, Best: r.Best, Worst: r.Worst, CountType: r.CountType}
}

// businessDetails maps the extended profile fields shared by the Organization
// and the local business. Slices stay nil when empty.
func businessDetails(p bizprofile.Profile) render.BusinessDetails {
	return render.BusinessDetails{
		Naics: p.Naics, Isic: p.Isic, Duns: p.Duns, Lei: p.Lei, Gln: p.Gln,
		Founders: personViews(p.Founders), Memberships: personViews(p.Memberships),
		ParentOrg: render.PersonView(p.ParentOrg),
		Brands:    slices.Clone(p.Brands), PaymentMethods: slices.Clone(p.PaymentMethods),
		KnowsAbout: slices.Clone(p.KnowsAbout), Awards: slices.Clone(p.Awards),
		BookingURL: p.BookingURL, OrderURL: p.OrderURL,
		Services:    serviceViews(p.Services),
		CatalogName: p.CatalogName, ServiceProvider: p.ServiceProvider != nil && *p.ServiceProvider,
	}
}

func personViews(people []bizprofile.Person) []render.PersonView {
	var out []render.PersonView
	for _, v := range people {
		out = append(out, render.PersonView(v))
	}
	return out
}

func serviceViews(services []bizprofile.Service) []render.ServiceView {
	var out []render.ServiceView
	for _, v := range services {
		out = append(out, render.ServiceView{
			Name: v.Name, Description: v.Description, URL: v.URL, Price: v.Price,
			PriceMin: v.PriceMin, PriceMax: v.PriceMax, UnitText: v.UnitText,
		})
	}
	return out
}

// propertyViews maps the additional properties; rows without a name are skipped.
func propertyViews(props []bizprofile.AdditionalProperty) []render.PropertyView {
	var out []render.PropertyView
	for _, v := range props {
		if v.Name != "" {
			out = append(out, render.PropertyView(v))
		}
	}
	return out
}

// amenityViews lists the fixed presets that are set, in a fixed order, then the
// custom rows whose name no preset already took (case-insensitive).
func amenityViews(presets bizprofile.AmenityPresets, custom []bizprofile.Amenity) []render.AmenityView {
	var out []render.AmenityView
	for _, a := range []struct {
		name string
		v    *bool
	}{
		{"Parking", presets.Parking}, {"Wheelchair access", presets.WheelchairAccess}, {"Wifi", presets.Wifi},
		{"Toilets", presets.Toilets}, {"Air conditioning", presets.AirConditioning},
	} {
		if a.v != nil {
			out = append(out, render.AmenityView{Name: a.name, Value: *a.v})
		}
	}
	taken := len(out)
	for _, c := range custom {
		if !slices.ContainsFunc(out[:taken], func(a render.AmenityView) bool { return strings.EqualFold(a.Name, c.Name) }) {
			out = append(out, render.AmenityView{Name: c.Name, Value: c.Value})
		}
	}
	return out
}

func contactPointViews(points []bizprofile.ContactPoint) []render.ContactPointView {
	var out []render.ContactPointView
	for _, c := range points {
		out = append(out, render.ContactPointView{
			Type: c.Type, Phone: c.Phone, Email: c.Email,
			Name: c.Name, AreaServed: c.AreaServed, AvailableLanguage: c.AvailableLanguage,
		})
	}
	return out
}

// localeNodeIDs maps every locale tag of set to the suffix of its
// LocalBusiness @id: the stored URL segment, else the lowercased tag. A
// fallback that equals another locale's segment would give two businesses the
// same @id, so it becomes "<tag>-default".
func localeNodeIDs(set *entity.LocaleSet) map[string]string {
	segments := make(map[string]bool)
	for _, tag := range set.Tags() {
		if seg, _ := set.Segment(tag); seg != "" {
			segments[seg] = true
		}
	}
	ids := make(map[string]string, len(segments))
	for _, tag := range set.Tags() {
		seg, _ := set.Segment(tag)
		if seg == "" {
			seg = strings.ToLower(tag)
			if segments[seg] {
				seg += "-default"
			}
		}
		ids[tag] = seg
	}
	return ids
}

// localeSummaries lists every public locale of a multi-locale set with the
// fields the Organization node uses, resolved from the cards whether or not a
// locale has an office. It is nil on a one-locale site or when the profiles
// cannot be read. Home is left empty: the caller knows the URL snapshot.
func localeSummaries(cfg *siteconfig.Config, set *entity.LocaleSet) ([]render.LocaleSummary, error) {
	if !set.Multi() {
		return nil, nil
	}
	site, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return nil, err
	}
	site = bizprofile.FromLegacy(site, cfg.Phone, cfg.BusinessHours, cfg.PostalAddress)
	cards, err := bizprofile.ParseLocales(cfg.LocaleProfiles)
	if err != nil {
		return nil, err
	}
	var out []render.LocaleSummary
	for _, tag := range set.PublicTags() {
		var card *bizprofile.Profile
		var own bizprofile.Profile
		var office bool
		if tag == set.Default() {
			// The default business is the site profile itself. Its phone is
			// the Organization's, so the locale adds no contact point of its own.
			own = site
			own.Phone = ""
			card = &own
			office = bizprofile.ResolveDefault(site).Office
		} else if c, ok := cards[tag]; ok {
			card, own = &c, c
		}
		res := bizprofile.ResolveContact(site, card)
		p := res.Profile
		if tag != set.Default() {
			office = res.Office
		}
		out = append(out, render.LocaleSummary{
			Tag: tag, Segment: strings.TrimPrefix(set.Prefix(tag), "/"), Default: tag == set.Default(),
			CountryName: p.CountryName, Phone: own.Phone, GeoRegion: p.GeoRegion,
			Language: languageName(tag), PriceRange: p.PriceRange, Currency: p.Currency,
			ContactPoints: contactPointViews(own.ContactPoints), HasOffice: office,
			CatalogName: p.CatalogName, ServiceProvider: p.ServiceProvider != nil && *p.ServiceProvider,
			AdditionalProperties: propertyViews(p.AdditionalProperties),
		})
	}
	return out, nil
}

// languageName is the English name of the language of a BCP 47 tag ("French"
// for "fr-CA"), or "" when the tag cannot be parsed or has no name.
func languageName(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return ""
	}
	base, _ := t.Base()
	return display.English.Languages().Name(base)
}

// localeBusinessView resolves the local business of loc for a page view, or nil
// when the locale prints none, and the locale's geo region, which does not
// depend on the office. A profile that cannot be read is logged and
// treated as no office, so the page keeps its Organization and WebSite nodes.
func (s *Server) localeBusinessView(ctx context.Context, set *entity.LocaleSet, loc string) (*render.BusinessView, string) {
	if s.siteConfig == nil {
		return nil, ""
	}
	cfg, err := s.siteConfig.Get(ctx)
	if err != nil {
		return nil, ""
	}
	b, err := localeBusiness(cfg, set, loc)
	if err != nil {
		s.logger.Warn("render: invalid business profile, no local business printed", "locale", loc, "error", err)
		return nil, ""
	}
	return b, localeGeoRegion(cfg, set, loc)
}

// localeGeoRegion is the geo region of locale loc: the card's own value, else
// the site-wide one. It is empty on a site with fewer than two locales, for a
// locale that is not configured and for an unreadable profile. A locale without
// an office or an address of its own still has one.
func localeGeoRegion(cfg *siteconfig.Config, set *entity.LocaleSet, loc string) string {
	if _, ok := set.Segment(loc); !ok || !set.Multi() {
		return ""
	}
	site, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return ""
	}
	if loc == set.Default() {
		return site.GeoRegion
	}
	cards, err := bizprofile.ParseLocales(cfg.LocaleProfiles)
	if err != nil {
		return ""
	}
	if c, ok := cards[loc]; ok && (c.GeoRegion != "" || !c.Inherits("geo_region")) {
		return c.GeoRegion
	}
	return site.GeoRegion
}

// localeBusiness resolves the local business of locale loc. The default locale
// is the default business itself (the site profile, printed only with its
// office switch on); every other locale is its card over that profile. A site
// with fewer than two locales has only the default business, whatever loc is,
// and its @id suffix is the site language ("ja" gives #localbusiness-ja, the
// id the same locale keeps as the unprefixed default of a multi-locale site).
// It returns nil for a locale that is not configured, has no office, or has
// no street or city of its own.
func localeBusiness(cfg *siteconfig.Config, set *entity.LocaleSet, loc string) (*render.BusinessView, error) {
	var seg string
	if set.Multi() {
		if _, ok := set.Segment(loc); !ok {
			return nil, nil
		}
		seg = localeNodeIDs(set)[loc]
	} else {
		loc = set.Default()
		if loc == "" {
			loc = defaultStringsTag(set, siteLanguage(cfg))
		}
		seg = strings.ToLower(loc)
	}
	site, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return nil, err
	}
	site = bizprofile.FromLegacy(site, cfg.Phone, cfg.BusinessHours, cfg.PostalAddress)
	cards, err := bizprofile.ParseLocales(cfg.LocaleProfiles)
	if err != nil {
		return nil, err
	}
	var card *bizprofile.Profile
	var res bizprofile.Resolved
	if !set.Multi() || loc == set.Default() {
		res = bizprofile.ResolveDefault(site)
	} else {
		if c, ok := cards[loc]; ok {
			card = &c
		}
		res = bizprofile.Resolve(site, card)
	}
	if !res.Office {
		return nil, nil
	}
	// Inherited services keep the site's prices, so they keep the site's
	// currency; a locale that lists its own services uses its own.
	servicesCurrency := res.Profile.Currency
	if card == nil || len(card.Services) == 0 {
		servicesCurrency = site.Currency
	}
	return newBusinessView(res.Profile, seg, servicesCurrency), nil
}

// pageContact is the contact of the page's locale, empty when the profile
// cannot be read: contact links then fall back to the site phone and email.
func (s *Server) pageContact(ctx context.Context, loc string) render.ContactView {
	if s.siteConfig == nil {
		return render.ContactView{}
	}
	cfg, err := s.siteConfig.Get(ctx)
	if err != nil {
		return render.ContactView{}
	}
	return localeContact(cfg, s.urlSnapshot(ctx).Locales(), loc)
}

// localeContact resolves the phone and email of locale loc: the default
// locale and one-locale sites use the site-wide profile (with the legacy
// phone merged in), every other locale its card over that profile. An
// unreadable profile gives an empty contact.
func localeContact(cfg *siteconfig.Config, set *entity.LocaleSet, loc string) render.ContactView {
	site, err := bizprofile.Parse(cfg.BusinessProfile)
	if err != nil {
		return render.ContactView{}
	}
	site = bizprofile.FromLegacy(site, cfg.Phone, cfg.BusinessHours, cfg.PostalAddress)
	if set == nil || !set.Multi() || loc == "" || loc == set.Default() {
		return render.ContactView{Phone: site.Phone, Email: site.Email}
	}
	cards, err := bizprofile.ParseLocales(cfg.LocaleProfiles)
	if err != nil {
		return render.ContactView{}
	}
	var card *bizprofile.Profile
	if c, ok := cards[loc]; ok {
		card = &c
	}
	p := bizprofile.ResolveContact(site, card).Profile
	return render.ContactView{Phone: p.Phone, Email: p.Email}
}

// contactFloat reads the floating contact link settings; settings that fail
// validation count as disabled.
func contactFloat(cfg *siteconfig.Config) render.ContactFloat {
	cb := siteconfig.ParseContactButton(cfg.ThemeExtra)
	if !cb.Enabled || len(cb.Validate()) > 0 {
		return render.ContactFloat{}
	}
	return render.ContactFloat{Enabled: true, Channel: cb.Channel, Position: cb.Position, Label: cb.Label, To: cb.To, Message: cb.Message}
}

// newBusinessView maps a resolved business profile to the local business view
// with the given node id.
func newBusinessView(p bizprofile.Profile, seg, servicesCurrency string) *render.BusinessView {
	b := &render.BusinessView{
		ServicesCurrency: servicesCurrency,
		ID:               seg, Type: p.BusinessType, Name: p.Name,
		Phone: p.Phone, Fax: p.Fax, Email: p.Email, Hours: p.HoursNote, TaxID: p.TaxID,
		VATID: p.VATID, Description: p.Description, Image: p.Image, CountryName: p.CountryName,
		Address: render.Address{Street: p.Address.Street, City: p.Address.City, State: p.Address.State,
			PostalCode: p.Address.PostalCode, Country: p.Address.Country},
		POBox: p.Address.POBox, Lat: p.Address.Lat, Lng: p.Address.Lng,
		MapURL: p.Address.MapURL, GBPURL: p.Address.GBPURL,
		AreaServed: p.AreaServed, Currency: p.Currency, PriceRange: p.PriceRange, GeoRegion: p.GeoRegion,
		SameAs: p.SameAs, Rating: ratingView(p.Rating),
		ContactPoints:        contactPointViews(p.ContactPoints),
		AdditionalProperties: propertyViews(p.AdditionalProperties),
		BusinessDetails:      businessDetails(p),
		MenuURL:              p.MenuURL, ServiceRadiusKm: p.ServiceRadiusKm,
		Amenities:           amenityViews(p.AmenityPresets, p.Amenities),
		AcceptsReservations: p.AcceptsReservations, PublicAccess: p.PublicAccess, FreeEntry: p.FreeEntry,
	}
	for _, h := range p.OpeningHours {
		b.OpeningHours = append(b.OpeningHours, render.HoursView{Days: h.Days, Opens: h.Opens, Closes: h.Closes})
	}
	for _, h := range p.SpecialHours {
		b.SpecialHours = append(b.SpecialHours, render.SpecialHoursView{From: h.From, To: h.To, Closed: h.Closed, Opens: h.Opens, Closes: h.Closes})
	}
	return b
}

// postalAddress decodes the site config's address JSON for the theme and the
// Organization JSON-LD. Zero when unset or malformed.
func postalAddress(raw jsontext.Value) render.Address {
	var a render.Address
	if len(raw) == 0 || jsonx.Unmarshal(raw, &a, jsonx.Stored) != nil {
		return render.Address{}
	}
	return a
}
