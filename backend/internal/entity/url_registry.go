package entity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/urlpattern"
)

// Built-in defaults applied to a schema whose settings carry no url_pattern.
// They reproduce the behaviour of a core install without any configuration:
// `page`-like schemas live at /{slug}, the post family at /blog/{slug}.
const (
	defaultURLPattern     = "/{slug}"
	defaultPostURLPattern = "/blog/{slug}"
	defaultPostArchive    = "/blog"
	defaultPostGroup      = "blog"
	miscSitemapGroup      = "misc"

	urlRegistryTTL = 60 * time.Second
)

// postFamilySlugs are the schema slugs that share the post defaults when they
// have no explicit settings. The first one present in the database owns the
// route; the others resolve to it as aliases.
var postFamilySlugs = []string{"post", "blog", "article", "blog_post"}

// SchemaLister is the slice of SchemaRepository the registry needs.
type SchemaLister interface {
	List(ctx context.Context) ([]*EntitySchema, error)
}

// SchemaURLConfig is the effective routing configuration of one schema
// (settings merged over the built-in defaults).
type SchemaURLConfig struct {
	SchemaSlug string
	Name       string
	// Aliases are extra schema slugs resolving to this schema.
	Aliases     []string
	Pattern     *urlpattern.Pattern
	ArchivePath string
	// SitemapGroup is the sitemap group the schema's entries belong to.
	SitemapGroup string
	Overrides    []SchemaURLOverride
	Sitemap      SchemaSitemapSettings
	SectionPages bool
	// ArchiveTitle and ArchiveDescription are the trimmed settings values;
	// empty when unset.
	ArchiveTitle       string
	ArchiveDescription string
	// ArchiveCrumbLabel is the trimmed archive_crumb_label setting.
	ArchiveCrumbLabel string
	// ArchiveLimit is the archive_limit setting: when > 0 the archive lists
	// that many entries without pagination.
	ArchiveLimit int
	// ArchiveGroups is the archive_groups setting; zero (disabled) when unset,
	// invalid or the schema has no archive path.
	ArchiveGroups ArchiveGroupsSettings
	// Explicit is true when the schema's settings supplied url_pattern.
	Explicit bool
	// LocaleNeutral is true when entries of the schema live in the shared
	// locale (their URLs never carry a locale prefix).
	LocaleNeutral bool
	// Feed is true when the type publishes <ArchivePath>/feed.xml and
	// atom.xml (settings.feed with a stored archive_path; the implicit post
	// archive does not count).
	Feed bool
}

// URLSnapshot is an immutable view of every schema's routing configuration.
//
// Locale: patterns have no language. The snapshot carries the install's
// LocaleSet (nil for a single-locale install) and Locate adds the locale
// prefix in front of the pattern's path; the default locale has none unless
// prefix-all is on, and shared content never does.
type URLSnapshot struct {
	router  *urlpattern.Router
	configs []*SchemaURLConfig
	byslug  map[string]*SchemaURLConfig
	// loc is the time zone {year}/{month}/{day} are read in: the site's
	// `timezone` setting, else UTC. Never nil.
	loc *time.Location
	// locales is the public locale set; nil on a single-locale install.
	locales *LocaleSet
	// degraded: the locale set or the trailing-slash setting could not be read,
	// so the snapshot may be wrong. Such a snapshot is never cached.
	degraded bool
	// slash: the site uses the slash form of public URLs (see Public).
	slash bool
}

// TrailingSlash reports whether the site uses the slash form of public URLs.
func (s *URLSnapshot) TrailingSlash() bool { return s != nil && s.slash }

// Public formats an on-site path for output (links, canonicals, sitemaps).
// It is never a match key: Locate and WithLocale keep the slashless form.
func (s *URLSnapshot) Public(p string) string {
	return urlpattern.PublicPath(p, s.TrailingSlash())
}

// Degraded reports a snapshot built while the locale settings were unreadable.
func (s *URLSnapshot) Degraded() bool { return s.degraded }

// Locales returns the public locale set. It is nil (and every method of a nil
// set is safe) on a single-locale install.
func (s *URLSnapshot) Locales() *LocaleSet { return s.locales }

// WithLocaleSet returns a copy of the snapshot that routes with locales (nil =
// single-locale). The schema routing is shared with the original.
func (s *URLSnapshot) WithLocaleSet(locales *LocaleSet) *URLSnapshot {
	c := *s
	c.locales, c.degraded = locales, false
	return &c
}

