package wpimport

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ItemNote is an item the report points at, with the reason.
type ItemNote struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Title  string `json:"title"`
	Link   string `json:"link"`
	Reason string `json:"reason"`
}

// Fidelity counts items by how faithfully they import.
type Fidelity struct {
	High    int `json:"high"`
	Medium  int `json:"medium"`
	Low     int `json:"low"`
	Percent int `json:"percent"` // share of items imported without loss
}

// Report is the scan of a source: what is there and what will not survive.
type Report struct {
	// FormSources lists the form plugins found, with how each is read.
	FormSources []FormSource `json:"form_sources,omitzero"`

	Source string `json:"source"`
	Site   Site   `json:"site"`

	Posts       int            `json:"posts"`
	Pages       int            `json:"pages"`
	CustomTypes map[string]int `json:"custom_types,omitempty"`
	// OffTypes are the custom types left out unless chosen.
	OffTypes     []string `json:"off_types,omitempty"`
	Drafts       int      `json:"drafts"`
	Private      int      `json:"private"`
	Media        int      `json:"media"`
	Terms        int      `json:"terms"`
	Authors      int      `json:"authors"`
	Menus        int      `json:"menus"`
	OldURLs      int      `json:"old_urls"`
	Comments     int      `json:"comments,omitzero"`      // comments and replies on imported items
	CommentPings int      `json:"comment_pings,omitzero"` // pingbacks and trackbacks (never imported)

	// SiteMode is "empty" or "existing" (see InspectSite); set by ApplySiteState.
	SiteMode        SiteMode `json:"site_mode,omitempty"`
	ExistingContent int      `json:"existing_content,omitzero"`
	// ImportedItems counts what earlier runs imported from this source: more
	// than none makes the run a re-sync (set by ApplySiteState).
	ImportedItems int    `json:"imported_items,omitzero"`
	ModeNote      string `json:"mode_note,omitempty"`

	Permalink        string `json:"permalink"`
	PermalinkPattern string `json:"permalink_pattern,omitempty"`
	// PermalinkKept is true when the new URL pattern reproduces the old URLs;
	// otherwise every changed URL gets a redirect.
	PermalinkKept bool `json:"permalink_kept"`
	// TrailingSlash is true when the WordPress permalinks end in "/".
	TrailingSlash bool `json:"trailing_slash,omitempty"`
	// PlainPermalinks is true when the published items' addresses are WordPress's
	// plain ones (?p=12, ?page_id=7). A redirect rule matches the path only; the
	// site forwards those, and the ?cat= and ?tag= archives, by the WordPress
	// id in the import's id map.
	PlainPermalinks bool `json:"plain_permalinks,omitempty"`

	SEOPlugin string `json:"seo_plugin,omitempty"`
	// SEOTitlesOnly: the source holds the plugin's titles and descriptions, not its canonical and noindex.
	SEOTitlesOnly bool           `json:"seo_titles_only,omitzero"`
	PageBuilders  []string       `json:"page_builders,omitempty"`
	Forms         []string       `json:"forms,omitempty"`
	Multilingual  []string       `json:"multilingual,omitempty"`
	DefaultLang   string         `json:"default_language,omitempty"`
	Languages     map[string]int `json:"languages,omitempty"`
	Shortcodes    map[string]int `json:"shortcodes,omitempty"` // removed from bodies
	// ShortcodesConverted counts the items per shortcode the import turns into HTML.
	ShortcodesConverted map[string]int `json:"shortcodes_converted,omitempty"`
	// FormsImported counts the Contact Form 7 shortcodes whose form is in the
	// export: the run imports the form and replaces the shortcode.
	FormsImported int `json:"forms_imported,omitzero"`
	// UnsupportedPlugins names the plugins found whose content or features
	// are not imported (see namespacePlugin); helpers that hold no content are
	// left out.
	UnsupportedPlugins []string `json:"unsupported_plugins,omitempty"`
	// Shop says what happens to the old site's shop (WooCommerce): its
	// functions do not come across, products become pages, its pages drafts.
	// "" for a site without one.
	Shop string `json:"shop,omitempty"`
	// Redirection says what happens to the Redirection plugin's rules: read
	// over REST and imported, or the export file is needed. "" when the site
	// does not run the plugin.
	Redirection string `json:"redirection,omitempty"`

	LowFidelity []ItemNote `json:"low_fidelity,omitempty"`
	MembersOnly []ItemNote `json:"members_only,omitempty"`
	Embeds      int        `json:"embeds"`
	Fidelity    Fidelity   `json:"fidelity"`
	Warnings    []string   `json:"warnings,omitempty"`
	// NoAppPassword: the site was read over REST without an application
	// password, so menus, drafts, private posts and settings were not read.
	NoAppPassword bool `json:"no_app_password,omitempty"`
	// CustomCSS says what happens to the old site's custom CSS: found, then
	// imported or refused once the run has applied it.
	CustomCSS string `json:"custom_css,omitempty"`
	// ThemeColours says what became of the old theme's palette colours.
	ThemeColours string `json:"theme_colours,omitempty"`
}

