package render

import (
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/seo"
)

// ArchiveGroupView is one group page of an archive (archive_groups): the
// entries whose numeric Attribute lies in [Min, Max).
type ArchiveGroupView struct {
	N          int64
	Label, URL string
	Count      int
	Newest     time.Time
	Min, Max   float64
	Attribute  string
}

// ArchiveView is the data of an archive with archive_limit and/or
// archive_groups set. Limit is the entry cap of the archive page itself (0 on a
// group page: the layout lists up to MaxQueryLimit). Path is the archive's own
// URL, Group the group page being rendered (nil on the archive page), Groups
// every non-empty group, newest first. Neither carries pagination.
type ArchiveView struct {
	Limit  int
	Path   string
	Group  *ArchiveGroupView
	Groups []ArchiveGroupView
}

// EntryAccessView tells the engine how to render a gated entry's body.
type EntryAccessView struct {
	// Gated is set when the entry is not public.
	Gated bool
	// Granted allows the full body (set by the server after a provider check).
	Granted bool
	// GateType is the section type of the access provider's gate, "<provider>_gate"
	// ("" when no provider is configured).
	GateType string
	// GateContent is the content the gate section renders (entry id, level, tiers).
	GateContent map[string]any
}

// PageView is everything a layout needs to render one page. The server builds
// it from stored entities; the render package never touches the database.
type PageView struct {
	// Ctx is the request context, used only so render failures are logged with
	// it (the smoke check attributes errors by it). Nil means no request.
	Ctx context.Context
	// Kind selects the template hierarchy (see layoutCandidates). Empty means
	// KindSingle for an entity page (EntityID set) and KindPage otherwise.
	Kind string
	// Entity is the entity behind a single or home view; nil elsewhere.
	Entity *EntityView
	// Items and Pagination are set on archive, taxonomy, author and search views.
	Items      []RelatedItem
	Pagination *Pagination
	// Archive is the capped / grouped archive data; the zero value is an
	// ordinary paginated archive.
	Archive ArchiveView
	// Term is set on taxonomy views, Author on author views, Query on search views.
	Term   *TermView
	Author *AuthorView
	Query  string
	// StringOverrides are the owner's theme string overrides for this request,
	// already chained by the server (locale, then default locale). The engine
	// merges them over the theme's declared defaults; undeclared keys are ignored.
	StringOverrides map[string]string `json:"-"`
	// Localizer resolves public core strings for this request's locale (the
	// "tr" func). The zero value prints the English catalog text.
	Localizer i18n.Localizer `json:"-"`
	// EntryAccess is set by the server for an entry with an access requirement;
	// nil leaves the body untouched.
	EntryAccess *EntryAccessView
	// Access is set on a site access notice (RenderAccess).
	Access *AccessView
	// AgeGate is set when RenderAgeGate is called.
	AgeGate *AgeGateView
	// SearchType is the schema slug a search is limited to ("" for the whole site).
	SearchType string
	// Dynamic marks a view built from per-request data (taxonomy, author,
	// search) that no entity event invalidates: the server never caches it.
	Dynamic bool
	Site    SiteView
	Page    PageMeta
	// Locale is the locale tag of the page being rendered ("" on a one-locale
	// site).
	Locale string
	// Segment is the stored URL segment of Locale ("" when unprefixed or on a
	// one-locale site).
	Segment string
	// DefaultLocale marks Locale as the site's default locale ("" Locale, a
	// one-locale site, counts as the default too; see TaglineFallback).
	DefaultLocale bool
	// LocaleName is the display name of Locale ("" on a one-locale site and on
	// shared pages).
	LocaleName string
	// KeepLocale is the site setting that gives url-kind section fields the
	// locale segment at render time.
	KeepLocale bool `json:"-"`
	// LocaleSegments lists every URL segment of the locale set, hidden locales
	// included, so a link that already carries one is not prefixed again.
	LocaleSegments []string `json:"-"`
	// LocaleShared reports whether a site-relative path is shared by every
	// locale and so never takes a prefix. The server injects it; nil means
	// nothing is shared.
	LocaleShared func(path string) bool `json:"-"`
	// Alternates lists the page in every configured locale, in settings order.
	// It is nil on a one-locale site. XDefaultHref is the absolute URL for the
	// hreflang x-default entry ("" for none).
	Alternates   []Alternate
	XDefaultHref string
	// Shared is set on a multi-locale site for a page that belongs to no locale
	// (a shared entity, or a route without a locale scope). The Organization
	// prints no locale-only detail there.
	Shared bool
	// Business is the resolved local business of the page's locale, printed as
	// a LocalBusiness node in the site graph. Nil on shared pages, on one-locale
	// sites and for locales without an office of their own.
	Business *BusinessView
	// Contact is the phone and email of the page's locale business profile,
	// the default of contact links. Empty when the profile has none.
	Contact ContactView
	// GeoRegion is the region of the page's locale, printed as a geo.region
	// meta tag. It is set whether or not the locale has an office, and empty
	// on shared pages and one-locale sites.
	GeoRegion string
	// Locales summarises every public locale for the Organization node. It is
	// nil on a one-locale site; shared pages carry it too, and the renderer
	// decides what a shared page prints.
	Locales []LocaleSummary
	// SEO holds the site-wide title and description templates. Nil keeps the
	// built-in "<title> | <site>" head.
	SEO      *seo.Settings
	Sections []Section
	// Doc is a page_doc v2 tree. When set it replaces Sections: v1-shaped nodes
	// render through the theme section partial, the rest natively.
	Doc *builder.Doc
	// strs is StringOverrides laid over the theme defaults, resolved once per
	// render and shared (read-only) by the page and its component nodes.
	strs map[string]string
	// anchors are the element anchors the current render has written.
	anchors *anchorSet
	// formIsland is set when a contact_form component with field logic was
	// rendered anywhere (nested, in a part), so the page loads the form island.
	formIsland bool
	BaseURL    string
	Path       string
	// TrailingSlash is the site's URL form; the server sets it. False keeps
	// every path as given.
	TrailingSlash bool
	// PathFallback is true when the page came from a plugin's page_path_fallback:
	// the base page's template rendering a path under its prefix that has no page
	// of its own. Path is the requested path.
	PathFallback bool
	Breadcrumb   []Crumb
	// HomeCrumbDefault says the first crumb of Breadcrumb has no label of the
	// owner's (no saved home label, no locale name). The renderer then names
	// it with the theme string breadcrumb_home of the page's locale, in the
	// visible trail and in the BreadcrumbList JSON-LD alike.
	HomeCrumbDefault bool `json:"-"`
	// NoBreadcrumbLD leaves the BreadcrumbList JSON-LD out of the head; the
	// visible trail (Breadcrumb) is unaffected.
	NoBreadcrumbLD bool
	// JSONLD holds backend-built JSON-LD documents, emitted verbatim (escaped).
	JSONLD []jsontext.Value
	// AICrawlerComment is an optional HTML comment body for AI crawlers.
	AICrawlerComment string
	EntityID         string
	SchemaSlug       string
	// ChosenHome marks the home view of the page chosen as the homepage in
	// Settings > General (a WordPress import of a site with a static front
	// page sets it too). The server sets it; RenderPage then shows that page
	// at "/" even when the theme's home layout lists posts instead.
	ChosenHome bool
	// Attrs is a read-only copy of the entity's attributes (page_sections
	// omitted; it is in Sections). Numbers are float64. Entity pages only. Treat strings as
	// plain text: html/template escapes them; use sanitisedHTML for rich text.
	Attrs map[string]any
	// EntityLinks maps the data-entity-id of internal links in the page content to
	// the target's current public path. RewriteEntityLinks applies it at render so
	// links survive slug changes; ids missing from the map keep their stored href.
	EntityLinks map[string]string
	// PageNum is the request's ?page= (1..MaxQueryPage, 0 reads as 1); the
	// pageNum func reads it on every view.
	PageNum int
	// Params is the request's query string without tracking params; the
	// queryParam func reads it on every view.
	Params url.Values
	// Related lists up to limit (clamped to 1..12) other published entities of
	// the page's schema, newest first, excluding the page itself. Lazy: the
	// query only runs when a layout calls it ({{range call .Related 3}}). Never
	// nil in a layout (a no-op returning nil on archive, 404, error and
	// unsaved-preview views, and when nothing is found).
	Related func(limit int) []RelatedItem
	// Series returns the editorial series the entity belongs to
	// (attributes.series_slug): its published and scheduled parts in part
	// order, or nil when the entity has no series or it has no parts. Lazy and memoised per
	// render ({{with call .Series}}...{{end}}). Never nil in a layout.
	Series func() *SeriesView
	// PostsByAuthor lists a page of the published posts written by this
	// team-member entity, newest first. limit is clamped to 1..50 and page to
	// >= 1 (pass .PageNum). Lazy and memoised per (limit, page). Never nil in a
	// layout: a zero PostsPage on any other entity.
	PostsByAuthor func(limit, page int) PostsPage
	// CommentConfirm is set only for the comment confirmation page.
	CommentConfirm *CommentConfirmView
	// CommentSignIn is set only for the comment sign-in page.
	CommentSignIn *CommentSignInView
	// Comments is the public thread; nil when comments are off, hidden or in
	// preview, and themes then render nothing. CommentForm is nil when closed.
	Comments     *CommentThread
	CommentCount int  // approved comments on this entity
	CommentsOpen bool // the form is shown
	CommentForm  *CommentForm
	// Uncacheable, when non-nil, is set during rendering if a lazy data source
	// (Related) failed, so the caller serves the page but does not cache it.
	Uncacheable *bool
	// PagedLoop and LoopOutOfRange, when non-nil, are set during rendering when
	// the page has a paged builder loop and when the requested ?page= is past
	// its last page. The server caches ?page=N only for the former and answers
	// 404 for the latter.
	PagedLoop, LoopOutOfRange *bool
	// PublishedAt and UpdatedAt are zero when unknown.
	PublishedAt time.Time
	UpdatedAt   time.Time
	// Forms is keyed by form slug, filled for each contact_form section.
	Forms map[string]FormView
	// MaxCacheAge, when > 0, caps how long the rendered page may be cached,
	// whatever the configured page cache TTL.
	MaxCacheAge time.Duration
	// Preview marks an unsaved-draft render (noindex, data-hm-preview).
	Preview bool
	// PreviewSite marks a shared preview site; tracking and consent are omitted.
	PreviewSite bool
	// Changes marks the new and changed parts of a changeset preview. Only the
	// changeset preview sets it; nil renders exactly as before.
	Changes *PageChanges
	// DraftBanner adds the "this draft is not published" banner of a preview
	// (with Preview). It marks no changes.
	DraftBanner bool
	// BannerUnsaved switches the DraftBanner text to the one for unsaved edits
	// of a published page (the builder's Preview). Only with DraftBanner.
	BannerUnsaved bool
	// NoFrames marks a document served in a CSP sandbox without
	// allow-same-origin (editor preview, pages with community scripts): its
	// opaque origin cannot frame a same-site PDF, so the pdf widget renders its
	// link only.
	NoFrames bool
	// Canvas marks an admin canvas render: html-kind bodies carry data-hm-text
	// editor markers (see canvas_text.go).
	Canvas bool
	// NoParts turns the theme parts off for this render: the canvas of a part
	// itself, so the assigned part is not drawn twice.
	NoParts bool
	// Submitted is set after a no-JS form post redirect (?submitted=1).
	Submitted bool
	// FormError is set after a failed no-JS form post redirect (?form_error=1).
	FormError bool

	// scope is the loop item being rendered (bindings "loop.item.*"); nil
	// outside a loop. Render is single-goroutine per request.
	scope *bindScope
	// loopPaged is the first paged loop of this render (see widget_loop.go).
	loopPaged *loopPaged
	// loops counts the loops started in this render, parts and refs included.
	loops int
	// ext is the external (plugin) data of this render; nil until a source is asked for.
	ext *extState
	// factRoot is the view whose facts state this render shares: set before any
	// copy of the view, so copies reach the root. factSrc and factLog are the
	// fact resolver and logger of the engine; facts is the lazily allocated state.
	factRoot *PageView
	factSrc  FactResolver
	factLog  *slog.Logger
	facts    *factState
}

