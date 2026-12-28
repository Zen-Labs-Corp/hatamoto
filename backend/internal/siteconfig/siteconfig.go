// Package siteconfig reads the singleton site configuration row
// (hatamoto_site_config).
//
// The table has exactly one row (BOOLEAN primary key with CHECK (id = TRUE)).
// Reads are extremely hot (every public page render), so we cache the value
// in-process with a 60-second TTL — same pattern as redirect.Service.
package siteconfig

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteaccess"
)

// cacheTTL is the read-cache lifetime. Site config changes rarely; 60s is
// the same TTL the redirect service uses, keeping observability uniform.
const cacheTTL = 60 * time.Second

// LocaleEntry is one configured locale: a BCP 47 tag, its URL segment, an
// optional display name and a Hidden flag. Hidden is the inverse of "public" so
// a list stored before the flag existed decodes as all public.
type LocaleEntry struct {
	Tag     string `json:"tag"`
	Segment string `json:"segment"`
	Name    string `json:"name,omitempty"`  // shown to visitors, at most 80 runes
	Hidden  bool   `json:"hidden,omitzero"` // not public: prefix 404s, left out of sitemaps and hreflang
	// Countries are the upper-case ISO 3166-1 alpha-2 codes whose visitors are
	// sent to this locale by the entry redirect; a code belongs to one locale.
	Countries []string `json:"countries,omitempty"`
}

// VisitorEntry is the site-wide "send visitors of / to their locale" setting.
// The zero value (the column default) is off. It is ignored on a single-locale
// site.
type VisitorEntry struct {
	Enabled bool `json:"enabled,omitzero"`
	// Paths are extra bare paths (besides "/") that redirect like the home.
	Paths []string `json:"paths,omitempty"`
	// LegacyCookie names an older cookie holding a locale segment; it is read
	// only when the core locale cookie is absent.
	LegacyCookie string `json:"legacy_cookie,omitempty"`
	// KeepLocale gives the url-kind fields of a page's sections the page's
	// locale segment at render time ("/contact" becomes "/fr/contact").
	KeepLocale bool `json:"keep_locale,omitzero"`
}

// SitemapFileSegment returns the first locale segment that is also the name of
// a sitemap file of the legacy naming ("index" or "misc"), or "". Such a
// segment can stay in group naming but not in legacy naming, where its locale
// file would share a name with the sitemap index or the misc file.
func SitemapFileSegment(entries []LocaleEntry) string {
	for _, e := range entries {
		if e.Segment == "index" || e.Segment == "misc" {
			return e.Segment
		}
	}
	return ""
}

// Config is the in-memory shape of the singleton row.
type Config struct {
	// CSPEnforce is the stored page protection choice: nil = never chosen
	// (follow CSP_ENFORCE or the default), false = report-only (pinned on
	// upgrade), true = enforce.
	CSPEnforce *bool
	// ReviewEnabled is the site's review switch: changes to published content
	// by people without the bypass right wait for a reviewer.
	ReviewEnabled bool
	// PublicContentAPI is the switch for the read-only JSON content API under
	// /api/v1/public/content and /terms/{kind}; off answers 404.
	PublicContentAPI bool
	// PublicContentAPIAsOf lets the public content API answer ?as_of (Settings > Integrations).
	// Off by default.
	PublicContentAPIAsOf bool
	// MCPOAuth is the owner switch "Let people connect MCP clients by signing in" (Settings >
	// Integrations > Connected apps). Off by default; off answers 404 on the sign-in endpoints.
	MCPOAuth bool
	// EntityVersionsKeep is how many earlier versions of each item the daily
	// prune keeps (10 to 500).
	EntityVersionsKeep int
	// MediaMaxDocMB and MediaMaxAVMB are the owner's upload limits in MB for
	// documents/images and audio/video; nil means the default.
	MediaMaxDocMB, MediaMaxAVMB *int
	// AuditRetentionDays is how long admin audit entries are kept;
	// AgentAuditRetentionDays is the same for agent (MCP) calls.
	AuditRetentionDays, AgentAuditRetentionDays int
	// AdminBrand is the admin name, logo, accent and managed-by line.
	AdminBrand  AdminBrand
	CompanyName string
	LogoURL     string
	// FaviconURL is the site's browser icon ("" = the theme's own icons).
	FaviconURL        string
	CustomDomain      string
	PrimaryColor      string
	ThemeExtra        jsontext.Value // raw JSONB, callers parse if they need it
	Tagline           string
	Timezone          string
	HomepageEntityID  uuid.UUID // uuid.Nil if unset
	NotificationEmail string
	// Language is the BCP 47 site language ("en" by default): <html lang>,
	// JSON-LD inLanguage and feed language.
	Language string
	// AdminLanguage is the admin language for users who have not chosen their
	// own, a normalized BCP 47 tag; "" is English. Unlike Language it never
	// affects public output.
	AdminLanguage string
	// Locales is the full list of public locales in display order, the
	// default included (nil = a single-locale site). The default locale is
	// Language.
	Locales []LocaleEntry
	// VisitorEntry configures the redirect of visitors of / to their locale.
	VisitorEntry VisitorEntry
	// PrefixAll puts the default locale under its own URL segment too.
	PrefixAll bool
	// XDefaultLocale is the locale tag used for hreflang x-default ("" = unset).
	XDefaultLocale string
	// SitemapNaming is "group" (default, one sitemap file per locale and
	// group) or "legacy" (one file per locale); "" is read as group.
	SitemapNaming string
	// Phone and BusinessHours are the public contact details, free text.
	Phone         string
	BusinessHours string
	// PostalAddress is the business address, JSONB {street, city, state,
	// postal_code, country}. Nil-or-empty means "unset".
	PostalAddress jsontext.Value
	// BusinessProfile is the site-wide business details (JSONB), holding only
	// the fields that have no column of their own. Never nil after a load.
	BusinessProfile jsontext.Value
	// LocaleProfiles is the per-locale business details (JSONB object keyed by
	// BCP 47 tag). Never nil after a load.
	LocaleProfiles jsontext.Value
	// LegacyWPRedirects turns on the built-in WordPress URL redirects
	// (dated permalinks, feeds, taxonomy archives, wp-* paths). Off by default.
	LegacyWPRedirects bool
	// PublicBaseURL is the site's public origin set in the admin ("" = derive
	// from the request); the PUBLIC_BASE_URL env var overrides it.
	PublicBaseURL string
	// SetupCompletedAt is when the first-run wizard finished (nil = still open).
	SetupCompletedAt *time.Time
	// MenusSeededAt is when the one-time menu seeding finished (nil = not yet).
	// Set by MarkMenusSeeded only, never by Update.
	MenusSeededAt *time.Time
	UpdatedAt     time.Time

	// Page cache controls (Settings > Performance). Zero values are
	// sentinels: TTL 0 = server default, MaxMB 0 = no limit, preload interval
	// 0 = same as the cache lifetime.
	PageCacheEnabled           bool
	PageCacheTTLSeconds        int
	PageCacheMaxMB             int
	PagePreloadEnabled         bool
	PagePreloadIntervalSeconds int
	// PagePreloadMode is PreloadModeMissing or PreloadModeAll.
	PagePreloadMode string
	// PagePreloadAfterChanges schedules a preload shortly after a content
	// change empties the cache.
	PagePreloadAfterChanges bool
	// CompressResponses sends the app's own text responses as zstd or gzip
	// when the client accepts it.
	CompressResponses bool
	// TwoFactorPolicy is TwoFactorOptional, TwoFactorOwners or TwoFactorEveryone.
	TwoFactorPolicy string
	// SiteAccess is the public gate (open, coming soon, maintenance, password).
	SiteAccess siteaccess.Settings
}