// WithLocale prefixes path with the locale segment of tag. The root path "/"
// becomes the bare segment ("/fr"). It returns path unchanged when tag has no
// prefix (single-locale install, default locale without prefix-all, shared).
func (s *URLSnapshot) WithLocale(tag, path string) string {
	prefix := s.locales.Prefix(tag)
	switch {
	case prefix == "":
		return path
	case path == "/":
		return prefix
	}
	return prefix + path
}

// Location is the time zone date URL tokens are rendered in.
func (s *URLSnapshot) Location() *time.Location {
	if s.loc == nil {
		return time.UTC
	}
	return s.loc
}

// Router returns the pattern router built from the schemas.
func (s *URLSnapshot) Router() *urlpattern.Router { return s.router }

// Configs returns every schema's configuration ordered by schema slug.
func (s *URLSnapshot) Configs() []*SchemaURLConfig { return s.configs }

// Config returns the configuration for a schema slug or alias.
func (s *URLSnapshot) Config(schemaSlug string) (*SchemaURLConfig, bool) {
	if c, ok := s.byslug[schemaSlug]; ok {
		return c, true
	}
	if own, ok := s.router.CanonicalSchema(schemaSlug); ok {
		c, ok := s.byslug[own]
		return c, ok
	}
	return nil, false
}

// PathIsLocaleNeutral reports whether path resolves only to locale-neutral
// schemas, so its URL never takes a locale prefix. A path nothing resolves to
// (or a nil snapshot) is not neutral.
func (s *URLSnapshot) PathIsLocaleNeutral(path string) bool {
	if s == nil || s.router == nil {
		return false
	}
	cands := s.router.Resolve(path)
	if len(cands) == 0 {
		return false
	}
	for _, c := range cands {
		cfg, ok := s.Config(c.SchemaSlug)
		if !ok || !cfg.LocaleNeutral {
			return false
		}
	}
	return true
}

// URLRegistry loads schema routing settings, caches the resulting router and
// is invalidated whenever a schema is created, updated or deleted. A short TTL
// bounds staleness for changes made by other processes.
type URLRegistry struct {
	lister SchemaLister
	logger *slog.Logger
	now    func() time.Time

	// timezone returns the site time zone name ("" or an unknown name: UTC).
	timezone func(context.Context) string
	// locales returns the public locale set (nil: single-locale install). An
	// error fails the snapshot build, so a failed read is never cached as a
	// one-locale site.
	locales func(context.Context) (*LocaleSet, error)
	// trailingSlash returns the site's trailing-slash setting; nil is off.
	trailingSlash func(context.Context) (bool, error)

	mu       sync.Mutex
	snap     *URLSnapshot
	loadedAt time.Time

	// flight shares one rebuild between concurrent callers; mu is never held
	// across the database reads.
	flight database.Flight[*URLSnapshot]
}

// SetTimezone installs the source of the site time zone used for date URL
// tokens. It takes effect when the snapshot next reloads (at most
// urlRegistryTTL), or at once after Invalidate.
func (r *URLRegistry) SetTimezone(fn func(context.Context) string) {
	r.flight.Forget()
	r.mu.Lock()
	r.timezone = fn
	r.snap = nil
	r.mu.Unlock()
}

// SetLocales installs the source of the public locale set that prefixes
// entity paths. Like SetTimezone it takes effect when the snapshot next
// reloads, or at once after Invalidate.
func (r *URLRegistry) SetLocales(fn func(context.Context) (*LocaleSet, error)) {
	r.flight.Forget()
	r.mu.Lock()
	r.locales = fn
	r.snap = nil
	r.mu.Unlock()
}

// SetTrailingSlash installs the source of the trailing-slash setting. Like
// SetLocales it takes effect when the snapshot next reloads, or at once after
// Invalidate.
func (r *URLRegistry) SetTrailingSlash(fn func(context.Context) (bool, error)) {
	r.flight.Forget()
	r.mu.Lock()
	r.trailingSlash = fn
	r.snap = nil
	r.mu.Unlock()
}

// NewURLRegistry creates a registry over lister. logger may be nil.
func NewURLRegistry(lister SchemaLister, logger *slog.Logger) *URLRegistry {
	if logger == nil {
		logger = slog.Default()
	}
	return &URLRegistry{lister: lister, logger: logger, now: time.Now}
}