// Loops and SetLoops read and restore the render's loop counter. The canvas
// renders a nested loop a second time and must count it where the first pass did.
func (v *PageView) Loops() int     { return v.loops }
func (v *PageView) SetLoops(n int) { v.loops = n }

// FactResolver is an optional DataSource extension: FactEntries returns the
// attributes of the published entries ids name, each resolved to its
// translation in locale, else the default locale; ids that resolve to nothing
// are absent. ok is false when the lookup failed.
type FactResolver interface {
	FactEntries(ids []string, locale string) (attrs map[string]map[string]any, ok bool)
}

// RelatedItem is the whitelisted view of a listed entity (recent, related,
// query and archive/taxonomy/author/search items).
type RelatedItem struct {
	// ID is the entity id (uuid text); empty on scheduled items.
	ID                                   string
	Title, URL, Excerpt, Image, Category string
	// Name is the entity's own name (Title is attributes.title, else Name).
	Name string
	// Schema is the slug of the entity's schema.
	Schema      string
	PublishedAt time.Time
	// UpdatedAt is zero for scheduled items.
	UpdatedAt time.Time
	// Author and AuthorURL are empty when the entity has no named author.
	Author, AuthorURL string
	// WordCount is the number of words of the entity's attributes.content and
	// ReadingTime the minutes to read it, both as the readingTime func counts
	// (0 when there is no content).
	WordCount, ReadingTime int
	// Attrs is a read-only copy of the entity's attributes without
	// page_sections and content (the body would make every card heavy). Numbers
	// are float64; strings are plain text that html/template escapes.
	Attrs map[string]any
}

