package render

import (
	"context"
	"encoding/json/jsontext"
	"html/template"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/runenv"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/urlpattern"
)

// metaPair is one <meta> tag, keyed by name= or property=.
type metaPair struct {
	Key     string
	Content string
}

// headView is the data the "head" partial renders. It is built by buildHeadView
// from a PageView (plus any head filter output) and holds only escaped-on-render
// strings, except Scripts and Comment which the host constructs itself from
// marshaled JSON / sanitised text (never from raw tenant or plugin strings).
type headView struct {
	Title       string
	Description string
	Canonical   string
	Robots      string
	// Icon is the owner's favicon address ("" = the theme's root icons).
	Icon string
	// Prev and Next are the absolute rel="prev"/"next" URLs of a paginated listing.
	Prev, Next string
	// Alt are the hreflang alternates, x-default last. Nil on a one-locale page.
	Alt     []altLink
	OG      []metaPair
	Feeds   []FeedLink
	Twitter []metaPair
	// Meta are extra <meta name> tags, such as geo.region on a locale page.
	Meta []metaPair
	Ext  []extTag
	// Scripts are complete <script type="application/ld+json"> elements.
	Scripts []template.HTML
	// Comment is an optional AI-crawler HTML comment.
	Comment template.HTML

	// defaultRobots and logoImage mark the two core fallbacks (the bare robots
	// default and the site logo as share image) that plugin head tags replace.
	defaultRobots, logoImage bool
}

// altLink is one <link rel="alternate" hreflang> entry.
type altLink struct {
	Lang string
	Href string
}

// hreflangLinks builds the hreflang entries: every alternate that has a copy,
// then x-default. A paginated page (its canonical is the page itself) gets none.
func hreflangLinks(v *PageView) []altLink {
	if len(v.Alternates) == 0 || (v.Pagination != nil && v.Pagination.Page >= 2) {
		return nil
	}
	alt := make([]altLink, 0, len(v.Alternates)+1)
	for _, a := range v.Alternates {
		if !a.Missing {
			alt = append(alt, altLink{Lang: a.Lang, Href: a.Href})
		}
	}
	if v.XDefaultHref != "" {
		alt = append(alt, altLink{Lang: "x-default", Href: v.XDefaultHref})
	}
	return alt
}

// TaglineFallback returns description, or the site tagline when description is
// empty and the page is in the site's default language. The tagline is written
// in that language only, so any other locale gets no fallback.
func TaglineFallback(description, tagline string, defaultLanguage bool) string {
	if description == "" && defaultLanguage {
		return tagline
	}
	return description
}

// seoHead builds the SEO-derived part of the head from the page view. With
// replaceSiteGraph the generic Organization/WebSite graph is omitted because
// a head filter supplies its own.
func seoHead(v *PageView, replaceSiteGraph bool) headView {
	return seoHeadWith(context.Background(), v, replaceSiteGraph, nil)
}

