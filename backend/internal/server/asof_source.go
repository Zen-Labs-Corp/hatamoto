package server

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
)

const (
	asOfCommentsTable        = "hatamoto_comments"
	asOfCommentEntitiesTable = "hatamoto_comment_entities"
	defaultThemeKey          = "default"
)

// asOfTheme is the theme an as-of render uses; a theme history can supply the one active at T.
type asOfTheme struct {
	Layers   []fs.FS
	Settings map[string]any
	Key      string
	Note     string
	Info     *asOfThemeInfo // the theme for the notice; nil without a theme history
	Old      bool           // Layers are an old version: a failing page is retried in today's theme
	invalid  func(error)    // reports an Old version whose engine did not build (nil: nothing to report)
	// Transient is set when the theme was resolved under a failure that may pass: the source is cached briefly.
	Transient bool
}

// asOfSource is the content state of the site as of one past time. It implements
// contentsource.Source and owns the render engine of that state.
type asOfSource struct {
	requested  time.Time  // the time the viewer asked for
	at         time.Time  // what is shown: requested, but not before the history starts
	start      time.Time  // history start; zero when unknown
	prev, next *time.Time // adjacent change instants; nil when none
	rels       map[string]string
	tables     []string
	location   *time.Location // the site time zone for the notice; nil is UTC
	themeNote  string         // why the theme differs from the one active then, "" normally
	themeInfo  *asOfThemeInfo // the theme for the notice; nil without a theme history
	old        bool           // the engine is an old theme version
	transient  atomic.Bool    // a failure that may pass shaped this source: cached for asOfTransientTTL

	mu   sync.Mutex
	memo map[string]any

	engOnce     sync.Once
	engine      *render.Engine
	engErr      error
	buildEngine func(a *asOfSource) (*render.Engine, error)

	todayOnce  sync.Once
	today      *render.Engine
	todayErr   error
	buildToday func(a *asOfSource) (*render.Engine, error)
}

// newAsOfSource builds the source for requested; a time before start shows start.
func newAsOfSource(requested, start time.Time) *asOfSource {
	return newAsOfSourceWith(requested, start, nil)
}

// newAsOfSourceWith is newAsOfSource with the content tables' literal column defaults,
// which fill the columns a past snapshot predates.
func newAsOfSourceWith(requested, start time.Time, defs history.Defaults) *asOfSource {
	requested = requested.UTC()
	a := &asOfSource{requested: requested, at: requested, start: start, rels: map[string]string{}}
	if !start.IsZero() && requested.Before(start) {
		a.at = start.UTC()
	}
	for _, t := range history.Tables() {
		if rel, ok := history.RelationWith(t, a.at, defs); ok {
			a.rels[t] = rel
			a.tables = append(a.tables, t)
		}
	}
	a.rels[asOfCommentsTable] = visibleComments(a.at)
	a.rels[asOfCommentEntitiesTable] = commentEntitiesRelation(a.at)
	a.tables = append(a.tables, asOfCommentsTable, asOfCommentEntitiesTable)
	return a
}

// asOfLiteral is a UTC timestamptz literal built from a time.Time only (same form as
// the history relations).
func asOfLiteral(at time.Time) string {
	return `'` + at.UTC().Truncate(time.Microsecond).Format("2006-01-02T15:04:05.999999Z07:00") + `'::pg_catalog.timestamptz`
}

// visibleComments is the comments that existed and were approved by at. Comments have no
// history, so text and status are today's.
func visibleComments(at time.Time) string {
	lit := asOfLiteral(at)
	return `SELECT c.* FROM public.hatamoto_comments c WHERE c.created_at <= ` + lit +
		` AND coalesce(c.approved_at, c.created_at) <= ` + lit
}