// SeriesView is an editorial series, as GET /api/v1/public/series/{slug} served
// it. Scheduled parts are listed (Published false, empty URL) so an index can
// show what is coming; only published parts carry a URL, so a link can never
// point at a post that is not live.
type SeriesView struct {
	Slug, Name string
	// Total is the number of numbered parts (the index page is not one).
	Total    int
	IndexURL string
	// Parts is ordered by Part; the index page has Part 0 and Index true.
	// IndexURL is empty until the index page is published.
	Parts []SeriesPartView
}

// SeriesPartView is one published post in a series.
type SeriesPartView struct {
	Title, URL  string
	Part        int
	Index       bool
	Published   bool
	PublishDate time.Time
}

// PostsPage is one page of PostsByAuthor.
type PostsPage struct {
	Items []RelatedItem
	// Total counts every matching post; Page is the page served; Pages is the
	// page count (at least 1).
	Total, Page, Pages int
}

// Template kinds. A view's Kind picks the layout (see layoutCandidates).
const (
	KindPage     = "page"
	KindSingle   = "single"
	KindHome     = "home"
	KindArchive  = "archive"
	KindTaxonomy = "taxonomy"
	KindAuthor   = "author"
	KindSearch   = "search"
	// KindNotFound is set by RenderNotFound so the head uses the 404 title template.
	KindNotFound = "notfound"
)