// seoHeadWith is seoHead with the render.site_graph filter, which extends the
// core graph unless a head filter replaced it.
func seoHeadWith(ctx context.Context, v *PageView, replaceSiteGraph bool, sg SiteGraphFilter) headView {
	h := headView{}

	rawTitle := firstNonEmpty(v.Page.Title, v.Page.Name, v.Site.Name)
	if v.Page.TitleSet && (v.Page.TitleExact || seo.MentionsSite(rawTitle, v.Site.Name)) {
		h.Title = rawTitle
	} else {
		h.Title = titleWithSite(rawTitle, v.Site.Name) // "<title> | <site>", like the Next.js title template
	}
	h.Description = v.Page.Description
	if v.SEO != nil {
		applySEOTemplates(&h, v, rawTitle)
	}
	// A page without its own description or a template one falls back to the
	// site tagline; an empty tagline leaves no description tag at all. The
	// tagline is single-language (ADR 0003), so only default-language pages
	// use it, whether or not the default locale has a URL prefix.
	h.Description = TaglineFallback(h.Description, v.Site.Tagline, v.Locale == "" || v.DefaultLocale)
	h.Canonical = firstNonEmpty(v.Page.CanonicalURL, strings.TrimRight(v.BaseURL, "/")+urlpattern.PublicPath(v.Path, v.TrailingSlash))
	h.Alt = hreflangLinks(v)
	h.Icon = v.Site.FaviconURL
	if v.Preview {
		h.Robots = "noindex,follow"
	} else if runenv.Staging() {
		h.Robots = "noindex"
	} else {
		h.Robots = seo.ComposeRobots(seo.ParseDirectives(v.Page.RobotsRaw), robotsDefaults(v.SEO), v.Page.NoIndex || settingsNoIndex(v))
		h.defaultRobots = strings.TrimSpace(v.Page.RobotsRaw) == "" && robotsDefaults(v.SEO) == nil && strings.HasPrefix(h.Robots, "index")
	}

	if p := v.Pagination; p != nil {
		if p.HasPrev {
			h.Prev = absURL(v.BaseURL, p.PrevURL)
		}
		if p.HasNext {
			h.Next = absURL(v.BaseURL, p.NextURL)
		}
	}

	for _, f := range v.Site.Feeds {
		f.Href = absURL(v.BaseURL, f.Href)
		h.Feeds = append(h.Feeds, f)
	}

	socialHead(&h, v, rawTitle)

	for _, raw := range v.JSONLD {
		if s, ok := jsonLDScript(raw); ok {
			h.Scripts = append(h.Scripts, s)
		}
	}
	if len(v.Breadcrumb) > 0 && !v.NoBreadcrumbLD {
		if s, ok := marshalLDScript(breadcrumbLD(v)); ok {
			h.Scripts = append(h.Scripts, s)
		}
	}
	if v.Kind == KindArchive {
		if s, ok := marshalLDScript(collectionPageLD(v, h)); ok {
			h.Scripts = append(h.Scripts, s)
		}
	}
	if !replaceSiteGraph {
		if s, ok := marshalLDScript(SiteGraph(ctx, sg, v)); ok {
			h.Scripts = append(h.Scripts, s)
		}
	}

	if c := commentText(v.AICrawlerComment); c != "" {
		h.Comment = template.HTML("<!-- " + c + " -->") // #nosec G203 -- commentText strips "--"
	}
	return h
}

func appendMeta(dst []metaPair, key, content string) []metaPair {
	if content == "" {
		return dst
	}
	return append(dst, metaPair{Key: key, Content: content})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// absURL resolves a possibly relative path against base.
func absURL(base, u string) string {
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
		return strings.TrimRight(base, "/") + u
	}
	return u
}

func breadcrumbLD(v *PageView) map[string]any {
	items := make([]map[string]any, 0, len(v.Breadcrumb))
	for i, c := range v.Breadcrumb {
		item := map[string]any{
			"@type":    "ListItem",
			"position": i + 1,
			"name":     c.Name,
		}
		if c.URL != "" {
			item["item"] = absURL(v.BaseURL, c.URL)
		}
		items = append(items, item)
	}
	doc := map[string]any{
		"@context":        "https://schema.org",
		"@type":           "BreadcrumbList",
		"itemListElement": items,
	}
	// A stable @id lets other nodes reference the trail; it is anchored on the
	// last crumb's URL (the current page). Like the Next BreadcrumbJsonLd, a
	// last crumb without a URL anchors on the bare base URL.
	last := v.Breadcrumb[len(v.Breadcrumb)-1]
	if last.URL != "" {
		doc["@id"] = absURL(v.BaseURL, last.URL) + "#breadcrumb"
	} else {
		doc["@id"] = v.BaseURL + "#breadcrumb"
	}
	return doc
}

// SiteGraph is the site-wide @graph document the page head emits: the core
// Organization + WebSite graph extended by the render.site_graph filter sg
// (nil for none). A filter answer that cannot be encoded is dropped for the
// core graph. The admin preview and the head both call it.
func SiteGraph(ctx context.Context, sg SiteGraphFilter, v *PageView) map[string]any {
	core := siteGraphLD(v)
	doc := extendSiteGraph(ctx, sg, v, core)
	if sg != nil {
		if _, err := jsonx.Marshal(doc, jsonx.HTMLSafe); err != nil {
			return core
		}
	}
	return doc
}

// siteGraphLD is the Organization + WebSite @graph. Ids, urls and the
// WebSite SearchAction (the site search route) match the Next.js JSON-LD so
// @id references from entity documents (base#organization) resolve.
func siteGraphLD(v *PageView) map[string]any {
	base := strings.TrimRight(v.BaseURL, "/")
	org := orgNode(v, base)
	site := map[string]any{
		"@type":     "WebSite",
		"@id":       base + "#website",
		"url":       base,
		"name":      v.Site.Name,
		"publisher": map[string]any{"@id": base + "#organization"},
		"potentialAction": map[string]any{
			"@type": "SearchAction",
			"target": map[string]any{
				"@type":       "EntryPoint",
				"urlTemplate": base + "/search?q={search_term_string}",
			},
			"query-input": "required name=search_term_string",
		},
	}
	// The organisation's alternate name doubles as the site's: Google reads
	// WebSite.alternateName when it picks the site name shown in results.
	setIf(site, "alternateName", v.Site.Org.AlternateName)
	if v.Site.Language != "" {
		site["inLanguage"] = v.Site.Language
	}
	graph := []any{org}
	if v.Business != nil {
		graph = append(graph, localBusinessLD(v, base))
	}
	graph = append(graph, site)
	return map[string]any{"@context": "https://schema.org", "@graph": graph}
}