// Invalidate drops the cached snapshot; the next call reloads.
func (r *URLRegistry) Invalidate() {
	r.flight.Forget()
	r.mu.Lock()
	r.snap = nil
	r.mu.Unlock()
}

// Snapshot returns the cached snapshot, reloading when missing or expired.
// Concurrent callers on a miss share one reload.
func (r *URLRegistry) Snapshot(ctx context.Context) (*URLSnapshot, error) {
	if src := contentsource.From(ctx); src != nil {
		return r.asOfSnapshot(ctx, src)
	}
	r.mu.Lock()
	if r.snap != nil && r.now().Sub(r.loadedAt) < urlRegistryTTL {
		snap := r.snap
		r.mu.Unlock()
		return snap, nil
	}
	r.mu.Unlock()
	return r.flight.DoCommit(ctx, r.build, r.store)
}

var errDegradedSnapshot = errors.New("url snapshot degraded")

// asOfSnapshot returns the snapshot built under src, kept by src for its
// lifetime. It never touches the live cache or flight. A degraded snapshot is
// served but not kept.
func (r *URLRegistry) asOfSnapshot(ctx context.Context, src contentsource.Source) (*URLSnapshot, error) {
	var degraded *URLSnapshot
	v, err := src.Memo("entity.url_snapshot", func() (any, error) {
		snap, err := r.build(ctx)
		if err != nil {
			return nil, err
		}
		if snap.degraded {
			degraded = snap
			return nil, errDegradedSnapshot
		}
		return snap, nil
	})
	if degraded != nil {
		return degraded, nil
	}
	if err != nil {
		return nil, err
	}
	return v.(*URLSnapshot), nil
}

// store caches a freshly built snapshot unless it is degraded. The flight
// skips it when the registry was invalidated while the build ran.
func (r *URLRegistry) store(snap *URLSnapshot) {
	if snap.degraded {
		return
	}
	r.mu.Lock()
	r.snap, r.loadedAt = snap, r.now()
	r.mu.Unlock()
}

// build reads the schemas, time zone and locales and assembles a snapshot.
func (r *URLRegistry) build(ctx context.Context) (*URLSnapshot, error) {
	r.mu.Lock()
	timezone, locales, trailingSlash := r.timezone, r.locales, r.trailingSlash
	r.mu.Unlock()

	schemas, err := r.lister.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("load schemas for url registry: %w", err)
	}
	snap, err := BuildURLSnapshot(schemas, r.logger)
	if err != nil {
		return nil, err
	}
	if timezone != nil {
		if name := strings.TrimSpace(timezone(ctx)); name != "" {
			if loc, err := time.LoadLocation(name); err == nil {
				snap.loc = loc
			} else {
				r.logger.Warn("unknown site timezone; date URLs use UTC", "timezone", name, "error", err)
			}
		}
	}
	if locales != nil {
		set, err := locales(ctx)
		if err != nil {
			// Serve the schemas' own routing, but do not cache it: the next
			// call re-reads the locales.
			r.logger.Error("url registry: locales unavailable; snapshot not cached", "error", err)
			snap.degraded = true
			return snap, nil
		}
		snap.locales = set
	}
	if trailingSlash != nil {
		on, err := trailingSlash(ctx)
		if err != nil {
			// Serve the slashless form, but do not cache it: the next call
			// re-reads the setting.
			r.logger.Error("url registry: trailing slash setting unavailable; snapshot not cached", "error", err)
			snap.degraded = true
			return snap, nil
		}
		snap.slash = on
	}
	return snap, nil
}

// URLFor renders the canonical path for an entity of schemaSlug (own slug or
// alias). The bool is false when no schema matches.
func (r *URLRegistry) URLFor(ctx context.Context, schemaSlug string, attrs map[string]string, v urlpattern.Vars) (string, bool, error) {
	snap, err := r.Snapshot(ctx)
	if err != nil {
		return "", false, err
	}
	return snap.router.URLFor(schemaSlug, attrs, v)
}