// EntityView is the whitelisted view of the entity a page shows.
type EntityView struct {
	ID, Title, Slug, URL, Schema string
	// Excerpt and Image are the first of the common attribute spellings.
	Excerpt, Image string
	// Attributes is a read-only copy of the stored attributes (page_sections omitted).
	Attributes  map[string]any
	Terms       []TermView
	Author      *AuthorView
	PublishedAt time.Time
	UpdatedAt   time.Time
}

// Categories are the entity's terms of kind "category".
func (e *EntityView) Categories() []TermView { return e.termsOfKind("category") }

// Tags are the entity's terms of kind "tag".
func (e *EntityView) Tags() []TermView { return e.termsOfKind("tag") }

func (e *EntityView) termsOfKind(kind string) []TermView {
	var out []TermView
	for _, t := range e.Terms {
		if t.Kind == kind {
			out = append(out, t)
		}
	}
	return out
}

// TermView is a taxonomy term (kind "category", "tag" or a custom kind). Count
// is 0 unless a listing fills it. Parent is the slug of the parent term ("" for
// a root) and Description its optional text; URL is the term's archive path,
// which for a nested term runs through its ancestors' slugs.
type TermView struct {
	Kind, Slug, Name, URL string
	Count                 int
	Description, Parent   string
}

// AuthorView is a public author: name, avatar and archive URL only (never an
// email address).
type AuthorView struct {
	Name, Slug, URL, Avatar string
	// Bio is the author's short biography ("" when none).
	Bio string
	// JobTitle is the person's role ("" when none).
	JobTitle string
	// IsOrg is true for a byline that credits the site organisation: Name is
	// the site name and there is no URL.
	IsOrg bool
	// SameAs are the person's public profile links (website, LinkedIn, ...).
	SameAs []string
	// Links are the same links with a visible label ("LinkedIn", "X", ...).
	Links []AuthorLink
}

// AuthorLink is a profile link and the name shown for it.
type AuthorLink struct{ Label, URL string }

// Pagination describes one page of a listing. URLs are root-relative and keep
// the other query parameters (?page=N, page 1 has no parameter).
type Pagination struct {
	Page, PerPage, Total, TotalPages int
	HasPrev, HasNext                 bool
	PrevURL, NextURL                 string
	// Path and Query (the other, already encoded parameters) build page URLs.
	Path  string
	Query string
}

// DataSource feeds the recent, terms, menu and srcset template funcs. It
// takes no context: the implementation owns its timeouts and is fail-open
// (an error yields no items). A nil DataSource yields no data.
type DataSource interface {
	Recent(schema string, limit int) []RelatedItem
	// Terms lists the terms of a kind, most used first, or in the owner's manual
	// order when manual is set.
	Terms(kind string, limit int, manual bool) []TermView
	Menu(location string) []NavItem
	// ImageVariants returns the resized copies of a local media URL, widest last.
	ImageVariants(url string) []ImageVariant
	// Query lists published entities matching q (see QuerySpec); the spec the
	// funcs pass is already clamped.
	Query(q QuerySpec) QueryResult
	// AttrValues lists the distinct non-empty string values of an attribute of
	// a schema's published entities, sorted by value.
	AttrValues(schema, attr string, limit int) []AttrCount
}

// VariantPrefetcher is an optional DataSource extension: PrefetchVariants
// loads the image variants of urls in one lookup, so the ImageVariants calls
// that follow are served from the cache. Fail-open, no result.
type VariantPrefetcher interface {
	PrefetchVariants(urls []string)
}

// ImageSizer is an optional DataSource extension: ImageSize returns the
// intrinsic pixel size of a local media URL, which an image writes as its
// width and height attributes so the browser reserves the space (no layout
// shift). ok is false for unknown, external or size-less files; the image then
// has no size attributes.
type ImageSizer interface {
	ImageSize(url string) (w, h int, ok bool)
}

// FileSizer is an optional DataSource extension: FileSize returns the stored
// size in bytes of a local media URL, which the pdf widget prints in its
// default link text. ok is false for unknown or size-less files; the link
// then has no size.
type FileSizer interface {
	FileSize(url string) (n int64, ok bool)
}

// RefResolver is an optional DataSource extension: Refs returns the published
// entries the values name (an entry id, else a slug), in the order given, each
// at most once; values that name nothing visible are skipped. Fail-open.
type RefResolver interface {
	Refs(values []string) []RelatedItem
}

// Limits of the query func.
const (
	// DefaultQueryLimit is the page size when a query gives none.
	DefaultQueryLimit = 12
	// MaxQueryLimit caps a query's limit.
	MaxQueryLimit = 100
	// MaxQueryPage caps a query's page (and PageNum).
	MaxQueryPage = 1000
)