// ratingLD is the AggregateRating node, or nil without a value. Best and Worst
// print when set. Count prints as ratingCount (a string) by default and as
// reviewCount (a JSON number) when the owner counts reviews; a review count
// that is not a plain number is left out.
func ratingLD(r Rating) map[string]any {
	if r.Value == "" {
		return nil
	}
	out := map[string]any{"@type": "AggregateRating", "ratingValue": r.Value}
	setIf(out, "bestRating", r.Best)
	setIf(out, "worstRating", r.Worst)
	if r.CountType == "reviews" {
		if n, ok := bizprofile.ParseDecimal(r.Count); ok {
			out["reviewCount"] = n
		}
	} else {
		setIf(out, "ratingCount", r.Count)
	}
	return out
}

// setIf sets key only for a non-empty value.
func setIf(m map[string]any, key, val string) {
	if val != "" {
		m[key] = val
	}
}

// setList sets key to vals only when there are any.
func setList(m map[string]any, key string, vals []string) {
	if len(vals) > 0 {
		m[key] = vals
	}
}

// namedLD is a node of the given type with a name and an optional url, nil
// without a name.
func namedLD(typ, name, u string) map[string]any {
	if name == "" {
		return nil
	}
	n := map[string]any{"@type": typ, "name": name}
	setIf(n, "url", u)
	return n
}

