// Package wpimport imports a WordPress site into Hatamoto from its REST API or
// a WXR export: scan report, runner (settings, terms, authors, media, pages,
// posts, custom post types, menus, redirects, link rewrite) and URL audit.
// See docs/IMPORT-WORDPRESS.md.
package wpimport

import (
	"time"

	"hatamoto.dev/core/internal/taxonomy"
)

// SourceName is the import source label stored in runs, the id map and entity metadata.
const SourceName = "wordpress"

// Item statuses as WordPress names them.
const (
	wpPublish = "publish"
	wpFuture  = "future"
	wpDraft   = "draft"
	wpPending = "pending"
	wpPrivate = "private"
	wpTrash   = "trash"
)

// Dump is everything read from the source, in one neutral shape. Both sources
// (REST and WXR) fill it; the scan report and the runner only read it.
type Dump struct {
	Site    Site
	Authors []Author
	Terms   []Term
	Media   []Media
	Items   []Item
	Menus   []Menu
	// OldURLs are the public URLs the old site lists in its sitemap (REST), or
	// the links of its published items (WXR); the audit checks each.
	OldURLs []string
	// LeftOutURLs maps the old paths (normPath) of records the import leaves
	// out on purpose to what they are ("MetForm form"): a form plugin's own
	// post type listed in the old sitemap. The audit reports them apart.
	LeftOutURLs map[string]string `json:"-"`
	// Detect holds what the scan found out about plugins and builders.
	Detect Detection
	// RawBodies is true when item bodies are as typed (WXR): block comments,
	// unexpanded shortcodes, paragraphs not yet wrapped.
	RawBodies bool
	// CustomCSS is the newest published custom_css item of the old site
	// (Additional CSS in the WordPress Customizer); "" when none was read.
	CustomCSS string
	// CustomCSSNote says why none was read, when the source cannot tell.
	CustomCSSNote string
	// Palette holds the colours of the old theme's palette, which its block
	// classes name (readPalette); PaletteRead is true once the source was asked.
	Palette     *Palette `json:"palette,omitempty"`
	PaletteRead bool     `json:"palette_read,omitempty"`
	// DiviParts holds the published headers and footers of Divi's Theme Builder
	// (an export file only: the REST API does not list them).
	DiviParts []Item `json:"divi_parts,omitempty"`
	// WooPages are the WooCommerce cart, checkout and account pages, left out of
	// Items by default (Selection.WooPages brings them back).
	WooPages []Item `json:"woo_pages,omitempty"`
	// CommentsDropped counts comments on items the import skips.
	CommentsDropped int
	// ACF holds the Advanced Custom Fields groups: read from the export's
	// definitions, or inferred from meta values when it has none.
	ACF []ACFGroup `json:"acf,omitempty"`
	// CF7 holds the Contact Form 7 forms of the export.
	CF7 []CF7Form `json:"cf7,omitempty"`
	// Design is the raw design data of the active theme; nil when the source
	// could not read it (no application password, WXR).
	Design *DesignInput
	// Forms holds the forms of Gravity Forms, WPForms and Ninja Forms, and
	// the Contact Form 7 forms read over REST. Entries are never kept here.
	Forms []SourceForm `json:"forms,omitempty"`
	// FormNeedsExport lists the plugins whose forms need an export file
	// because the REST API refused the credentials.
	FormNeedsExport []string `json:"form_needs_export,omitempty"`
	// SiteRedirects holds the Redirection plugin's rules read over REST with
	// the application password; nil when none were read. A redirects file
	// given to the run replaces them.
	SiteRedirects *RedirectsFile `json:"site_redirects,omitempty"`
	// HiddenTypeURLs maps the old addresses of post types the REST API does
	// not show (their entries are in the sitemap only) to the type, so the
	// URL audit can say why they answer 404.
	HiddenTypeURLs map[string]string `json:"-"`
	// offTypes are the types leaveOutByDefault found items of.
	offTypes []string
	// NoAppPassword is true when the site was read over REST without an
	// application password: menus, drafts, private posts and settings are not
	// readable then, and the scan says so before the import.
	NoAppPassword bool `json:"no_app_password,omitempty"`
	// Warnings are non-fatal problems met while reading.
	Warnings []string
}