// mapped namespaces are handled (or reported) by name; they are not "unsupported".
var mappedNamespaces = map[string]string{
	"yoast/": "Yoast SEO", "rankmath/": "Rank Math", "seopress/": "SEOPress", "aioseo/": "All in One SEO", "tsf/": "The SEO Framework",
	"contact-form-7/": "Contact Form 7", "gravityforms/": "Gravity Forms", "gf/": "Gravity Forms", "wpforms/": "WPForms", "ninja-forms": "Ninja Forms",
	"elementor/": "Elementor", "pll/": "Polylang", "wpml/": "WPML", "redirection/": "Redirection",
}

var formPlugins = map[string]bool{"Contact Form 7": true, "Gravity Forms": true, "WPForms": true, "Ninja Forms": true}

// redirectionNote is the scan line for a site that runs the Redirection plugin.
func redirectionNote(f *RedirectsFile) string {
	if f == nil {
		return "its rules need the application password, or add its export file (Tools > Redirection > Export in WordPress) on the next step"
	}
	n := len(f.Rules)
	verb := "they are"
	if n == 1 {
		verb = "it is"
	}
	msg := fmt.Sprintf("%s read with the app password; %s imported as redirects", plural(n, "rule", "rules"), verb)
	if k := len(f.Skipped); k > 0 {
		msg += fmt.Sprintf(" (%d cannot be, the report lists them)", k)
	}
	return msg
}

// Scan reads the Dump and reports what the import will do, before anything is written.
func Scan(d *Dump, source string) *Report { return scan(d, source, nil) }

// runForms is what a run knows about its forms once they are imported, so the
// pages to review describe what the run did instead of what the scan expected.
type runForms struct {
	// slugs maps the form keys of the imported forms to their slugs.
	slugs map[string]string
	// unplaced lists, by plugin name, the imported forms no body places.
	unplaced map[string][]FormResult
}