// BuildURLSnapshot merges schema settings over the defaults and builds the
// router. A schema whose stored settings are invalid is logged and routed with
// the defaults so one bad row cannot take the public site down.
func BuildURLSnapshot(schemas []*EntitySchema, logger *slog.Logger) (*URLSnapshot, error) {
	if logger == nil {
		logger = slog.Default()
	}
	sorted := append([]*EntitySchema(nil), schemas...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Slug < sorted[j].Slug })

	type parsed struct {
		schema *EntitySchema
		st     SchemaURLSettings
	}
	var all []parsed
	for _, s := range sorted {
		st, err := s.URLSettings()
		if err == nil {
			err = ValidateSchemaSettings(s.Settings)
		}
		if err != nil {
			logger.Error("invalid schema settings; using defaults", "schema", s.Slug, "error", err)
			st = SchemaURLSettings{}
		}
		all = append(all, parsed{s, st})
	}

	// The first post-family schema without an explicit pattern owns the shared
	// post defaults; the remaining family members become its aliases. Family
	// slugs that an explicit schema claims (as its own slug or an alias) are
	// left to that schema: they neither own nor become aliases of the default.
	familyOwner := ""
	present := map[string]bool{}
	claimed := map[string]bool{}
	for _, p := range all {
		if p.st.URLPattern == "" {
			present[p.schema.Slug] = true
			continue
		}
		claimed[p.schema.Slug] = true
		for _, a := range p.st.Aliases {
			claimed[a] = true
		}
	}
	var ownedFamily []string
	for _, slug := range postFamilySlugs {
		if claimed[slug] {
			continue
		}
		ownedFamily = append(ownedFamily, slug)
		if familyOwner == "" && present[slug] {
			familyOwner = slug
		}
	}

	snap := &URLSnapshot{byslug: map[string]*SchemaURLConfig{}, loc: time.UTC}
	var routes []urlpattern.SchemaRoute
	for _, p := range all {
		slug := p.schema.Slug
		if p.st.URLPattern == "" && isPostFamily(slug) && slug != familyOwner {
			continue // served through the owner's aliases
		}
		cfg := &SchemaURLConfig{
			SchemaSlug:         slug,
			Name:               p.schema.Name,
			Aliases:            p.st.Aliases,
			ArchivePath:        p.st.ArchivePath,
			Overrides:          p.st.Overrides,
			Sitemap:            p.st.Sitemap,
			SectionPages:       p.st.SectionPages,
			ArchiveTitle:       strings.TrimSpace(p.st.ArchiveTitle),
			ArchiveDescription: strings.TrimSpace(p.st.ArchiveDescription),
			ArchiveCrumbLabel:  strings.TrimSpace(p.st.ArchiveCrumbLabel),
			ArchiveLimit:       int(min(p.st.ArchiveLimit, MaxArchiveLimit)),
			Explicit:           p.st.URLPattern != "",
			LocaleNeutral:      p.st.IsLocaleNeutral(),
			Feed:               p.st.FeedOn(),
		}
		patternText := p.st.URLPattern
		group := p.st.SitemapGroup
		if patternText == "" {
			patternText = defaultURLPattern
			if slug == familyOwner {
				patternText = defaultPostURLPattern
				cfg.Aliases = appendMissing(cfg.Aliases, ownedFamily, slug)
				if cfg.ArchivePath == "" {
					cfg.ArchivePath = defaultPostArchive
				}
				if group == "" {
					group = defaultPostGroup
				}
			}
		}
		pat, err := urlpattern.Parse(patternText)
		if err != nil {
			return nil, fmt.Errorf("schema %q: %w", slug, err)
		}
		cfg.Pattern = pat
		if p.st.ArchiveGroups.Enabled() && cfg.ArchivePath != "" {
			cfg.ArchiveGroups = p.st.ArchiveGroups
		}
		cfg.SitemapGroup = effectiveGroup(pat, group)

		route := urlpattern.SchemaRoute{
			SchemaSlug:   slug,
			Aliases:      cfg.Aliases,
			Pattern:      patternText,
			SitemapGroup: cfg.SitemapGroup,
		}
		for i, o := range cfg.Overrides {
			op, err := urlpattern.Parse(o.URLPattern)
			if err != nil {
				return nil, fmt.Errorf("schema %q override %d: %w", slug, i, err)
			}
			cfg.Overrides[i].SitemapGroup = effectiveGroup(op, o.SitemapGroup)
			route.Overrides = append(route.Overrides, urlpattern.Override{
				Attribute:    o.Attribute,
				Equals:       o.Equals,
				Pattern:      o.URLPattern,
				SitemapGroup: cfg.Overrides[i].SitemapGroup,
			})
		}
		routes = append(routes, route)
		snap.configs = append(snap.configs, cfg)
		snap.byslug[slug] = cfg
	}

	router, err := urlpattern.NewRouter(routes)
	if err != nil {
		return nil, err
	}
	snap.router = router
	return snap, nil
}