// Site is the site-level data.
type Site struct {
	URL         string // home URL, no trailing slash
	Title       string
	Tagline     string
	Language    string // BCP 47-ish ("en-US"); empty when unknown
	Timezone    string
	ShowOnFront string // "posts" or "page"
	FrontPageID int
	PostsPageID int
	// HomePath is the path of the WordPress site address ("/wp" for a site that
	// lives at https://example.com/wp), "" at the root. Its permalinks, posts page
	// and custom type addresses all start with it.
	HomePath string
	// Permalink is the WordPress structure, for example "/%year%/%monthnum%/%postname%/",
	// inferred from the links of posts ("" when unknown).
	Permalink string
	// NetworkURL is the address of the multisite network a WXR export comes
	// from (wp:base_site_url) when it is not the exported site's own (URL).
	NetworkURL string
	// KeyURL, when set, is the address the import keys and id map of this site
	// use instead of URL: a subsite imported before its own address was read
	// was keyed by its network's address, and keeps that key so a re-import
	// updates what the earlier one created (AdoptLegacyKey).
	KeyURL string
}

// Key is the address the import keys and the id map of the site are scoped by.
func (s Site) Key() string {
	if s.KeyURL != "" {
		return s.KeyURL
	}
	return s.URL
}

// Author is a WordPress user shown as a byline.
type Author struct {
	Key       string // login or slug: what items refer to
	Name      string
	Slug      string
	Bio       string
	Link      string // old author archive URL
	AvatarURL string // only set for avatars hosted on the site itself
}

// Term is a category, tag or custom taxonomy term.
type Term struct {
	Taxonomy    string // "category", "post_tag" or custom
	Slug        string
	Name        string
	Description string
	ParentSlug  string
	Link        string
	ID          string // WordPress term id, "" when the source does not say
	// SEO holds the values the owner gave the term's page, nil when there are none.
	SEO *taxonomy.TermSEO
}

// Media is an attachment of the media library.
type Media struct {
	ID      string
	URL     string
	Sizes   []string // URLs of generated sizes, mapped to the same media
	Mime    string
	Title   string
	Alt     string
	Caption string
	Date    time.Time
	// Parent and MenuOrder are the post the file is attached to and its place
	// among that post's files: a [gallery] without ids shows those (export file only).
	Parent    string
	MenuOrder int
	// Link is the attachment page of the file (http://old/gallery-chain/), where
	// a classic gallery links each image by default.
	Link string
}

// TermRef points at a term of an item.
type TermRef struct{ Taxonomy, Slug string }

// Item is a post, page or custom post type entry.
type Item struct {
	ID       string
	Type     string // post, page or a custom post type slug
	Status   string // WordPress status
	Slug     string
	Title    string
	Content  string // HTML as the reader sees it (REST) or raw (WXR)
	Raw      string // raw content with block comments and shortcodes, when known
	Excerpt  string
	Link     string   // old public URL
	OldSlugs []string // slugs it had before, which WordPress still forwards (export file)
	Date     time.Time
	Modified time.Time
	ParentID string
	// MenuOrder is the page order WordPress sorts page lists by.
	MenuOrder int
	// AuthorKey refers to Author.Key.
	AuthorKey string
	// FeaturedMedia is a Media.ID.
	FeaturedMedia string
	Terms         []TermRef
	Protected     bool // password protected
	// ShopRole is the WooCommerce page this item is: shop, cart, checkout,
	// myaccount or order_tracking (see shop.go); "" for any other item.
	ShopRole string
	// Sticky is a post WordPress pinned to the top of the blog.
	Sticky   bool
	Lang     string // language tag as the source gave it (WPML or Polylang); empty when it gave none
	SEO      SEO
	Meta     map[string]string
	Comments []Comment
	// CommentsClosed is true when WordPress takes no new comments on the item.
	CommentsClosed bool
	// Event holds the date, place and cost of an event of The Events Calendar.
	Event *EventInfo `json:",omitempty"`
	// ElementorCSS is the page's own Elementor stylesheet (REST source), which
	// holds the flex direction and alignment the rendered markup leaves out.
	ElementorCSS string `json:"-"`
	// AdminNotices names the plugins whose message for administrators was cut
	// from Content.
	AdminNotices []string `json:"-"`
}