// scan is Scan; with run set the bodies are converted with the forms the run
// imported, not with the forms of the Dump.
func scan(d *Dump, source string, run *runForms) *Report {
	r := &Report{Source: source, Site: d.Site, Media: len(d.Media), Terms: len(d.Terms), Authors: len(d.Authors),
		Menus: len(d.Menus), OldURLs: len(d.OldURLs), Permalink: d.Site.Permalink, SEOPlugin: d.Detect.SEOPlugin, SEOTitlesOnly: d.RawBodies && d.Detect.SEOPlugin == "aioseo",
		Multilingual: append([]string(nil), d.Detect.Multilingual...), DefaultLang: d.Detect.DefaultLang,
		Languages:    languageCounts(d.Items, d.Site.Language),
		PageBuilders: append([]string(nil), d.Detect.PageBuilders...), Shortcodes: map[string]int{},
		ShortcodesConverted: map[string]int{},
		Warnings:            append([]string(nil), d.Warnings...), CustomTypes: map[string]int{}, OffTypes: d.offTypes,
		NoAppPassword: d.NoAppPassword}
	if strings.TrimSpace(d.CustomCSS) != "" {
		r.CustomCSS = "found (" + cssSize(d.CustomCSS) + ")"
	} else {
		r.CustomCSS = d.CustomCSSNote
	}
	if p, ok := PatternFromPermalink(d.Site.Permalink); ok {
		r.PermalinkPattern, r.PermalinkKept = p, true
	}
	r.TrailingSlash = PermalinkTrailingSlash(d.Site.Permalink)
	r.PlainPermalinks = d.Site.Permalink == "" && plainPermalinks(d.Items)
	var forms []string
	approximated := 0 // Elementor pages read from their rendered HTML
	slugs := map[string]string{}
	var sources []SourceForm
	for _, f := range d.CF7 {
		sources = append(sources, cf7SourceForm(f, ViaWXR))
	}
	sources = append(sources, d.Forms...)
	for _, sf := range sources {
		addSourceFormSlug(slugs, sf, firstNonEmpty(sf.Slug, "form-"+sf.ID))
	}
	if run != nil {
		slugs = run.slugs
	}
	detected := map[string]bool{}
	for _, ns := range d.Detect.Namespaces {
		name, mapped := "", false
		for prefix, n := range mappedNamespaces {
			if strings.HasPrefix(ns, prefix) {
				name, mapped = n, true
			}
		}
		if ns == "slim-seo" { // read from each page's head, like the SEO plugins above
			name, mapped = "Slim SEO", true
		}
		switch {
		case mapped && formPlugins[name]:
			// reported in FormSources; only a shortcode with no form is "removed"
			detected[name] = true
		case mapped && name == "Redirection":
			r.Redirection = redirectionNote(d.SiteRedirects)
		case mapped:
			// Elementor among them: the plugin being on says nothing about
			// the pages, so the Page builders line names it only when an item
			// below uses it.
		case coreNamespaces[ns]:
		default:
			if name, shown := namespacePlugin(ns); shown {
				r.UnsupportedPlugins = appendUnique(r.UnsupportedPlugins, name)
			}
		}
	}
	paletteNote, w := paletteNotes(d)
	r.Warnings = append(r.Warnings, nonEmpty(w)...)
	mediaByID := MediaByID(d.Media)
	r.Shop = shopLine(d, shopProducts(d))
	archive := productArchive(d)
	for _, it := range d.Items {
		if it.Status == wpTrash || it.Status == "auto-draft" {
			continue
		}
		switch it.Type {
		case "post":
			r.Posts++
		case "page":
			r.Pages++
		default:
			r.CustomTypes[it.Type]++
		}
		switch it.Status {
		case wpPrivate:
			r.Private++
			r.MembersOnly = append(r.MembersOnly, note(it, "private: imported as a draft"))
		case wpDraft, wpPending:
			r.Drafts++
		}
		if it.Protected {
			r.MembersOnly = append(r.MembersOnly, note(it, "password protected: imported as a draft"))
		}
		for _, cm := range it.Comments {
			if cm.Type == "" || cm.Type == "comment" {
				r.Comments++
			} else {
				r.CommentPings++
			}
		}
		c := Convert(it.Content, d.RawBodies, WithMedia(mediaByID), WithForms(slugs), WithPanels(it.Meta[siteOriginPanelsKey]), WithPost(it.ID), WithFootnotes(it.Meta[footnotesKey]))
		if it.Raw != "" && it.Raw != it.Content {
			// Over REST some builders render a stripped copy without their markers
			// (Beaver Builder outside the main loop); the raw body still names them.
			for _, b := range DetectBuilders(it.Raw) {
				c.Builders = appendUnique(c.Builders, b)
			}
		}
		r.Embeds += c.Embeds
		r.FormsImported += c.FormsImported
		for _, sc := range c.Shortcodes {
			r.Shortcodes[sc]++
		}
		for _, sc := range c.ShortcodesConverted {
			r.ShortcodesConverted[sc]++
		}
		lost := append([]string(nil), c.Forms...)
		reasons := []string{}
		level := 0 // 0 high, 1 medium, 2 low
		if c.WPBakery > 0 && len(c.Builders) == 1 && c.Builders[0] == "WPBakery" {
			// The shortcodes were converted: only the layout is lost, unless
			// something else was removed or an image could not be found.
			r.PageBuilders = appendUnique(r.PageBuilders, "WPBakery")
			reasons = append(reasons, wpbakeryReason)
			level = 1
			if len(c.Shortcodes)+len(c.Forms)+len(c.Dropped)+len(c.MissingImages) > 0 {
				level = 2
			}
			if len(c.MissingImages) > 0 {
				reasons = append(reasons, "images not found in the media library: "+listCapped(c.MissingImages, maxListedMissing))
			}
		} else if c.Divi > 0 && len(c.Builders) == 1 && c.Builders[0] == "Divi" {
			r.PageBuilders = appendUnique(r.PageBuilders, "Divi")
			reasons = append(reasons, diviReason)
			level = 1
			if len(c.Shortcodes)+len(c.Forms)+len(c.Dropped)+len(c.MissingImages) > 0 {
				level = 2
			}
		} else if lr, ok := buildLayout(&it, c.Builders, layoutEnv{}); ok && lr.Builder == "Elementor" && (it.Type == "page" && lr.Doc != nil || it.Type == "post") {
			r.PageBuilders = appendUnique(r.PageBuilders, lr.Builder)
			level = 1
			reasons = append(reasons, elementorReason(it, lr))
			if it.Type == "page" && lr.Route == RouteHTML {
				approximated++
			}
			if lr.Doc != nil && lr.DeviceOnly > 0 {
				reasons = appendUnique(reasons, deviceRowsReason)
			}
			if it.Type == "page" && len(lr.Dropped) > 0 {
				level = 2
				reasons = append(reasons, "widgets without a match (text kept): "+listCapped(lr.Dropped, maxListedMissing))
			}
			for _, w := range lr.Dropped {
				if name := elementorFormWidgets[w]; name != "" {
					lost = appendUnique(lost, name)
				}
			}
		} else if len(c.Builders) > 0 {
			level = 2
			for _, b := range c.Builders {
				r.PageBuilders = appendUnique(r.PageBuilders, b)
			}
			reasons = append(reasons, "page builder ("+strings.Join(c.Builders, ", ")+"): layout is not kept, review the text")
		}
		if len(c.NotRebuilt) > 0 {
			level = 2
			reasons = append(reasons, "missing from the export file, add again by hand: "+countedList(c.NotRebuilt))
		}
		if len(c.Rebuilt) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "rebuilt from their saved settings, check the look: "+countedList(c.Rebuilt))
		}
		if c.DeviceRows > 0 {
			level = max(level, 1) // kept, so never the review-the-text level
			reasons = appendUnique(reasons, deviceRowsReason)
		}
		if len(c.Shortcodes) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "shortcodes removed: "+strings.Join(c.Shortcodes, ", "))
		}
		for _, f := range lost {
			forms = appendUnique(forms, f)
		}
		if len(lost) > 0 {
			sort.Strings(lost)
			level = max(level, 1)
			reasons = append(reasons, formReasons(lost, run)...)
		}
		if len(c.Dropped) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "embeds removed: "+strings.Join(c.Dropped, ", "))
		}
		if len(c.GalleryMissing) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "gallery pictures not in the export file, add them by hand: "+listCapped(c.GalleryMissing, maxListedMissing))
		}
		if len(it.AdminNotices) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "left out an error message that only administrators of the old site could see, from "+
				strings.Join(it.AdminNotices, ", ")+": check whether this page still needs the feed")
		}
		if len(c.MediaLinked) > 0 {
			level = max(level, 1)
			reasons = append(reasons, "video player replaced by a link to the file: "+strings.Join(c.MediaLinked, ", "))
		}
		if c.ShopParts {
			level = max(level, 1)
			reasons = append(reasons, shopPartsReason)
		}
		if note := paletteNote(it); note != "" {
			level = max(level, 1)
			reasons = append(reasons, note)
		}
		if it.Status == wpPrivate {
			level = max(level, 1)
			reasons = append(reasons, "was private in WordPress: imported as a draft. Publishing it shows it to everyone")
		}
		if it.Protected {
			level = max(level, 1)
			reasons = append(reasons, "had a password in WordPress: imported as a draft, without the password. Publishing it shows it to everyone")
		}
		if it.ShopRole != "" {
			level = max(level, 1)
			reasons = append(reasons, shopNote(it, archive))
		} else if it.Type == "product" && d.Detect.Shop != "" {
			level = max(level, 1) // no price or Add to cart: the Shop line says so once for all products
		}
		switch level {
		case 0:
			r.Fidelity.High++
		case 1:
			r.Fidelity.Medium++
		default:
			r.Fidelity.Low++
		}
		if level > 0 && len(reasons) > 0 {
			r.LowFidelity = append(r.LowFidelity, note(it, strings.Join(reasons, "; ")))
		}
	}
	if approximated > 0 {
		r.Warnings = append(r.Warnings, elementorExportAdvice(approximated))
	}
	r.Forms = forms
	sort.Strings(r.Forms)
	r.FormSources = formSources(d, detected)
	sort.Strings(r.PageBuilders)
	// A form plugin named on the Forms line is not listed twice.
	r.UnsupportedPlugins = slices.DeleteFunc(r.UnsupportedPlugins, func(p string) bool {
		return slices.Contains(r.Forms, p) || r.Shop != "" && p == d.Detect.Shop // the Shop line names it
	})
	sort.Strings(r.UnsupportedPlugins)
	if len(r.Languages) > 0 {
		var parts []string
		for _, k := range sortedKeys(r.Languages) {
			parts = append(parts, fmt.Sprintf("%s: %d items", k, r.Languages[k]))
		}
		r.Warnings = append(r.Warnings, fmt.Sprintf("languages found (%s): every language is imported and tagged, only the site language is public", strings.Join(parts, ", ")))
	} else if len(r.Multilingual) > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("multilingual plugin (%s): no item language was found, so every item is imported in the site language", strings.Join(r.Multilingual, ", ")))
	}
	if !r.PermalinkKept && d.Site.Permalink != "" {
		r.Warnings = append(r.Warnings, fmt.Sprintf("permalink structure %s cannot be a Hatamoto URL pattern: every post URL changes and gets a 301 redirect", d.Site.Permalink))
	}
	if r.PlainPermalinks {
		r.Warnings = append(r.Warnings, plainPermalinksWarning)
	}
	r.Warnings = append(r.Warnings, fileWarnings(d)...)
	if w := serverPathsWarning(d); w != "" {
		r.Warnings = append(r.Warnings, w)
	}
	total := r.Fidelity.High + r.Fidelity.Medium + r.Fidelity.Low
	if total > 0 {
		r.Fidelity.Percent = r.Fidelity.High * 100 / total
	}
	return r
}