// QuerySpec is what the query func asks of a DataSource. Every field but
// Schema is optional ("" = no filter).
type QuerySpec struct {
	// Schema is the schema slug (aliases are included by the implementation).
	Schema string
	// Attr and Eq filter on attributes[Attr] == Eq; Attr alone requires the
	// attribute to exist (an array attribute matches when it contains Eq).
	// EqSet says Eq was given (an empty Eq then matches the empty string, not
	// "exists").
	Attr, Eq string
	EqSet    bool
	// RangeAttr with RangeMin (inclusive) and/or RangeMax (exclusive) keeps
	// entities whose numeric attribute RangeAttr lies in that range.
	RangeAttr          string
	RangeMin, RangeMax *float64
	// IncludeScheduled adds scheduled entities (their date, no URL).
	IncludeScheduled bool
	// Author is an author slug, Term a "<kind>:<slug>" taxonomy term. A slug
	// that names nothing gives no items.
	Author, Term string
	// Order is "-published_at" (default), "published_at", "name", "-name",
	// "manual" (the owner's manual order, ties by creation date), "-manual",
	// "attr:<key>" or "-attr:<key>", or "popular_7", "popular_30", "popular_90"
	// (most pageviews over that many days, the newest filling the gap).
	Order string
	// Limit is 1..MaxQueryLimit and Page 1..MaxQueryPage.
	Limit, Page int
	// Offset skips this many items before the first page (0..1000).
	Offset int
	// ExcludeID is the uuid (text) of an entity to leave out; an invalid
	// value is ignored.
	ExcludeID string
	// Filters are a loop's attribute filters, ANDed (at most 3). "today" in
	// the date operators is for the DataSource to resolve, in the site zone.
	Filters []AttrFilter
}

// AttrFilter is one loop filter on a top-level attribute. Op is a loop filter
// operator: eq, ne, lt, lte, gt, gte, from_today, before_today or next_days
// (today through today plus Days, inclusive). The value is Num when IsNum,
// else Text; the date operators take none.
type AttrFilter struct {
	Attr, Op string
	Text     string
	Num      float64
	IsNum    bool
	Days     int
}

// QueryResult is one page of a query. Pages is at least 1; Page is clamped to
// Pages. Items is empty (never an error) when nothing matches or a lookup
// failed.
type QueryResult struct {
	Items                     []RelatedItem
	Total, Page, Pages, Limit int
	// ExpiresIn, when > 0, is how long the result stays right: a filter
	// relative to today changes it at the next midnight. The loop caps the
	// page's cache age by it.
	ExpiresIn time.Duration
}

// AttrCount is a distinct attribute value and the number of published
// entities that have it.
type AttrCount struct {
	Value string
	Count int
}

// ImageVariant is one resized copy of an image.
type ImageVariant struct {
	URL   string
	Width int
	// Type is the MIME type of a copy in a modern format ("image/webp",
	// "image/avif"); empty means the image's own format.
	Type string
}

// Section is one stored page section, as in attributes.page_sections[].
type Section struct {
	ID        string
	Type      string
	Title     string
	Content   map[string]any
	IsVisible *bool
	SortOrder int
	// NeedsLive marks a section that only works on a live site (set by the
	// server for a section a render.page plugin placed); the section marker
	// then carries data-hm-needs-live.
	NeedsLive bool
}

// SiteView is the site-wide data shared by every page.
type SiteView struct {
	Name    string
	Tagline string
	LogoURL string
	// FaviconURL is the owner's favicon address; "" links the theme's root icons.
	FaviconURL  string
	Nav         []NavItem
	FooterNav   []NavItem
	SocialLinks []Link
	// HeaderCTA is the optional header button; nil renders none.
	HeaderCTA *Link
	// Feeds are the site's syndication feeds, advertised in the head as
	// <link rel="alternate">. Empty when the site has none.
	Feeds  []FeedLink
	Tokens ThemeTokens
	// Fonts are the installed font files the body and heading font use; the
	// engine emits their @font-face rules in the head, whatever the theme.
	// FontPreload is the hash of the one file to preload ("" none). Empty Fonts
	// leaves the page untouched.
	Fonts       []FontFace
	FontPreload string
	// CustomCSSName is the file name of the owner's additional stylesheet
	// (custom.<hash>.css, see CustomCSSName); "" when none is set.
	CustomCSSName string
	// EmailPlain is set when the owner turned email protection off; the zero
	// value protects, so tests and previews follow the default.
	EmailPlain bool
	// Language is the BCP 47 site language (default "en" when unset).
	Language string
	// Dir is the text direction of Language: "rtl" for a language written
	// right to left (from its script), else "ltr". The engine sets it on every
	// render; a value set by the caller is overwritten.
	Dir string
	// Phone, Hours and Address are the public contact details from the site
	// settings; empty when unset. They also feed the Organization JSON-LD.
	Phone, Hours string
	Address      Address
	// ContactFloat is the floating contact link settings (disabled by default).
	ContactFloat ContactFloat
	// LogoWidth and LogoHeight are the logo's pixel size, set only when the
	// owner asked for an ImageObject logo and the size is known; zero otherwise.
	LogoWidth, LogoHeight int
	// OrgAddress is the site-wide choice of which address the Organization
	// prints on a locale page (the bizprofile OrgAddress values; empty keeps the
	// site-wide address everywhere).
	OrgAddress string
	// Org holds the site-wide business details that only the Organization
	// JSON-LD node uses. The zero value adds nothing to the node.
	Org OrgView
	// Settings are the site's theme settings (theme_config extras), read-only.
	Settings map[string]any
	// Design is the site design system (tokens and style presets) read from the
	// theme settings; the zero value means none.
	Design builder.Design
}