// Comment is a WordPress comment. There is no author URL field on purpose:
// comment_author_url is dropped while parsing and never kept.
type Comment struct {
	ID, ParentID string // "" or "0" parent = top level
	AuthorName   string
	AuthorEmail  string `json:"-"` // raw, in memory only; hashed and sealed by comment.Importer
	IP           string `json:"-"` // raw, in memory only; hashed by comment.Importer (Keys.HashIP)
	Date         time.Time
	Content      string // comment HTML as WordPress stored it
	Approved     string // 1, 0, spam, trash, post-trashed, ...
	Type         string // "", comment, pingback, trackback, ...
	HadURL       bool   // comment_author_url was non-empty (counted, value dropped)
}

// SEO is the search metadata the SEO plugin held for an item.
type SEO struct {
	Title       string
	Description string
	Canonical   string
	OGImage     string
	// OGTitle and OGDescription are the social (Open Graph) title and
	// description the owner set apart from the SEO ones; "" when none was set
	// or the source cannot tell a custom value from the plugin's default.
	OGTitle       string
	OGDescription string
	NoIndex       bool
	NoFollow      bool // the page asks search engines not to follow its links
	TitleExact    bool // the title is the whole <title>: it carried no site-name token
	// TitleRendered: Title is the <title> the old site printed (REST), not
	// the value the owner typed, so it may be the plugin's default.
	TitleRendered bool
	Source        string // yoast, rankmath, seopress, aioseo, tsf, html

	// XTitle, XDescription and XImage are what the owner set for X (Twitter)
	// apart from the social ones; "" where X shows those. Hatamoto has one
	// set for every network, so the report names the items that had them.
	XTitle, XDescription, XImage string
}

// Menu is a navigation menu.
type Menu struct {
	ID   string
	Name string
	Slug string
	// Locations are the WordPress theme locations the menu holds (REST source),
	// in API order.
	Locations []string
	Items     []MenuItem
	// Block is true for the menu of a block theme: a wp_navigation post, or
	// the links typed into the Navigation block of its header.
	Block bool
	// Shown is the location the old site shows this menu in when the reader
	// could tell (menu.LocationHeader for the navigation of a block theme's
	// header); "" otherwise.
	Shown string
	// NotShown says why the old site does not show this menu; such a menu is
	// imported without a location.
	NotShown string
	// LeftOut names the blocks of a navigation that are not links (search
	// box, social icons) and were left out.
	LeftOut []string
	// Modified is the last change to the menu, when the source says.
	Modified time.Time
	// onlyPages is true for a navigation that is a lone Page List block.
	onlyPages bool
}

// MenuItem is one entry of a menu.
type MenuItem struct {
	ID       string
	ParentID string
	Title    string
	URL      string
	Type     string // post_type, taxonomy or custom
	Object   string // page, post, category, ...
	ObjectID string // item id, or "taxonomy:slug" for terms
	NewTab   bool
	Order    int
	// Layout is the mega-menu layout kind of an item that is structure, not a
	// link (a QuadMenu "column" or "widget"); "" for a normal item.
	Layout string
	// Mega is the mega-menu plugin whose layout the item belongs to ("Max Mega
	// Menu", "UberMenu", "QuadMenu"); "" for none.
	Mega string
	// MegaUnread is the plugin whose item settings the import did not
	// recognise; the item imports as a plain link and the report says so.
	MegaUnread string
}

// Detection is what the scan found about the old site's plugins.
type Detection struct {
	SEOPlugin    string
	PageBuilders []string
	Forms        []string
	Multilingual []string
	DefaultLang  string
	OtherPlugins []string // REST namespaces or plugin markers nothing maps
	Shortcodes   map[string]int
	Namespaces   []string
	CustomTypes  []CustomType
	// NoPageTypes are the custom types WordPress has no public page for.
	NoPageTypes   []string
	PermalinkNote string
	// Shop names the shop plugin of the site ("WooCommerce"); "" for none.
	Shop string
}

// CustomType is a public custom post type of the source.
type CustomType struct {
	Slug         string
	Name         string
	RESTBase     string
	Hierarchical bool
	HasArchive   bool
	// ArchiveSlug is a REST has_archive given as a string: the archive's own slug.
	ArchiveSlug string
	// ArchiveGuess marks a type read from an export file, which does not say
	// whether WordPress had an archive: customSchema guesses from item links.
	ArchiveGuess bool
}