// elementorFormWidgets names the form plugins whose Elementor widget an
// Elementor layout drops: the page then lost a form, not only a widget.
var elementorFormWidgets = map[string]string{"metform": "MetForm"}

// maxListedMissing is how many missing image ids a scan note names.
const maxListedMissing = 20

// listCapped joins the first max entries and counts the rest.
func listCapped(list []string, max int) string {
	if len(list) <= max {
		return strings.Join(list, ", ")
	}
	return strings.Join(list[:max], ", ") + " and " + strconv.Itoa(len(list)-max) + " more"
}

// wpbakeryReason is the note of an item whose only loss is WPBakery layout.
const wpbakeryReason = "WPBakery: layout not kept, content converted"

// deviceRowsReason is the note of an item with rows hidden on a device: they stay
// in the page and the hm-hide-* classes hide them on that device.
const deviceRowsReason = "rows shown on one device only (kept, hidden by device)"

// diviReason is the note of an item whose Divi layout is converted on builder pages.
const diviReason = "Divi: layout converted on builder pages, text kept"

// elementorExportAdvice is the scan warning for Elementor pages read over the
// site's address: the rendered page holds less of the layout than Elementor's
// own data, which only an export file carries.
func elementorExportAdvice(n int) string {
	pages := "1 Elementor page is"
	if n > 1 {
		pages = strconv.Itoa(n) + " Elementor pages are"
	}
	return pages + " read from how the site shows them, so their layout is approximated: section background pictures, colours and sizes can be lost. " +
		"For the layout as Elementor saved it, import an export file instead: in WordPress go to Tools > Export, choose All content, click Download Export File, " +
		`then choose "From an export file" on the first step here and pick that file`
}