// OrgView is the optional site-wide detail of the Organization node. Every
// field prints only when set.
type OrgView struct {
	LegalName, TaxID, Fax, Email string
	// POBox prints in the Organization's postal address.
	POBox string
	// SameAs are extra profile URLs, added after the site's social links.
	SameAs []string
	Rating Rating
	// Description is the owner's description; empty falls back to the tagline.
	Description, AlternateName, Slogan string
	// FoundingDate is YYYY, YYYY-MM or YYYY-MM-DD.
	FoundingDate string
	// EmployeesMin and EmployeesMax bound the staff size; zero is unset.
	EmployeesMin, EmployeesMax int
	VATID                      string
	// LogoObject asks for the logo as an ImageObject (needs SiteView.LogoWidth
	// and LogoHeight).
	LogoObject bool
	// Currency is the site-wide currency code of the service prices.
	Currency string
	// AdditionalProperties are the site-wide additional properties.
	AdditionalProperties []PropertyView
	BusinessDetails
}

// BusinessDetails are the extended business details shared by the Organization
// (site-wide values) and the local business (the locale's resolved values).
// Every slice is nil and every string empty when unset.
type BusinessDetails struct {
	// Identifiers: NAICS, ISIC v4, D-U-N-S, LEI and GLN codes.
	Naics, Isic, Duns, Lei, Gln string
	Founders, Memberships       []PersonView
	// ParentOrg is an external parent organisation; empty Name means none.
	ParentOrg              PersonView
	Brands, PaymentMethods []string
	KnowsAbout, Awards     []string
	BookingURL, OrderURL   string
	Services               []ServiceView
	// CatalogName names the service catalogue; empty prints "Services".
	CatalogName string
	// ServiceProvider links every service to the Organization as its provider.
	ServiceProvider bool
}

// PersonView is a named party with an optional web address.
type PersonView struct{ Name, URL string }

// ServiceView is one offered service; Price is a decimal string.
// PriceMin and PriceMax are an optional price range and UnitText its unit.
// URL may be a site path such as /services/seo (see serviceURL).
type ServiceView struct{ Name, Description, URL, Price, PriceMin, PriceMax, UnitText string }

// PropertyView is one additional property of the Organization; Value is text
// or a decimal, MinValue and MaxValue are decimals.
type PropertyView struct{ Name, Value, MinValue, MaxValue, UnitText string }

// AmenityView is one amenity feature. Value false is an explicit "no".
type AmenityView struct {
	Name  string
	Value bool
}

// Rating is an aggregate rating as the owner states it; Count may be empty.
// Best and Worst bound Value and print only when set. CountType is "reviews"
// for a review count and empty or "ratings" for a rating count.
type Rating struct {
	Value, Count           string
	Best, Worst, CountType string
}

// BusinessView is the resolved local business of one locale. Plain data: the
// server fills it, the renderer never reads site settings for it.
type BusinessView struct {
	// ID is the suffix of the node's @id (the locale's URL segment).
	ID string
	// Type is the schema.org type; empty means LocalBusiness.
	Type string
	// ServicesCurrency is the currency of the service prices: the site's when
	// the locale inherits the site's services.
	ServicesCurrency string
	// Name overrides the site name for this node; empty uses the site name.
	Name                     string
	Phone, Fax, Email, Hours string
	TaxID, VATID             string
	// Description and Image are the locale's own, else the site-wide
	// description; CountryName names the locale's country.
	Description, Image, CountryName string
	Address                         Address
	POBox, Lat, Lng                 string
	MapURL, GBPURL                  string
	ContactPoints                   []ContactPointView
	OpeningHours                    []HoursView
	SpecialHours                    []SpecialHoursView
	AreaServed                      []string
	Currency, PriceRange, GeoRegion string
	SameAs                          []string
	Rating                          Rating
	// AdditionalProperties are the locale's resolved additional properties; the
	// Organization prints them on this locale's pages.
	AdditionalProperties []PropertyView
	BusinessDetails
	// MenuURL is the menu page; ServiceRadiusKm is a decimal string in km.
	MenuURL, ServiceRadiusKm string
	// Amenities lists the fixed presets then custom rows, merged.
	Amenities []AmenityView
	// AcceptsReservations, PublicAccess and FreeEntry are tri-state: nil is unset.
	AcceptsReservations, PublicAccess, FreeEntry *bool
}

// ContactPointView is one department or channel of a business.
type ContactPointView struct {
	Type, Phone, Email string
	// Name labels the point; AreaServed is a region or country;
	// AvailableLanguage is a language name. Each prints only when set.
	Name, AreaServed, AvailableLanguage string
}

// LocaleSummary is what the Organization node needs to know about one public
// locale, whether or not it has an office.
type LocaleSummary struct {
	Tag string
	// Segment is the URL prefix without slash ("" when unprefixed); Home is the
	// locale's absolute home URL.
	Segment, Home string
	// Default marks the site's default locale.
	Default     bool
	CountryName string
	// Phone is the card's own phone; it is empty when the card sets none, so a
	// locale never repeats the site-wide phone.
	Phone                string
	GeoRegion            string
	Language             string
	PriceRange, Currency string
	// ContactPoints are the card's own contact points.
	ContactPoints []ContactPointView
	// HasOffice reports whether the card has an office address.
	HasOffice bool
	// CatalogName, ServiceProvider and AdditionalProperties are the card's
	// values resolved against the site-wide ones, office or not.
	CatalogName          string
	ServiceProvider      bool
	AdditionalProperties []PropertyView
}