// Two-factor sign-in policies: who must have a second factor.
const (
	TwoFactorOptional = "optional"
	TwoFactorOwners   = "owners"
	TwoFactorEveryone = "everyone"
)

// TwoFactorBinds reports whether policy makes a second factor mandatory for
// the user role.
func TwoFactorBinds(policy, role string) bool {
	switch policy {
	case TwoFactorEveryone:
		return true
	case TwoFactorOwners:
		return role == "owner"
	}
	return false
}

// ErrInvalidTwoFactorPolicy is returned by Update for an unknown policy.
var ErrInvalidTwoFactorPolicy = errors.New("siteconfig: two-factor policy must be optional, owners or everyone")

// Preload modes: skip pages that are already cached, or rebuild everything.
const (
	PreloadModeMissing = "missing"
	PreloadModeAll     = "all"
)

// Page cache lifetime bounds in seconds (0 = server default).
const (
	MinPageCacheTTLSeconds = 30
	MaxPageCacheTTLSeconds = 30 * 24 * 3600
	// legacyMaxTTLSeconds is the old column's CHECK ceiling; the previous
	// binary must keep reading a valid value there.
	legacyMaxTTLSeconds = 86400
)

// ErrInvalidSitemapNaming is returned by Update for a sitemap naming other
// than group or legacy (the column has no CHECK, an expand-only migration).
var ErrInvalidSitemapNaming = errors.New("invalid sitemap naming")

// ErrInvalidAdminLanguage is returned by SetAdminLanguage for a tag that is not BCP 47.
var ErrInvalidAdminLanguage = errors.New("siteconfig: invalid admin language")

// ErrInvalidPageCache is returned by Update for out-of-range page cache values.
var ErrInvalidPageCache = errors.New("invalid page cache setting")

// ErrInvalidThemeExtra is returned by PatchThemeExtra for an empty key or a
// value that is not JSON.
var ErrInvalidThemeExtra = errors.New("invalid theme_extra patch")

// ErrNotConfigured is returned when the singleton row has not been seeded.
// Code paths that hit this should fall back to safe defaults (the
// pre-Path-B WhiteLabelConfig was JSONB-nullable too — same blast radius).
var ErrNotConfigured = errors.New("site config row missing — run migration 075")

// Store reads (and eventually writes) hatamoto_site_config. Holds a small TTL'd
// cache to absorb high-frequency reads from public page renders.
type Store struct {
	db     *database.DB
	logger *slog.Logger

	mu       sync.RWMutex
	cached   *Config
	cachedAt time.Time

	flight database.Flight[*Config]
	// loader overrides load; nil means load. A test seam.
	loader func(context.Context) (*Config, error)
	// reviewReader overrides readReviewEnabled. A test seam.
	reviewReader func(context.Context) (bool, error)
}

// NewStore constructs a site-config store backed by the given database.
func NewStore(db *database.DB, logger *slog.Logger) *Store {
	return &Store{db: db, logger: logger}
}

// NewStoreWithLoader is a store with no database that reads its config from
// load, for tests of callers that need a Store.
func NewStoreWithLoader(logger *slog.Logger, load func(context.Context) (*Config, error)) *Store {
	return &Store{logger: logger, loader: load}
}