// elementorReason is the note of an item whose Elementor layout was read.
func elementorReason(it Item, lr layoutResult) string {
	switch {
	case it.Type != "page":
		return "Elementor: text kept as clean HTML (no builder on this type)"
	case lr.Route == RouteJSON:
		return "Elementor: layout kept as a builder layout"
	}
	return "Elementor: layout rebuilt from the finished page, compare it with the old one"
}

// formReasons words the forms a body lost. When the run imported a form of
// the same plugin that no page holds, the page is told to place that form, so
// the owner does not build a second copy of it.
func formReasons(plugins []string, run *runForms) []string {
	var removed, unplaced []string
	for _, p := range plugins {
		if run == nil || len(run.unplaced[p]) == 0 {
			removed = append(removed, p)
			continue
		}
		for _, f := range run.unplaced[p] {
			unplaced = append(unplaced, fmt.Sprintf("%s form %q was imported, put [form slug=%q] here", p, f.Title, f.Slug))
		}
	}
	var out []string
	if len(removed) > 0 {
		out = append(out, "form removed: "+strings.Join(removed, ", ")+" (recreate it with Hatamoto forms)")
	}
	if len(unplaced) > 0 {
		out = append(out, "form not placed: "+strings.Join(unplaced, "; "))
	}
	return out
}