// commentEntitiesRelation keeps the per-entity mode and recounts approved comments over
// the visible ones; nothing is pending in the past.
func commentEntitiesRelation(at time.Time) string {
	return `SELECT ce.entity_id, ce.mode, coalesce(x.n, 0)::integer AS comment_count, 0::integer AS pending_count, ce.updated_at` +
		` FROM public.hatamoto_comment_entities ce LEFT JOIN (SELECT v.entity_id, count(*) AS n FROM (` + visibleComments(at) +
		`) v WHERE v.status = 'approved' GROUP BY v.entity_id) x ON x.entity_id = ce.entity_id`
}

func (a *asOfSource) At() (time.Time, bool)    { return a.at, true }
func (a *asOfSource) ReadOnly() bool           { return true }
func (a *asOfSource) Relation(t string) string { return a.rels[t] }
func (a *asOfSource) Tables() []string         { return a.tables }

// Memo returns the value built for key; a failed build is not kept. Two racing first
// calls may both build; the first stored value wins.
func (a *asOfSource) Memo(key string, build func() (any, error)) (any, error) {
	a.mu.Lock()
	v, ok := a.memo[key]
	a.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if old, ok := a.memo[key]; ok {
		return old, nil
	}
	if a.memo == nil {
		a.memo = map[string]any{}
	}
	a.memo[key] = v
	return v, nil
}

// engineFor returns the render engine of this source, built on first use.
func (a *asOfSource) engineFor() (*render.Engine, error) {
	a.engOnce.Do(func() {
		if a.buildEngine == nil {
			a.engErr = fmt.Errorf("as-of source has no engine builder")
			return
		}
		a.engine, a.engErr = a.buildEngine(a)
		if a.engErr != nil {
			a.transient.Store(true)
		}
	})
	return a.engine, a.engErr
}

// degraded reports whether a failure that may pass shaped this source (it is rebuilt soon).
func (a *asOfSource) degraded() bool { return a.transient.Load() }

// clampPrev drops a previous change that lies before the history start (the viewer
// cannot step to a state that is not shown); a zero start keeps it.
func clampPrev(prev *time.Time, start time.Time) *time.Time {
	if prev != nil && !start.IsZero() && prev.Before(start) {
		return nil
	}
	return prev
}

// todayEngine is today's theme over this source's content, built on first use: the
// retry of a page that failed in an old theme version.
func (a *asOfSource) todayEngine() (pageRenderer, error) {
	a.todayOnce.Do(func() {
		if a.buildToday == nil {
			a.todayErr = fmt.Errorf("as-of source has no fallback engine builder")
			return
		}
		a.today, a.todayErr = a.buildToday(a)
		if a.todayErr != nil {
			a.transient.Store(true)
		}
	})
	if a.todayErr != nil {
		return nil, a.todayErr
	}
	return a.today, nil
}