// HoursView is one block of regular opening hours (opens and closes are HH:MM).
type HoursView struct {
	Days          []string
	Opens, Closes string
}

// SpecialHoursView is a dated exception. From and To are YYYY-MM-DD (To may be
// empty); a Closed entry has no hours.
type SpecialHoursView struct {
	From, To      string
	Closed        bool
	Opens, Closes string
}

// Address is the business postal address of the site settings.
type Address struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// ThemeTokens are the site theme_config values mapped onto --hm-* variables.
// Empty values fall back to the theme's own defaults.
type ThemeTokens struct {
	Primary, Background, Text    string
	Font, FontHeading            string
	RadiusSm, RadiusMd, RadiusLg string
}

// NavItem is a navigation entry, optionally with children.
//
// Href is "#" for an item without a link and NoLink is set, so a theme that
// ignores NoLink keeps today's behaviour. Class already joins the item's own
// classes with the theme's style, colour and show-on classes. Badge is the
// badge text and BadgeClass the theme's class for it; Icon is a preset id the
// theme declares; Show is "desktop", "mobile" or empty (always).
type NavItem struct {
	Label      string
	Href       string
	Target     string
	Children   []NavItem
	Class      string
	ID         string
	Title      string
	AriaLabel  string
	Rel        string
	Badge      string
	BadgeClass string
	Icon       string
	Show       string
	NoLink     bool
}

// Link is a labelled URL.
type Link struct {
	Label string
	URL   string
}

// PageMeta is the SEO metadata of the page being rendered.
type PageMeta struct {
	Name         string
	Title        string
	Description  string
	OGImage      string
	OGType       string
	CanonicalURL string
	NoIndex      bool
	// RobotsRaw is the entry's own robots directives (attributes.seo.robots).
	// The head composes it with the site defaults.
	RobotsRaw string
	// TitleSet and DescriptionSet say an editor wrote the meta title or
	// description on the entry. Title and Description merge in fallbacks, so
	// without these flags a written value cannot be told from a fallback; the
	// SEO templates only fill in values that were not written.
	TitleSet, DescriptionSet bool
	// TitleExact says the written meta title is the whole <title>: no
	// " | Site name" suffix. It only applies together with TitleSet.
	TitleExact bool
	// OGTitle and OGDescription are the social title and description an editor
	// wrote on the entry. They win over the social templates and the meta
	// description; empty means unset.
	OGTitle, OGDescription string
}

// Alternate is one locale version of the current page. It is the contract
// between the server and the theme's language switcher and hreflang head.
// Href is absolute. Lang is the BCP 47 tag written to hreflang. Current marks
// the page being rendered. Missing marks a locale with no copy of this page:
// Href is then that locale's home, and no hreflang is emitted for it. Default
// marks the site's default locale.
type Alternate struct {
	Locale string
	Lang   string
	// Name is the locale's display name.
	Name    string
	Href    string
	Current bool
	Missing bool
	Default bool
}

// CrumbOpts shapes the visible breadcrumb trail. JSON-LD ignores it and keeps
// the full trail. The zero value is the default trail.
type CrumbOpts struct {
	Sep                   string
	HideHome, HideCurrent bool
	// Shaped is set when the trail carries a saved home label, primary term,
	// breadcrumb title or the locale name as its first crumb, so a layout that prints its own trail must print
	// .Breadcrumb instead.
	Shaped bool
}

// CrumbOpts returns the saved breadcrumb view options; the zero value when no
// SEO settings are loaded.
func (v *PageView) CrumbOpts() CrumbOpts {
	if v == nil {
		return CrumbOpts{}
	}
	// A prefixed locale's trail starts at the locale name (see localeRootLabel).
	localeRoot := v.LocaleName != "" && v.Segment != "" && !v.Shared
	if v.SEO == nil {
		return CrumbOpts{Shaped: localeRoot}
	}
	b := v.SEO.Breadcrumbs
	title, _ := v.Attrs["breadcrumb_title"].(string)
	return CrumbOpts{
		Sep: b.Separator, HideHome: b.HideHome, HideCurrent: b.HideCurrent,
		Shaped: localeRoot || b.HomeLabel != "" || b.ShowTerm || strings.TrimSpace(title) != "",
	}
}

// VisibleCrumb is one printed step of the visible trail.
type VisibleCrumb struct {
	Name, Href string
	Current    bool
}

// VisibleCrumbs is .Breadcrumb minus the home and current crumbs the owner
// hid. A one-crumb remainder is never trimmed away.
func (v *PageView) VisibleCrumbs() []VisibleCrumb {
	co := v.CrumbOpts()
	trail := v.Breadcrumb
	lo, hi := 0, len(trail)
	if co.HideHome && hi-lo > 1 {
		lo++
	}
	if co.HideCurrent && hi-lo > 1 {
		hi--
	}
	var out []VisibleCrumb
	for i, c := range trail[lo:hi] {
		last := i+lo == len(trail)-1
		vc := VisibleCrumb{Name: c.Name, Current: last}
		if !last {
			vc.Href = safeURL(c.URL)
		}
		out = append(out, vc)
	}
	return out
}