func note(it Item, reason string) ItemNote {
	return ItemNote{ID: it.ID, Type: it.Type, Title: it.Title, Link: it.Link, Reason: reason}
}

// Summary is the report as text for the CLI.
func (r *Report) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Source: %s (%s)\n", r.Site.URL, r.Site.Title)
	fmt.Fprintf(&b, "Content: %d posts, %d pages", r.Posts, r.Pages)
	for _, k := range sortedKeys(r.CustomTypes) {
		fmt.Fprintf(&b, ", %d %s", r.CustomTypes[k], k)
	}
	fmt.Fprintf(&b, "; %d drafts, %d private\n", r.Drafts, r.Private)
	fmt.Fprintf(&b, "Also: %d media files, %d terms, %d authors, %d menus, %d URLs in the old sitemap\n", r.Media, r.Terms, r.Authors, r.Menus, r.OldURLs)
	if r.ModeNote != "" {
		fmt.Fprintf(&b, "Target: %s\n", r.ModeNote)
	}
	if r.Permalink != "" {
		kept := "kept as " + r.PermalinkPattern
		if !r.PermalinkKept {
			kept = "not expressible: URLs change and redirect"
		}
		fmt.Fprintf(&b, "Permalinks: %s (%s)\n", r.Permalink, kept)
	}
	if r.PlainPermalinks {
		b.WriteString("Permalinks: plain (?p=12): old ?p=, ?page_id=, ?cat= and ?tag= addresses forward to the new pages and archives\n")
	}
	if r.TrailingSlash {
		b.WriteString("Trailing slash: on (WordPress permalinks end in /)\n")
	}
	list := func(label string, v []string) {
		if len(v) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", label, strings.Join(v, ", "))
		}
	}
	list("SEO plugin", nonEmpty(r.SEOPlugin))
	list("Page builders", r.PageBuilders)
	list("Forms", r.Forms)
	if r.FormsImported > 0 {
		fmt.Fprintf(&b, "Forms imported: %s replaced by the imported forms\n", plural(r.FormsImported, "form shortcode is", "form shortcodes are"))
	}
	list("Multilingual", r.Multilingual)
	if r.Redirection != "" {
		fmt.Fprintf(&b, "Redirection: %s\n", r.Redirection)
	}
	if r.Shop != "" {
		fmt.Fprintf(&b, "Shop: %s\n", r.Shop)
	}
	list("Unsupported plugins", r.UnsupportedPlugins)
	counts := func(label string, m map[string]int) {
		var parts []string
		for _, k := range sortedKeys(m) {
			parts = append(parts, fmt.Sprintf("[%s] x%d", k, m[k]))
		}
		list(label, parts)
	}
	counts("Shortcodes (converted)", r.ShortcodesConverted)
	counts("Shortcodes (removed)", r.Shortcodes)
	fmt.Fprintf(&b, "Embeds kept: %d\n", r.Embeds)
	if r.CustomCSS != "" {
		fmt.Fprintf(&b, "Custom CSS: %s\n", r.CustomCSS)
	}
	if r.ThemeColours != "" {
		fmt.Fprintf(&b, "Theme colours: %s\n", r.ThemeColours)
	}
	fmt.Fprintf(&b, "Expected fidelity: %d%% of items import without loss (%d high, %d medium, %d low)\n", r.Fidelity.Percent, r.Fidelity.High, r.Fidelity.Medium, r.Fidelity.Low)
	for _, n := range r.LowFidelity {
		fmt.Fprintf(&b, "  - %s %q: %s\n", n.Type, n.Title, n.Reason)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "Warning: %s\n", w)
	}
	return b.String()
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// FormSource is one form plugin of the source site with how its forms are read.
type FormSource struct {
	// Plugin is one of the Plugin constants.
	Plugin string `json:"plugin"`
	// Count is how many forms the plugin has.
	Count int `json:"count"`
	// Via is one of the Via constants.
	Via string `json:"via"`
	// Captcha counts the forms that had a captcha: the import switches their
	// spam check on, and it needs the site's captcha keys.
	Captcha int `json:"captcha,omitzero"`
}