// asOfSourceFor builds the source for requested: it reads where history starts (capped by
// the owner's retention) and prepares the engine builder for theme th.
func (s *Server) asOfSourceFor(ctx context.Context, requested time.Time, th asOfTheme) (*asOfSource, error) {
	var start time.Time
	var defs history.Defaults
	if s.db != nil {
		first, ok, err := history.NewStore(s.db).Earliest(ctx)
		if err != nil {
			return nil, err
		}
		if ok {
			start = first
		}
		if s.siteConfig != nil && !start.IsZero() {
			years, err := s.siteConfig.HistoryRetentionYears(ctx)
			if err != nil {
				return nil, err
			}
			if floor, capped := history.RetentionFloor(time.Now(), years); capped && floor.After(start) {
				start = floor
			}
		}
	}
	defsFailed := false
	if s.db != nil {
		var err error
		if defs, err = history.NewStore(s.db).LiteralDefaults(ctx); err != nil {
			// The past reads NULL for later columns, as before.
			s.logger.Warn("as-of: column defaults", "error", err)
			defs, defsFailed = nil, true
		}
	}
	a := newAsOfSourceWith(requested, start, defs)
	if th.Transient || defsFailed {
		a.transient.Store(true)
	}
	if s.db != nil {
		// A failure only hides the step links, never the page.
		prev, next, err := history.NewStore(s.db).Adjacent(ctx, a.at)
		if err != nil {
			s.logger.Warn("as-of: adjacent changes", "error", err)
			a.transient.Store(true)
		} else {
			a.prev, a.next = clampPrev(prev, start), next
		}
	}
	a.themeNote, a.themeInfo, a.old = th.Note, th.Info, th.Old
	if s.siteConfig != nil {
		if cfg := s.siteConfig.Cached(); cfg != nil && cfg.Timezone != "" {
			if loc, err := time.LoadLocation(cfg.Timezone); err == nil {
				a.location = loc
			}
		}
	}
	a.buildEngine = func(a *asOfSource) (*render.Engine, error) {
		eng, err := s.newAsOfEngine(a, th.Layers, th.Settings, th.Old)
		if err != nil && th.Old {
			// The old version does not load here: today's theme, as when the packages
			// cache already knew it (asOfThemeFromHistory). A lasting state the notice
			// shows, so no Info or Warn record.
			s.logger.Debug("as-of: theme version could not be loaded", "error", err)
			if th.invalid != nil {
				th.invalid(err)
			}
			info := asOfThemeInfo{Fallback: packages.FallbackInvalid} // a copy: th.Info is shared
			if th.Info != nil {
				info.Name, info.Version = th.Info.Name, th.Info.Version
			}
			a.old, a.themeInfo = false, &info
			a.themeNote = asOfThemeLine(&info)
			a.transient.Store(true) // rebuilt within asOfTransientTTL, from the cached invalid result
			if eng, err = a.buildToday(a); err == nil {
				return eng, nil
			}
		}
		if err != nil && th.Layers != nil {
			s.logger.Warn("as-of: theme engine failed, using the built-in theme", "error", err)
			a.themeNote = "Shown with the built-in theme: the theme could not be loaded."
			a.old, a.themeInfo = false, nil
			a.transient.Store(true) // retried within asOfTransientTTL, never pinned for asOfCacheTTL
			eng, err = s.newAsOfEngine(a, nil, nil, false)
		}
		return eng, err
	}
	a.buildToday = func(a *asOfSource) (*render.Engine, error) {
		bctx := context.WithoutCancel(ctx) // the source outlives this request
		th2, err := s.defaultThemeAt(bctx, a.at)
		if err != nil {
			return nil, err
		}
		return s.newAsOfEngine(a, th2.Layers, th2.Settings, false)
	}
	return a, nil
}

// newAsOfEngine compiles the theme data-bound to a. strict (an old theme version) returns
// the smoke-render error instead of serving the built-in theme, so the caller can report it.
func (s *Server) newAsOfEngine(a *asOfSource, layers []fs.FS, settings map[string]any, strict bool) (*render.Engine, error) {
	if s.asOf != nil && s.asOf.compiled != nil {
		s.asOf.compiled(strict)
	}
	ad := &renderData{s: s, src: a}
	return render.New(render.Options{
		Layers: layers, Settings: settings, Preview: true, Strict: strict,
		HeadFilter: pluginhost.HeadFilter(s.hooks), SiteGraphFilter: pluginhost.SiteGraphFilter(s.hooks),
		ExtSources: pluginhost.ExtSources(s.hooks), Data: ad, Refs: ad, Logger: s.logger,
	})
}

// --- per-gate cache and request lookup -----------------------------------------

const (
	asOfCacheSize    = 4
	asOfCacheTTL     = 10 * time.Minute
	asOfTransientTTL = 15 * time.Second // a source degraded by a failure that may pass

	// asOfSourceBuildTimeout bounds a shared source build; it runs detached from the request
	// that started it, so a cancelled request does not fail the others waiting on it.
	asOfSourceBuildTimeout = 30 * time.Second
)

type asOfCacheEntry struct {
	key   string
	src   *asOfSource
	added time.Time
}

// asOfCache is a small LRU of sources keyed by time and theme.
type asOfCache struct {
	mu      sync.Mutex
	entries []asOfCacheEntry // most recently used first
	now     func() time.Time
	flight  singleflight.Group // concurrent misses of one key share one build
	themes  asOfThemeMemo      // the theme resolved per time, for the asset requests of a page
}