// DocHeadCrumbs is the shaped head of a doc trail: the home crumb (unless
// hidden) and the archive and term crumbs between home and the entry. A middle
// crumb linking to firstTrail, the first sidebar ancestor, is dropped so the
// archive is not printed twice.
func (v *PageView) DocHeadCrumbs(firstTrail string) []VisibleCrumb {
	trail := v.Breadcrumb
	if len(trail) == 0 {
		return nil
	}
	var out []VisibleCrumb
	if !v.CrumbOpts().HideHome {
		out = append(out, VisibleCrumb{Name: trail[0].Name, Href: safeURL(trail[0].URL)})
	}
	for _, c := range trail[1:max(1, len(trail)-1)] {
		if firstTrail != "" && normPath(c.URL) == normPath(firstTrail) {
			continue
		}
		out = append(out, VisibleCrumb{Name: c.Name, Href: safeURL(c.URL)})
	}
	return out
}

// DocCurrentCrumb is the label of the current crumb of a doc trail: the
// breadcrumb title when set, else the sidebar label, else the entry's crumb.
func (v *PageView) DocCurrentCrumb(sidebarLabel string) string {
	if t, _ := v.Attrs["breadcrumb_title"].(string); strings.TrimSpace(t) != "" {
		return strings.TrimSpace(t)
	}
	if sidebarLabel != "" {
		return sidebarLabel
	}
	if n := len(v.Breadcrumb); n > 0 {
		return v.Breadcrumb[n-1].Name
	}
	return ""
}

// Crumb is one breadcrumb step.
type Crumb struct {
	Name string
	URL  string
}

// FormView is a public form definition used by contact_form sections.
type FormView struct {
	Slug          string
	Name          string
	Fields        []FormField
	SubmitLabel   string
	SuccessNotice string
	// SuccessURL is the form's success page (After sending > Go to a page),
	// empty when it shows a message. The server sends a plain POST there too.
	SuccessURL string
	// Captcha asks for a spam-check widget above the submit button. It is set
	// only when the form requires the check and a provider is usable.
	// CaptchaSiteKey is public by design; the secret never reaches a view.
	Captcha         bool
	CaptchaProvider string // turnstile|recaptcha|hcaptcha
	CaptchaSiteKey  string
}

// HasLogic reports whether any field shows only under a condition. Such a form
// is driven by the form island (logic, inline errors), like the form widget.
func (f FormView) HasLogic() bool {
	for _, ff := range f.Fields {
		if ff.LogicField != "" {
			return true
		}
	}
	return false
}

// HasFile reports whether any field takes a file upload. Such a form posts
// multipart/form-data; every other form keeps the default encoding.
func (f FormView) HasFile() bool {
	for _, ff := range f.Fields {
		if ff.Type == "file" {
			return true
		}
	}
	return false
}

// FormField is one input of a FormView.
type FormField struct {
	Name        string
	Label       string
	Type        string // text|email|tel|textarea|select|checkbox|radio
	Required    bool
	Placeholder string
	// Autocomplete is the HTML autocomplete token list; empty renders no attribute.
	Autocomplete string
	HelpText     string
	Options      []FormOption
	Width        string // full|half|third
	Text         string // heading/paragraph content
	Link         string // consent link target
	Hidden       bool   // hidden field: rendered as a hidden input
	// HiddenValue is set for static hidden fields only; other sources are
	// resolved on submit.
	HiddenValue string
	// Value is the starting value of a visible field, already checked by the
	// server against the field's rules ("true" ticks a single checkbox).
	Value string
	// LogicField is the NAME of the field this one depends on; empty when the
	// field has no (resolvable) condition.
	LogicField string
	LogicOp    string
	LogicValue string
	// Accept is the file input's accept list (".pdf,.docx") and Hint the line
	// shown under it (".pdf, .docx · 10 MB"), for file fields.
	Accept string
	Hint   string
}

// FormOption is one choice of a select or radio field.
type FormOption struct {
	Value string
	Label string
}

// FeedLink is one advertised feed: Type is its MIME type, Href its URL.
type FeedLink struct {
	Title, Type, Href string
}

// PageChanges says which parts of a changeset preview differ from the live site.
type PageChanges struct {
	// Page marks the whole page: "", "new" or "changed".
	Page string
	// Nodes maps a node or section id to "new" or "changed".
	Nodes map[string]string
	// Label names the changeset in the banner, for example "#42".
	Label string
}

// AccessView feeds layouts/coming-soon.html. Mode is "coming-soon",
// "maintenance" or "password". Heading and Message are the owner's text for
// the default locale ("" lets the layout use its own words). Action and Next
// are the password form's target and return path; Error is the message shown
// after a wrong password.
type AccessView struct {
	Mode     string
	Heading  string
	Message  string
	Action   string
	Next     string
	Error    string
	HasError bool
}