// formSources lists the form plugins of the source with how each is read. A
// plugin counts as found when its forms are in the Dump, when the site names it
// (detected holds the plugin names) or when a body refers to one of its forms.
// The count is the forms in the Dump, else the distinct forms bodies refer to.
// Without forms in the Dump the plugin needs its export file.
func formSources(d *Dump, detected map[string]bool) []FormSource {
	inDump := map[string]int{}
	via := map[string]string{}
	captcha := map[string]int{}
	add := func(sf SourceForm) {
		inDump[sf.Plugin]++
		if via[sf.Plugin] == "" || sf.Via == ViaREST {
			via[sf.Plugin] = sf.Via
		}
		if sf.Mapped.Settings.EnableCaptcha {
			captcha[sf.Plugin]++
		}
	}
	for _, f := range d.CF7 {
		add(cf7SourceForm(f, ViaWXR))
	}
	for _, sf := range d.Forms {
		add(sf)
	}
	refs := map[string]map[string]bool{}
	for _, it := range d.Items {
		if it.Status == wpTrash || it.Status == "auto-draft" {
			continue
		}
		for _, ref := range scanFormRefs(it.Content) {
			if refs[ref.Plugin] == nil {
				refs[ref.Plugin] = map[string]bool{}
			}
			refs[ref.Plugin][ref.ID] = true
		}
	}
	var out []FormSource
	for _, plugin := range []string{PluginCF7, PluginGF, PluginWPForms, PluginNinja} {
		name := pluginName(plugin)
		if inDump[plugin] == 0 && len(refs[plugin]) == 0 && !detected[name] && !slices.Contains(d.FormNeedsExport, plugin) {
			continue
		}
		fs := FormSource{Plugin: plugin, Count: inDump[plugin], Via: via[plugin], Captcha: captcha[plugin]}
		if fs.Count == 0 {
			fs.Count, fs.Via = len(refs[plugin]), ViaExport
		}
		out = append(out, fs)
	}
	return out
}

// plainPermalinksWarning is the scan line for a site on plain permalinks.
const plainPermalinksWarning = "plain permalinks (?p=12): pages, posts, categories and tags get this site's addresses, and their old ?p=, ?page_id=, ?cat= and ?tag= addresses answer with a 301 to the new page or archive; other query addresses (?m=, ?author=) show the home page, and the URL audit lists every old address that does not reach its page"

// plainPermalinks reports whether the published posts and pages are linked by
// WordPress's plain addresses (?p=12, ?page_id=7) rather than by a path.
func plainPermalinks(items []Item) bool {
	plain, other := 0, 0
	for _, it := range items {
		if it.Status != wpPublish || it.Link == "" || (it.Type != "post" && it.Type != "page") {
			continue
		}
		if wpQueryAddress(it.Link) {
			plain++
		} else if p := normPath(pathOf(it.Link)); p != "/" {
			other++
		}
	}
	return plain > 0 && plain >= other
}