// namedListLD maps people to nodes of typ, skipping nameless ones.
func namedListLD(typ string, people []PersonView) any {
	var out []any
	for _, p := range people {
		if n := namedLD(typ, p.Name, p.URL); n != nil {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return oneOrList(out)
}

// serviceURL resolves a service address for the page. An absolute address (and
// anything that is not a single-slash site path, such as //host or /\host) is
// returned unchanged. A site path opens under the page's locale: a locale page
// uses that locale's home, a shared page the default locale's, and a site
// without locales the base.
func serviceURL(v *PageView, base, raw string) string {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `/\`) {
		return raw
	}
	for _, l := range v.Locales {
		if (localePage(v) && l.Tag == v.Locale) || (v.Shared && l.Default) {
			if l.Home != "" {
				return strings.TrimRight(l.Home, "/") + raw
			}
		}
	}
	return strings.TrimRight(base, "/") + raw
}

// offerCatalogLD is the services as an OfferCatalog, nil without a named one.
func offerCatalogLD(v *PageView, base string, d BusinessDetails, currency string) map[string]any {
	var offers []any
	for _, s := range d.Services {
		if s.Name == "" {
			continue
		}
		svc := map[string]any{"@type": "Service", "name": s.Name}
		setIf(svc, "description", s.Description)
		setIf(svc, "url", serviceURL(v, base, s.URL))
		if d.ServiceProvider {
			svc["provider"] = map[string]any{"@id": base + "#organization"}
		}
		offer := map[string]any{"@type": "Offer", "itemOffered": svc}
		if price, ok := bizprofile.ParseDecimal(s.Price); ok {
			offer["price"] = price
			setIf(offer, "priceCurrency", currency)
		}
		if spec := priceSpecLD(s, currency); spec != nil {
			offer["priceSpecification"] = spec
		}
		offers = append(offers, offer)
	}
	if len(offers) == 0 {
		return nil
	}
	return map[string]any{"@type": "OfferCatalog", "name": firstNonEmpty(d.CatalogName, "Services"), "itemListElement": offers}
}

// priceSpecLD is the service's price range, nil unless a minimum or maximum parses.
func priceSpecLD(s ServiceView, currency string) map[string]any {
	spec := map[string]any{"@type": "UnitPriceSpecification"}
	if n, ok := bizprofile.ParseDecimal(s.PriceMin); ok {
		spec["minPrice"] = n
	}
	if n, ok := bizprofile.ParseDecimal(s.PriceMax); ok {
		spec["maxPrice"] = n
	}
	if len(spec) == 1 {
		return nil
	}
	setIf(spec, "priceCurrency", currency)
	setIf(spec, "unitText", s.UnitText)
	return spec
}

// propertyLD is the additional properties as PropertyValue nodes; rows without
// a name are skipped. A value that parses as a decimal prints as a number.
func propertyLD(props []PropertyView) []any {
	var out []any
	for _, p := range props {
		if p.Name == "" {
			continue
		}
		n := map[string]any{"@type": "PropertyValue", "name": p.Name}
		if f, ok := bizprofile.ParseDecimal(p.Value); ok {
			n["value"] = f
		} else {
			setIf(n, "value", p.Value)
		}
		if f, ok := bizprofile.ParseDecimal(p.MinValue); ok {
			n["minValue"] = f
		}
		if f, ok := bizprofile.ParseDecimal(p.MaxValue); ok {
			n["maxValue"] = f
		}
		setIf(n, "unitText", p.UnitText)
		out = append(out, n)
	}
	return out
}

// actionsLD is the booking and order links as Reserve/Order actions.
func actionsLD(booking, order string) []any {
	var out []any
	for _, a := range []struct{ typ, url string }{{"ReserveAction", booking}, {"OrderAction", order}} {
		if a.url != "" {
			out = append(out, map[string]any{"@type": a.typ, "target": map[string]any{"@type": "EntryPoint", "urlTemplate": a.url}})
		}
	}
	return out
}

// amenitiesLD is the amenities as LocationFeatureSpecification nodes.
func amenitiesLD(amenities []AmenityView) []any {
	var out []any
	for _, a := range amenities {
		if a.Name != "" {
			out = append(out, map[string]any{"@type": "LocationFeatureSpecification", "name": a.Name, "value": a.Value})
		}
	}
	return out
}

// setDetailsLD prints the extended details shared by the Organization and the
// local business, each only when set. currency is the services' price currency.
func setDetailsLD(n map[string]any, v *PageView, base string, d BusinessDetails, currency string) {
	setIf(n, "naics", d.Naics)
	setIf(n, "isicV4", d.Isic)
	setIf(n, "duns", d.Duns)
	setIf(n, "leiCode", d.Lei)
	setIf(n, "globalLocationNumber", d.Gln)
	if f := namedListLD("Person", d.Founders); f != nil {
		n["founder"] = f
	}
	if p := namedLD("Organization", d.ParentOrg.Name, d.ParentOrg.URL); p != nil {
		n["parentOrganization"] = p
	}
	if len(d.Brands) > 0 {
		brands := make([]any, 0, len(d.Brands))
		for _, b := range d.Brands {
			brands = append(brands, map[string]any{"@type": "Brand", "name": b})
		}
		n["brand"] = oneOrList(brands)
	}
	setList(n, "knowsAbout", d.KnowsAbout)
	setList(n, "award", d.Awards)
	if m := namedListLD("Organization", d.Memberships); m != nil {
		n["memberOf"] = m
	}
	if c := offerCatalogLD(v, base, d, currency); c != nil {
		n["hasOfferCatalog"] = c
	}
	if a := actionsLD(d.BookingURL, d.OrderURL); len(a) > 0 {
		n["potentialAction"] = oneOrList(a)
	}
}

// appendUnique appends the non-empty values not already in dst.
func appendUnique(dst []string, vals ...string) []string {
	for _, v := range vals {
		if v == "" || slices.Contains(dst, v) {
			continue
		}
		dst = append(dst, v)
	}
	return dst
}

// jsonLDScript wraps an already-built JSON-LD document.
func jsonLDScript(raw jsontext.Value) (template.HTML, bool) {
	if !jsonx.Valid(raw) {
		return "", false
	}
	return ldScriptFromBytes(raw)
}

func marshalLDScript(doc any) (template.HTML, bool) {
	b, err := jsonx.Marshal(doc, jsonx.HTMLSafe)
	if err != nil {
		return "", false
	}
	return ldScriptFromBytes(b)
}

// ldScriptFromBytes re-encodes raw with jsonx.HTMLSafe (which escapes <, >,
// & and U+2028/9) and additionally rewrites "</" so the payload can never
// close the script element.
func ldScriptFromBytes(raw []byte) (template.HTML, bool) {
	b, err := jsonx.Marshal(jsontext.Value(raw), jsonx.HTMLSafe)
	if err != nil {
		return "", false
	}
	body := strings.ReplaceAll(string(b), "</", `<\/`)
	return template.HTML(`<script type="application/ld+json">` + body + `</script>`), true // #nosec G203 -- JSON-encoded, "<" escaped
}

// commentText makes s safe for the inside of an HTML comment.
func commentText(s string) string {
	s = strings.TrimSpace(s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "")
	}
	s = strings.TrimRight(s, "-! ")
	return strings.NewReplacer("\x00", "").Replace(s)
}

// seoInput describes the page for the template resolver.
func seoInput(v *PageView, rawTitle string) seo.Input {
	kind := v.Kind
	if kind == "" {
		kind = KindPage
		if v.EntityID != "" {
			kind = KindSingle
		}
	}
	in := seo.Input{
		Kind:            seo.Kind(kind),
		SchemaSlug:      v.SchemaSlug,
		HandTitle:       v.Page.Title,
		HandDescription: v.Page.Description,
		TitleSet:        v.Page.TitleSet,
		TitleExact:      v.Page.TitleExact,
		DescriptionSet:  v.Page.DescriptionSet,
		Vars: seo.Vars{
			Title:    rawTitle,
			SiteName: v.Site.Name,
			Tagline:  v.Site.Tagline,
			Archive:  v.Page.Name,
		},
	}
	if e := v.Entity; e != nil {
		in.Vars.Excerpt = e.Excerpt
		if !e.PublishedAt.IsZero() {
			in.Vars.Date = e.PublishedAt.UTC().Format("2006-01-02")
		}
		if e.Author != nil {
			in.Vars.Author = e.Author.Name
		}
	}
	if v.Author != nil {
		in.Vars.Author = v.Author.Name
	}
	if v.Term != nil {
		in.TermKind = v.Term.Kind
		in.Vars.Term = v.Term.Name
	}
	in.Vars.SearchPhrase = v.Query
	if p := v.Pagination; p != nil {
		if p.Page > 1 {
			in.Vars.Page = p.Page
		}
		if p.TotalPages > 1 {
			in.Vars.PageTotal = p.TotalPages
		}
	}
	return in
}

// applySEOTemplates sets the title and description from the site's templates.
// With the default templates and no description template it changes nothing and
// allocates nothing, so the legacy head stays byte-identical.
func applySEOTemplates(h *headView, v *PageView, rawTitle string) {
	in := seoInput(v, rawTitle)
	legacy := seo.IsLegacyTitle(v.SEO, in)
	if legacy && !seo.HasDescriptionTemplate(v.SEO, in) {
		return
	}
	r := seo.Resolve(v.SEO, in)
	if !legacy || in.TitleSet && in.TitleExact {
		h.Title = r.Title
	}
	if r.Description != "" {
		h.Description = r.Description
	}
}

// titleWithSite appends " | <site>" to a page title, matching the Next.js
// title template. The site name alone, and titles that already end with it
// after a separator (" | ", " - ", " – ", " — ", " · ", " : "; imported SEO
// titles carry the old site's template), and titles that start with it, are
// left as they are.
func titleWithSite(title, site string) string {
	site = strings.TrimSpace(site)
	if site == "" || title == site || seo.StartsWithSite(title, site) {
		return title
	}
	for _, sep := range []string{" | ", " - ", " – ", " — ", " · ", " : "} {
		if strings.HasSuffix(title, sep+site) {
			return title
		}
	}
	return title + " | " + site
}

// collectionPageLD describes an archive listing, like the Next.js blog page.
func collectionPageLD(v *PageView, h headView) map[string]any {
	n := len(v.Items)
	if v.Pagination != nil {
		n = v.Pagination.Total
	}
	doc := map[string]any{
		"@context":      "https://schema.org",
		"@type":         "CollectionPage",
		"name":          firstNonEmpty(v.Page.Title, v.Page.Name),
		"url":           h.Canonical,
		"numberOfItems": n,
	}
	if h.Description != "" {
		doc["description"] = h.Description
	}
	return doc
}

// robotsDefaults returns the site-wide robots defaults, nil when none are saved.
func robotsDefaults(s *seo.Settings) *seo.Robots {
	if s == nil || s.Robots.IsZero() {
		return nil
	}
	return &s.Robots
}

// settingsNoIndex reports whether the saved index switches make the page noindex.
func settingsNoIndex(v *PageView) bool {
	termKind := ""
	if v.Term != nil {
		termKind = v.Term.Kind
	}
	return v.SEO.NoIndexView(string(v.Kind), v.SchemaSlug, termKind)
}