// effectiveGroup resolves the sitemap group for a pattern: the configured
// group, else the first literal segment, else misc.
func effectiveGroup(p *urlpattern.Pattern, configured string) string {
	switch {
	case configured != "":
		return configured
	case p.FirstLiteral() != "":
		return p.FirstLiteral()
	}
	return miscSitemapGroup
}

func isPostFamily(slug string) bool {
	return slices.Contains(postFamilySlugs, slug)
}

// appendMissing appends each of extra (except self) not already in list.
func appendMissing(list, extra []string, self string) []string {
	have := map[string]bool{self: true}
	for _, s := range list {
		have[s] = true
	}
	out := append([]string(nil), list...)
	for _, s := range extra {
		if !have[s] {
			out = append(out, s)
			have[s] = true
		}
	}
	return out
}

// SectionPrefixes returns the first literal segment of every pattern (for example "post" for /post/{slug}). A page-like schema with
// SectionPages set serves a row whose slug equals such a prefix at /{slug}.
func (s *URLSnapshot) SectionPrefixes() map[string]bool {
	out := map[string]bool{}
	for _, c := range s.configs {
		if c.Pattern.FirstLiteral() != "" {
			out[c.Pattern.FirstLiteral()] = true
		}
	}
	return out
}

// SectionPageSchemas returns the schema slugs (own slug plus aliases) of every
// schema with SectionPages enabled.
func (s *URLSnapshot) SectionPageSchemas() []string {
	var out []string
	for _, c := range s.configs {
		if c.SectionPages {
			out = append(out, c.SchemaSlug)
			out = append(out, c.Aliases...)
		}
	}
	return out
}

// IsSectionPage reports whether an entity of schemaSlug with the given slug is
// a section landing page: its schema has SectionPages and the slug equals a
// section prefix.
func (s *URLSnapshot) IsSectionPage(schemaSlug, slug string) bool {
	c, ok := s.Config(schemaSlug)
	return ok && c.SectionPages && s.SectionPrefixes()[slug]
}

// OverrideAttributes returns the attribute names any schema override compares
// against (sorted, unique), i.e. the attributes a bulk listing must carry to
// pick each entity's pattern, plus the attributes an archive group page
// is built from.
func (s *URLSnapshot) OverrideAttributes() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range s.configs {
		for _, o := range c.Overrides {
			if !seen[o.Attribute] {
				seen[o.Attribute] = true
				out = append(out, o.Attribute)
			}
		}
		if c.ArchiveGroups.Enabled() {
			for _, a := range []string{c.ArchiveGroups.Attribute, c.ArchiveGroups.AnchorAttribute} {
				if a != "" && !seen[a] {
					seen[a] = true
					out = append(out, a)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// postConfig is the config of the schema that owns the post family routes.
func (s *URLSnapshot) postConfig() *SchemaURLConfig {
	for _, c := range s.configs {
		if isPostFamily(c.SchemaSlug) {
			return c
		}
	}
	return nil
}

// PostArchivePath is the post archive path of the site ("/blog" by default).
func (s *URLSnapshot) PostArchivePath() string {
	if c := s.postConfig(); c != nil && c.ArchivePath != "" {
		return c.ArchivePath
	}
	return defaultPostArchive
}

// HasPostArchive reports whether a page lists the posts at PostArchivePath: a
// post type with a URL pattern of its own has one only when it is set.
func (s *URLSnapshot) HasPostArchive() bool {
	c := s.postConfig()
	return c != nil && c.ArchivePath != ""
}

// PostPath is the canonical path of the post with the given slug, "" when the
// posts' URL pattern needs more than the slug (a date or a category).
func (s *URLSnapshot) PostPath(slug string) string {
	if c := s.postConfig(); c != nil {
		if loc, found, err := s.Locate(c.SchemaSlug, nil, urlpattern.Vars{Slug: slug}); err != nil {
			return ""
		} else if found {
			return loc.Path
		}
	}
	return defaultPostArchive + "/" + slug
}