// getOrBuild returns the cached source for key or builds it once; a failed build is not kept.
// build runs outside the cache lock.
func (c *asOfCache) getOrBuild(key string, build func() (*asOfSource, error)) (*asOfSource, error) {
	if src := c.get(key); src != nil {
		return src, nil
	}
	v, err, _ := c.flight.Do(key, func() (any, error) {
		if src := c.get(key); src != nil { // a build that finished while this call queued
			return src, nil
		}
		src, err := build()
		if err != nil {
			return nil, err
		}
		c.put(key, src)
		return src, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*asOfSource), nil
}

// get drops a degraded source after asOfTransientTTL. The flag matters most when the
// degraded and the healthy source share a key (a history read failed but the theme is
// today's), so it is not redundant with the key.
func (c *asOfCache) get(key string) *asOfSource {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for i, e := range c.entries {
		if e.key != key {
			continue
		}
		ttl := asOfCacheTTL
		if e.src.degraded() {
			ttl = asOfTransientTTL
		}
		if now.Sub(e.added) > ttl {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			return nil
		}
		copy(c.entries[1:i+1], c.entries[:i])
		c.entries[0] = e
		return e.src
	}
	return nil
}

func (c *asOfCache) put(key string, src *asOfSource) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == key {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append([]asOfCacheEntry{{key: key, src: src, added: c.now()}}, c.entries...)
	if len(c.entries) > asOfCacheSize {
		c.entries = c.entries[:asOfCacheSize]
	}
}

// theme returns the theme for at, resolved at most once per asOfThemeTTL.
func (g *asOfGate) theme(ctx context.Context, at time.Time) asOfTheme {
	if g.themeAt == nil {
		return asOfTheme{Key: defaultThemeKey}
	}
	if g.sources == nil {
		return g.resolveTheme(ctx, at)
	}
	return g.sources.themes.get(at, func() asOfTheme {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), asOfSourceBuildTimeout)
		defer cancel()
		return g.resolveTheme(bctx, at)
	})
}

// resolveTheme asks the theme hook; a failure falls back to the built-in theme with a note.
func (g *asOfGate) resolveTheme(ctx context.Context, at time.Time) asOfTheme {
	th, err := g.themeAt(ctx, at)
	if err != nil {
		return asOfTheme{Key: defaultThemeKey, Note: "Shown with the built-in theme: " + err.Error(), Transient: true}
	}
	return th
}

// requestSource returns the source of an as-of request: the cookie and session verify and
// the source is found or built. Any failure is (nil, false), never a live-looking as-of.
func (g *asOfGate) requestSource(r *http.Request) (*asOfSource, bool) {
	at, ok := g.verify(r)
	if !ok {
		return nil, false
	}
	ctx := r.Context()
	th := g.theme(ctx, at)
	key := strconv.FormatInt(at.UnixNano(), 10) + "|" + th.Key
	if g.sources == nil {
		return nil, false
	}
	if g.build == nil { // a cached source still serves; there is nothing to build with
		src := g.sources.get(key)
		return src, src != nil
	}
	src, err := g.sources.getOrBuild(key, func() (*asOfSource, error) {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), asOfSourceBuildTimeout)
		defer cancel()
		return g.build(bctx, at, th)
	})
	if err != nil {
		if g.logger != nil {
			g.logger.Warn("as-of: source unavailable", "error", err)
		}
		return nil, false
	}
	return src, true
}

// defaultThemeAt is the active theme now: there is no theme history yet.
func (s *Server) defaultThemeAt(ctx context.Context, _ time.Time) (asOfTheme, error) {
	if s.packages == nil {
		return asOfTheme{Key: defaultThemeKey}, nil
	}
	layers, settings, key, err := s.packages.ActiveThemeInputs(ctx)
	if err != nil {
		return asOfTheme{}, err
	}
	return asOfTheme{Layers: layers, Settings: settings, Key: key}, nil
}