// Get returns the singleton site config, refreshing from the DB if the
// cached copy is older than cacheTTL. Runs under superadmin context — the
// table has no RLS post-Migration-A but the GUC set is harmless.
//
// On DB error, returns the stale cached copy if available; otherwise the
// error. Callers should treat "stale" as acceptable since the singleton
// changes manually via admin UI (PR 2b will add the write path), never
// via automated traffic.
func (s *Store) Get(ctx context.Context) (*Config, error) {
	if src := contentsource.From(ctx); src != nil {
		// A content source reads its own copy, never through the process cache.
		v, err := src.Memo("siteconfig", func() (any, error) {
			load := s.loader
			if load == nil {
				load = s.load
			}
			return load(ctx)
		})
		if err != nil {
			return nil, err
		}
		return v.(*Config), nil
	}
	s.mu.RLock()
	if s.cached != nil && time.Since(s.cachedAt) < cacheTTL {
		c := s.cached
		s.mu.RUnlock()
		return c, nil
	}
	s.mu.RUnlock()

	cfg, err := s.flight.DoCommit(ctx, s.refresh, s.store)
	if err != nil {
		// Stale-on-error: surface the failure but keep serving.
		s.mu.RLock()
		stale := s.cached
		s.mu.RUnlock()
		if stale != nil {
			return stale, nil
		}
		return nil, err
	}
	return cfg, nil
}

// refresh is the shared load: one run serves every concurrent caller, so the
// failure is logged once per flight rather than once per caller.
func (s *Store) refresh(ctx context.Context) (*Config, error) {
	load := s.loader
	if load == nil {
		load = s.load
	}
	cfg, err := load(ctx)
	if err != nil {
		s.mu.RLock()
		hasStale := s.cached != nil
		s.mu.RUnlock()
		if hasStale {
			s.logger.Warn("site config refresh failed, serving stale", slog.String("error", err.Error()))
		}
	}
	return cfg, err
}

// store records a fresh load; the flight skips it when Invalidate ran meanwhile.
func (s *Store) store(cfg *Config) {
	s.mu.Lock()
	s.cached = cfg
	s.cachedAt = time.Now()
	s.mu.Unlock()
}

// Cached returns the last loaded config (however old) without touching the
// database, or nil when nothing was loaded yet. For hot paths that must not
// start a load of their own, such as formatting a date inside a template:
// the page render has already called Get by then.
func (s *Store) Cached() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cached
}

// Invalidate forces the next Get to hit the DB. Call from any write path
// that mutates hatamoto_site_config so admin UI changes are immediately visible.
func (s *Store) Invalidate() {
	s.flight.Forget()
	s.mu.Lock()
	s.cached = nil
	s.cachedAt = time.Time{}
	s.mu.Unlock()
}

// UpdateInput is the patch shape for Update. Any pointer-nil field is
// left unchanged. theme_extra is JSONB — pass the raw bytes you want
// stored (validate upstream).
type UpdateInput struct {
	CompanyName       *string
	LogoURL           *string
	FaviconURL        *string
	CustomDomain      *string
	PrimaryColor      *string
	ThemeExtra        jsontext.Value
	Tagline           *string
	Timezone          *string
	HomepageEntityID  *uuid.UUID
	NotificationEmail *string
	PostalAddress     jsontext.Value
	// BusinessProfile replaces the site-wide profile when non-empty; pass
	// {} to clear it. Empty leaves it unchanged.
	BusinessProfile jsontext.Value
	Language        *string
	// Locales replaces the whole list when non-nil (an empty slice clears it).
	Locales           *[]LocaleEntry
	VisitorEntry      *VisitorEntry // nil = unchanged
	PrefixAll         *bool
	XDefaultLocale    *string
	SitemapNaming     *string // nil = unchanged
	Phone             *string
	BusinessHours     *string
	LegacyWPRedirects *bool
	PublicBaseURL     *string
	// Page cache controls; see Config for the zero-value sentinels.
	PageCacheEnabled           *bool
	PageCacheTTLSeconds        *int
	PageCacheMaxMB             *int
	PagePreloadEnabled         *bool
	PagePreloadIntervalSeconds *int
	PagePreloadMode            *string
	PagePreloadAfterChanges    *bool
	CompressResponses          *bool // nil = unchanged
	TwoFactorPolicy            *string
	// SetupCompleted true stamps setup_completed_at once (never cleared).
	SetupCompleted bool
}

// validatePageCache checks the page cache fields that carry no DB constraint.
func (in UpdateInput) validatePageCache() error {
	if in.PageCacheTTLSeconds != nil {
		if v := *in.PageCacheTTLSeconds; v != 0 && (v < MinPageCacheTTLSeconds || v > MaxPageCacheTTLSeconds) {
			return fmt.Errorf("%w: lifetime %d s outside %d..%d", ErrInvalidPageCache, v, MinPageCacheTTLSeconds, MaxPageCacheTTLSeconds)
		}
	}
	if in.PagePreloadMode != nil && *in.PagePreloadMode != PreloadModeMissing && *in.PagePreloadMode != PreloadModeAll {
		return fmt.Errorf("%w: preload mode %q", ErrInvalidPageCache, *in.PagePreloadMode)
	}
	return nil
}

// Update applies a patch to the singleton row and invalidates the cache.
// Concurrency-safe via single UPDATE statement + COALESCE for nil fields.
// Returns the refreshed Config on success.
func (s *Store) Update(ctx context.Context, in UpdateInput) (*Config, error) {
	if err := in.validatePageCache(); err != nil {
		return nil, err
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	// Convert pointers to sql.Null* for COALESCE semantics in the UPDATE.
	var (
		companyName       any = nil
		logoURL           any = nil
		customDomain      any = nil
		primaryColor      any = nil
		tagline           any = nil
		timezone          any = nil
		homepageEntityID  any = nil
		notificationEmail any = nil
		themeExtra        any = nil
		postalAddress     any = nil
		language          any = nil
		phone             any = nil
		businessHours     any = nil
		legacyWP          any = nil
		locales           any = nil
		visitorEntry      any = nil
		prefixAll         any = nil
		xDefaultLocale    any = nil
		businessProfile   any = nil
	)
	if in.CompanyName != nil {
		companyName = *in.CompanyName
	}
	if in.LogoURL != nil {
		logoURL = *in.LogoURL
	}
	if in.CustomDomain != nil {
		customDomain = *in.CustomDomain
	}
	if in.PrimaryColor != nil {
		primaryColor = *in.PrimaryColor
	}
	if in.Tagline != nil {
		tagline = *in.Tagline
	}
	if in.Timezone != nil {
		timezone = *in.Timezone
	}
	if in.HomepageEntityID != nil {
		homepageEntityID = *in.HomepageEntityID
	}
	if in.NotificationEmail != nil {
		notificationEmail = *in.NotificationEmail
	}
	if len(in.ThemeExtra) > 0 {
		themeExtra = []byte(in.ThemeExtra)
	}
	if len(in.PostalAddress) > 0 {
		postalAddress = []byte(in.PostalAddress)
	}
	if len(in.BusinessProfile) > 0 {
		businessProfile = []byte(in.BusinessProfile)
	}
	if in.Language != nil {
		language = *in.Language
	}
	if in.Phone != nil {
		phone = *in.Phone
	}
	if in.BusinessHours != nil {
		businessHours = *in.BusinessHours
	}
	if in.LegacyWPRedirects != nil {
		legacyWP = *in.LegacyWPRedirects
	}
	if in.Locales != nil {
		list := *in.Locales
		raw, err := jsonx.Marshal(list)
		if err != nil {
			return nil, fmt.Errorf("encode locales: %w", err)
		}
		locales = raw
	}
	if in.VisitorEntry != nil {
		raw, err := jsonx.Marshal(*in.VisitorEntry)
		if err != nil {
			return nil, fmt.Errorf("encode visitor entry: %w", err)
		}
		visitorEntry = raw
	}
	if in.PrefixAll != nil {
		prefixAll = *in.PrefixAll
	}
	if in.XDefaultLocale != nil {
		xDefaultLocale = *in.XDefaultLocale
	}
	var sitemapNaming any
	if in.SitemapNaming != nil {
		if *in.SitemapNaming != "group" && *in.SitemapNaming != "legacy" {
			return nil, fmt.Errorf("%w: sitemap naming %q", ErrInvalidSitemapNaming, *in.SitemapNaming)
		}
		sitemapNaming = *in.SitemapNaming
	}
	var publicBaseURL any
	if in.PublicBaseURL != nil {
		publicBaseURL = *in.PublicBaseURL
	}
	var faviconURL any
	if in.FaviconURL != nil {
		faviconURL = *in.FaviconURL
	}
	var cacheEnabled, cacheTTL, cacheTTLLegacy, preloadMode, preloadAfter, cacheMaxMB, preloadEnabled, preloadInterval any
	if in.PageCacheEnabled != nil {
		cacheEnabled = *in.PageCacheEnabled
	}
	if in.PageCacheTTLSeconds != nil {
		cacheTTL = *in.PageCacheTTLSeconds
		cacheTTLLegacy = min(*in.PageCacheTTLSeconds, legacyMaxTTLSeconds)
	}
	if in.PagePreloadMode != nil {
		preloadMode = *in.PagePreloadMode
	}
	var compress any
	if in.CompressResponses != nil {
		compress = *in.CompressResponses
	}
	var twoFactorPolicy any
	if in.TwoFactorPolicy != nil {
		switch *in.TwoFactorPolicy {
		case TwoFactorOptional, TwoFactorOwners, TwoFactorEveryone:
			twoFactorPolicy = *in.TwoFactorPolicy
		default:
			return nil, ErrInvalidTwoFactorPolicy
		}
	}
	if in.PagePreloadAfterChanges != nil {
		preloadAfter = *in.PagePreloadAfterChanges
	}
	if in.PageCacheMaxMB != nil {
		cacheMaxMB = *in.PageCacheMaxMB
	}
	if in.PagePreloadEnabled != nil {
		preloadEnabled = *in.PagePreloadEnabled
	}
	if in.PagePreloadIntervalSeconds != nil {
		preloadInterval = *in.PagePreloadIntervalSeconds
	}

	tx, err := database.Begin(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("begin site config update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var oldLanguage string
	if in.Language != nil {
		// The row lock keeps a concurrent language change from folding twice.
		if err := tx.QueryRow(ctx, `SELECT language FROM hatamoto_site_config WHERE id = TRUE FOR UPDATE`).Scan(&oldLanguage); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("read site language: %w", err)
		}
	}

	// A language change swaps the business first; the request's own business
	// fields are written afterwards, so they land on the new default.
	var late [4]any
	if in.Language != nil {
		late = [4]any{postalAddress, phone, businessHours, businessProfile}
		postalAddress, phone, businessHours, businessProfile = nil, nil, nil, nil
	}

	_, err = tx.Exec(ctx, `
		UPDATE hatamoto_site_config SET
		  company_name       = COALESCE($1, company_name),
		  logo_url           = COALESCE($2, logo_url),
		  custom_domain      = COALESCE($3, custom_domain),
		  primary_color      = COALESCE($4, primary_color),
		  theme_extra        = COALESCE($5, theme_extra),
		  tagline            = COALESCE($6, tagline),
		  timezone           = COALESCE($7, timezone),
		  homepage_entity_id = COALESCE($8, homepage_entity_id),
		  notification_email = COALESCE($9, notification_email),
		  postal_address     = COALESCE($10, postal_address),
		  language           = COALESCE($11, language),
		  phone              = COALESCE($12, phone),
		  business_hours     = COALESCE($13, business_hours),
		  legacy_wp_redirects = COALESCE($14, legacy_wp_redirects),
		  public_base_url    = COALESCE($15, public_base_url),
		  setup_completed_at = CASE WHEN $16 THEN COALESCE(setup_completed_at, NOW()) ELSE setup_completed_at END,
		  page_cache_enabled = COALESCE($17, page_cache_enabled),
		  page_cache_ttl_seconds = COALESCE($22, page_cache_ttl_seconds),
		  page_cache_ttl_secs = COALESCE($18, page_cache_ttl_secs),
		  page_preload_mode = COALESCE($23, page_preload_mode),
		  page_preload_after_changes = COALESCE($24, page_preload_after_changes),
		  page_cache_max_mb = COALESCE($19, page_cache_max_mb),
		  page_preload_enabled = COALESCE($20, page_preload_enabled),
		  page_preload_interval_seconds = COALESCE($21, page_preload_interval_seconds),
		  locales            = COALESCE($25, locales),
		  prefix_all         = COALESCE($26, prefix_all),
		  x_default_locale   = COALESCE($27, x_default_locale),
		  business_profile   = COALESCE($28, business_profile),
		  sitemap_naming     = COALESCE($29, sitemap_naming),
		  compress_responses = COALESCE($30, compress_responses),
		  two_factor_policy  = COALESCE($31, two_factor_policy),
		  visitor_entry      = COALESCE($32, visitor_entry),
		  favicon_url        = COALESCE($33, favicon_url),
		  updated_at         = NOW()
		WHERE id = TRUE
	`, companyName, logoURL, customDomain, primaryColor, themeExtra,
		tagline, timezone, homepageEntityID, notificationEmail, postalAddress,
		language, phone, businessHours, legacyWP, publicBaseURL, in.SetupCompleted,
		cacheEnabled, cacheTTL, cacheMaxMB, preloadEnabled, preloadInterval,
		cacheTTLLegacy, preloadMode, preloadAfter, locales, prefixAll, xDefaultLocale, businessProfile, sitemapNaming, compress, twoFactorPolicy, visitorEntry, faviconURL)
	if err != nil {
		return nil, fmt.Errorf("update site config: %w", err)
	}
	if in.Language != nil {
		if err := foldDefaultBusiness(ctx, tx, oldLanguage, *in.Language); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE hatamoto_site_config SET
			  postal_address   = COALESCE($1, postal_address),
			  phone            = COALESCE($2, phone),
			  business_hours   = COALESCE($3, business_hours),
			  business_profile = COALESCE($4, business_profile)
			WHERE id = TRUE`, late[0], late[1], late[2], late[3]); err != nil {
			return nil, fmt.Errorf("update business fields: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit site config update: %w", err)
	}

	// Invalidate cache before re-load so callers don't see stale data.
	s.Invalidate()
	return s.Get(ctx)
}

// foldDefaultBusiness runs when the default locale changes. The old default's
// business becomes that locale's card (bizprofile.SwapDefault), so its pages keep
// their LocalBusiness, and the card the new default locale had is folded into
// the default business (bizprofile.Fold): the column keeps meaning "the default
// locale's business". The swap only happens on a site with several locales that
// still lists the old default; on a single-language site there is no page left
// for a card. It changes nothing when the language is the same, or when there
// is neither a swap nor a card under the new default. It runs in the caller's
// transaction, after the UPDATE; the business fields of the same request are
// written after it.
func foldDefaultBusiness(ctx context.Context, tx pgx.Tx, oldLanguage, newLanguage string) error {
	oldTag, errOld := entity.NormalizeLocale(oldLanguage)
	newTag, errNew := entity.NormalizeLocale(newLanguage)
	if errNew != nil || (errOld == nil && oldTag == newTag) {
		return nil
	}
	var (
		profile, cards, address, locales []byte
		phone, hours                     sql.NullString
	)
	err := tx.QueryRow(ctx, `
		SELECT business_profile, locale_profiles, phone, business_hours, postal_address, locales
		FROM hatamoto_site_config WHERE id = TRUE`).Scan(&profile, &cards, &phone, &hours, &address, &locales)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read business profile: %w", err)
	}
	cards, err = normaliseCardKeys(cards)
	if err != nil {
		return fmt.Errorf("fold default business: %w", err)
	}
	previous, keep := swappedDefault(oldTag, errOld, locales)
	out, changed, err := bizprofile.FoldRow(bizprofile.Row{
		Default: newTag, BusinessProfile: profile, LocaleProfiles: cards,
		Phone: phone.String, BusinessHours: hours.String, PostalAddress: address,
		Previous: previous, DropPrevious: previous != "" && !keep,
	})
	if err != nil {
		return fmt.Errorf("fold default business: %w", err)
	}
	if !changed {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE hatamoto_site_config SET business_profile = $1, locale_profiles = $2,
		  phone = $3, business_hours = $4, postal_address = $5, updated_at = NOW()
		WHERE id = TRUE`, out.BusinessProfile, out.LocaleProfiles, nullIfEmpty(out.Phone, phone), nullIfEmpty(out.BusinessHours, hours), []byte(out.PostalAddress)); err != nil {
		return fmt.Errorf("write folded business profile: %w", err)
	}
	return nil
}

// nullIfEmpty writes an empty value back as NULL when the column held NULL, so
// a language change does not turn an untouched legacy column into ”.
func nullIfEmpty(v string, was sql.NullString) any {
	if v == "" && !was.Valid {
		return nil
	}
	return v
}

// swappedDefault is the old default tag when the old default business must be
// moved out of the default business: the site has a list of several locales and either
// the old default is still listed next to another locale (keep is true: it
// gets a card), or it was removed from the list in the same request (keep is
// false: it has no pages, so no card is stored, but the new default must still
// not print its address). Otherwise it is "".
func swappedDefault(oldTag string, errOld error, rawLocales []byte) (tag string, keep bool) {
	var list []LocaleEntry
	if errOld != nil || len(rawLocales) == 0 || jsonx.Unmarshal(rawLocales, &list, jsonx.StoredLoose) != nil || len(list) < 2 {
		return "", false
	}
	for _, e := range list {
		if t, err := entity.NormalizeLocale(e.Tag); err == nil && t == oldTag {
			return oldTag, true
		}
	}
	return oldTag, false
}

// normaliseCardKeys re-keys the stored cards with entity.NormalizeLocale (older
// rows can hold un-normalised tags such as en-UK). A key that is not a valid tag
// stays as it is.
func normaliseCardKeys(raw []byte) ([]byte, error) {
	var in map[string]jsontext.Value
	if len(raw) == 0 || jsonx.Unmarshal(raw, &in, jsonx.StoredLoose) != nil {
		return raw, nil
	}
	return jsonx.Marshal(bizprofile.CanonicalKeys(in, entity.NormalizeLocale))
}

// SetLocaleProfile stores the business details of one locale, keyed by its
// BCP 47 tag, and leaves every other locale as it is. The merge happens in SQL,
// so two saves of different locales cannot overwrite each other. Empty raw
// removes the locale's entry.
func (s *Store) SetLocaleProfile(ctx context.Context, tag string, raw jsontext.Value) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if len(raw) == 0 {
		_, err = database.ExecAs(ctx, conn, `
			UPDATE hatamoto_site_config
			SET locale_profiles = locale_profiles - $1::text, updated_at = NOW()
			WHERE id = TRUE`, tag)
	} else {
		_, err = database.ExecAs(ctx, conn, `
			UPDATE hatamoto_site_config
			SET locale_profiles = locale_profiles || jsonb_build_object($1::text, $2::jsonb), updated_at = NOW()
			WHERE id = TRUE`, tag, []byte(raw))
	}
	if err != nil {
		return fmt.Errorf("set locale profile: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetSiteAccess stores the site access gate settings in one statement, apart
// from the positional Update SQL.
func (s *Store) SetSiteAccess(ctx context.Context, a siteaccess.Settings) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config
		SET site_access_mode = $1, site_access_retry_after = $2,
		    site_access_password_hash = $3, site_access_epoch = $4,
		    site_access_heading = $5, site_access_message = $6,
		    updated_at = NOW()
		WHERE id = TRUE`,
		string(a.Mode), a.RetryAfter, a.PasswordHash, a.Epoch, a.Heading, a.Message); err != nil {
		return fmt.Errorf("set site access: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetEntityVersionsKeep stores how many earlier versions of each item the
// daily prune keeps.
func (s *Store) SetEntityVersionsKeep(ctx context.Context, n int) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET entity_versions_keep = $1, updated_at = NOW()
		WHERE id = TRUE`, n); err != nil {
		return fmt.Errorf("set entity versions keep: %w", err)
	}
	s.Invalidate()
	return nil
}

// MediaLimits returns the owner's upload limits in MB (documents/images, audio/video);
// nil means the default.
func (s *Store) MediaLimits(ctx context.Context) (doc, av *int, err error) {
	cfg, err := s.Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cfg.MediaMaxDocMB, cfg.MediaMaxAVMB, nil
}

// SetMediaLimits stores the owner's upload limits in MB; nil clears one to the
// default. Bounds are checked by the caller against the host maximums.
func (s *Store) SetMediaLimits(ctx context.Context, doc, av *int) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET media_max_doc_mb = $1, media_max_av_mb = $2, updated_at = NOW()
		WHERE id = TRUE`, doc, av); err != nil {
		return fmt.Errorf("set media limits: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetReviewEnabled stores the review switch and drops the cached settings.
func (s *Store) SetReviewEnabled(ctx context.Context, on bool) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET review_enabled = $1, updated_at = NOW()
		WHERE id = TRUE`, on); err != nil {
		return fmt.Errorf("set review enabled: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetAdminLanguage stores the site's admin default language and drops the
// cached settings. The tag is normalized; "" clears it (English).
func (s *Store) SetAdminLanguage(ctx context.Context, tag string) error {
	var val any // nil writes NULL
	if tag != "" {
		norm, ok := i18n.NormalizeLocale(tag)
		if !ok {
			return ErrInvalidAdminLanguage
		}
		val = norm
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET admin_language = $1, updated_at = NOW()
		WHERE id = TRUE`, val); err != nil {
		return fmt.Errorf("set admin language: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetCSPEnforce stores the page protection choice and drops the cached settings.
func (s *Store) SetCSPEnforce(ctx context.Context, on bool) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET csp_enforce = $1, updated_at = NOW()
		WHERE id = TRUE`, on); err != nil {
		return fmt.Errorf("set csp enforce: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetPublicContentAPI stores the public content API switch and drops the
// cached settings.
func (s *Store) SetPublicContentAPI(ctx context.Context, on bool) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET public_content_api = $1, updated_at = NOW()
		WHERE id = TRUE`, on); err != nil {
		return fmt.Errorf("set public content api: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetMCPOAuth stores the MCP sign-in switch and drops the cached settings.
func (s *Store) SetMCPOAuth(ctx context.Context, on bool) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET mcp_oauth_enabled = $1, updated_at = NOW()
		WHERE id = TRUE`, on); err != nil {
		return fmt.Errorf("set mcp oauth: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetPublicContentAPIAsOf switches ?as_of on the public content API and drops the
// cached settings.
func (s *Store) SetPublicContentAPIAsOf(ctx context.Context, on bool) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET public_content_api_as_of = $1, updated_at = NOW()
		WHERE id = TRUE`, on); err != nil {
		return fmt.Errorf("set public content api as_of: %w", err)
	}
	s.Invalidate()
	return nil
}

// ReviewEnabled reads the switch from the database, bypassing the 60 s cache:
// the review gate must not let a change through on a server whose cache is
// stale. When the read fails, a fresh cached copy that says off answers off, so
// a database hiccup never refuses writes on a site that does not use review;
// anything else is the error (the gate then refuses). The fallback can be
// stale: a switch turned on in another process is not seen here for up to
// cacheTTL, so every answer from it is logged.
func (s *Store) ReviewEnabled(ctx context.Context) (bool, error) {
	read := s.readReviewEnabled
	if s.reviewReader != nil {
		read = s.reviewReader
	}
	on, err := read(ctx)
	if err != nil && !errors.Is(err, ErrNotConfigured) && s.cachedReviewOff() {
		s.logger.Warn("review switch read failed, answering off from the cached settings",
			slog.String("component", "siteconfig"), slog.String("error", err.Error()))
		return false, nil
	}
	return on, err
}

func (s *Store) readReviewEnabled(ctx context.Context) (bool, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return false, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	var on bool
	if err := conn.QueryRow(ctx, `SELECT review_enabled FROM hatamoto_site_config WHERE id = TRUE`).Scan(&on); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrNotConfigured
		}
		return false, fmt.Errorf("read review enabled: %w", err)
	}
	return on, nil
}

// cachedReviewOff reports a cached settings copy within the TTL with review off.
func (s *Store) cachedReviewOff() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cached != nil && time.Since(s.cachedAt) < cacheTTL && !s.cached.ReviewEnabled
}

// SetAuditRetention stores how many days the daily prune keeps admin audit
// entries and agent (MCP) calls.
func (s *Store) SetAuditRetention(ctx context.Context, admin, agent int) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config
		SET audit_retention_days = $1, agent_audit_retention_days = $2, updated_at = NOW()
		WHERE id = TRUE`, admin, agent); err != nil {
		return fmt.Errorf("set audit retention: %w", err)
	}
	s.Invalidate()
	return nil
}

// PatchThemeExtra sets one top-level key of theme_extra to raw (a JSON value)
// and leaves every other key as it is. The merge happens in SQL, so a job that
// saves its progress cannot overwrite a design save made meanwhile.
func (s *Store) PatchThemeExtra(ctx context.Context, key string, raw jsontext.Value) error {
	if key == "" || !jsonx.Valid(raw) {
		return fmt.Errorf("%w: theme_extra key %q", ErrInvalidThemeExtra, key)
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config
		SET theme_extra = jsonb_set(COALESCE(theme_extra, '{}'::jsonb), ARRAY[$1::text], $2::jsonb, true),
		    updated_at = NOW()
		WHERE id = TRUE`, key, []byte(raw)); err != nil {
		return fmt.Errorf("patch theme_extra: %w", err)
	}
	s.Invalidate()
	return nil
}

// MarkMenusSeeded stamps the menu-seeding marker once and never clears it;
// safe to call repeatedly.
func (s *Store) MarkMenusSeeded(ctx context.Context) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config
		SET menus_seeded_at = COALESCE(menus_seeded_at, NOW())
		WHERE id = TRUE`); err != nil {
		return fmt.Errorf("mark menus seeded: %w", err)
	}
	s.Invalidate()
	return nil
}

// legacyTTLCap is the largest value the old binary's CHECK accepts for
// page_cache_ttl_seconds; the new binary mirrors min(ttl, cap) into it.
const legacyTTLCap = 86400

// effectivePageCacheTTL picks the stored lifetime. The new column wins only
// while the legacy column still mirrors it. Any write by an older binary (after
// a rollback) breaks that mirror, so the legacy value is the newer choice.
func effectivePageCacheTTL(secs, legacy int) int {
	if secs > 0 && legacy == min(secs, legacyTTLCap) {
		return secs
	}
	return legacy
}

func (s *Store) load(ctx context.Context) (*Config, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	cfg := &Config{}
	var logoURL, customDomain, primaryColor, tagline, timezone, notificationEmail, phone, businessHours sql.NullString
	var homepageEntityID *uuid.UUID
	var themeExtra, postalAddress, locales, visitorEntry, businessProfile, localeProfiles []byte
	var ttlSecs, ttlLegacy int
	var cspEnforce sql.NullBool
	var mediaDocMB, mediaAVMB sql.NullInt32

	err = conn.QueryRow(ctx, contentsource.Shadow(ctx, `
		SELECT company_name, logo_url, custom_domain, primary_color,
		       theme_extra, tagline, timezone, homepage_entity_id,
		       notification_email, postal_address, language, phone, business_hours,
		       legacy_wp_redirects, public_base_url, setup_completed_at, updated_at,
		       page_cache_enabled,
		       page_cache_ttl_secs, page_cache_ttl_seconds,
		       page_cache_max_mb, page_preload_enabled, page_preload_interval_seconds,
		       page_preload_mode, page_preload_after_changes,
		       locales, prefix_all, x_default_locale,
		       business_profile, locale_profiles, sitemap_naming, menus_seeded_at,
		       compress_responses, two_factor_policy,
		       site_access_mode, site_access_retry_after, site_access_password_hash,
		       site_access_epoch, site_access_heading, site_access_message,
		       entity_versions_keep, audit_retention_days, agent_audit_retention_days,
		       admin_brand_name, admin_logo_url, admin_accent,
		       admin_managed_by_text, admin_managed_by_url,
		       visitor_entry, favicon_url, review_enabled, csp_enforce,
		       public_content_api, public_content_api_as_of, mcp_oauth_enabled, media_max_doc_mb, media_max_av_mb,
		       COALESCE(admin_language, '')
		FROM hatamoto_site_config
		WHERE id = TRUE
		LIMIT 1
	`)).Scan(
		&cfg.CompanyName, &logoURL, &customDomain, &primaryColor,
		&themeExtra, &tagline, &timezone, &homepageEntityID,
		&notificationEmail, &postalAddress, &cfg.Language, &phone, &businessHours,
		&cfg.LegacyWPRedirects, &cfg.PublicBaseURL, &cfg.SetupCompletedAt, &cfg.UpdatedAt,
		&cfg.PageCacheEnabled, &ttlSecs, &ttlLegacy, &cfg.PageCacheMaxMB,
		&cfg.PagePreloadEnabled, &cfg.PagePreloadIntervalSeconds,
		&cfg.PagePreloadMode, &cfg.PagePreloadAfterChanges,
		&locales, &cfg.PrefixAll, &cfg.XDefaultLocale,
		&businessProfile, &localeProfiles, &cfg.SitemapNaming, &cfg.MenusSeededAt,
		&cfg.CompressResponses, &cfg.TwoFactorPolicy,
		&cfg.SiteAccess.Mode, &cfg.SiteAccess.RetryAfter, &cfg.SiteAccess.PasswordHash,
		&cfg.SiteAccess.Epoch, &cfg.SiteAccess.Heading, &cfg.SiteAccess.Message,
		&cfg.EntityVersionsKeep, &cfg.AuditRetentionDays, &cfg.AgentAuditRetentionDays,
		&cfg.AdminBrand.Name, &cfg.AdminBrand.LogoURL, &cfg.AdminBrand.Accent,
		&cfg.AdminBrand.ManagedText, &cfg.AdminBrand.ManagedURL,
		&visitorEntry, &cfg.FaviconURL, &cfg.ReviewEnabled, &cspEnforce,
		&cfg.PublicContentAPI, &cfg.PublicContentAPIAsOf, &cfg.MCPOAuth, &mediaDocMB, &mediaAVMB,
		&cfg.AdminLanguage,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotConfigured
	}
	if err != nil {
		return nil, fmt.Errorf("query site config: %w", err)
	}

	if cspEnforce.Valid {
		v := cspEnforce.Bool
		cfg.CSPEnforce = &v
	}

	if mediaDocMB.Valid {
		v := int(mediaDocMB.Int32)
		cfg.MediaMaxDocMB = &v
	}
	if mediaAVMB.Valid {
		v := int(mediaAVMB.Int32)
		cfg.MediaMaxAVMB = &v
	}

	cfg.PageCacheTTLSeconds = effectivePageCacheTTL(ttlSecs, ttlLegacy)

	if len(locales) > 0 {
		if err := jsonx.Unmarshal(locales, &cfg.Locales, jsonx.StoredLoose); err != nil {
			return nil, fmt.Errorf("decode locales: %w", err)
		}
		if len(cfg.Locales) == 0 {
			cfg.Locales = nil
		}
	}

	if len(visitorEntry) > 0 {
		if err := jsonx.Unmarshal(visitorEntry, &cfg.VisitorEntry, jsonx.StoredLoose); err != nil {
			return nil, fmt.Errorf("decode visitor entry: %w", err)
		}
	}

	if logoURL.Valid {
		cfg.LogoURL = logoURL.String
	}
	if customDomain.Valid {
		cfg.CustomDomain = customDomain.String
	}
	if primaryColor.Valid {
		cfg.PrimaryColor = primaryColor.String
	}
	if tagline.Valid {
		cfg.Tagline = tagline.String
	}
	if timezone.Valid {
		cfg.Timezone = timezone.String
	}
	if notificationEmail.Valid {
		cfg.NotificationEmail = notificationEmail.String
	}
	if homepageEntityID != nil {
		cfg.HomepageEntityID = *homepageEntityID
	}
	if len(themeExtra) > 0 {
		cfg.ThemeExtra = jsontext.Value(themeExtra)
	}
	if len(postalAddress) > 0 {
		cfg.PostalAddress = jsontext.Value(postalAddress)
	}
	if cfg.SitemapNaming != "legacy" {
		cfg.SitemapNaming = "group"
	}
	cfg.BusinessProfile = jsontext.Value(businessProfile)
	cfg.LocaleProfiles = jsontext.Value(localeProfiles)
	if phone.Valid {
		cfg.Phone = phone.String
	}
	if businessHours.Valid {
		cfg.BusinessHours = businessHours.String
	}

	return cfg, nil
}

// LocaleSource is the locale reader every entity service wires into its URL
// registry (URLRegistry().SetLocales), so the server, the importers and the CLI
// agree on whether the site is multi-language and on the shared default.
func (s *Store) LocaleSource() func(context.Context) (*entity.LocaleSet, error) {
	return func(ctx context.Context) (*entity.LocaleSet, error) {
		cfg, err := s.Get(ctx)
		if errors.Is(err, ErrNotConfigured) {
			// No settings row means no locales were configured: a single-locale
			// site, which is a stable answer (unlike a failed read) and cacheable.
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		entries := make([]entity.LocaleEntry, len(cfg.Locales))
		for i, l := range cfg.Locales {
			entries[i] = entity.LocaleEntry{Tag: l.Tag, Segment: l.Segment, Name: l.Name, Hidden: l.Hidden, Countries: l.Countries}
		}
		set, err := entity.NewLocaleSet(cfg.Language, entries, cfg.PrefixAll, cfg.XDefaultLocale)
		if err != nil {
			s.logger.Warn("invalid locale settings; serving a single locale", "error", err)
			return nil, nil
		}
		return set, nil
	}
}
