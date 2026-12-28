// Package i18nstore keeps the owner overrides of public core strings
// (hatamoto_i18n_overrides) and serves them as a cached i18n resolver.
package i18nstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/i18n"
)

const (
	cacheTTL = time.Minute
	// maxMemo bounds the per-snapshot localizer memo: locale strings come from
	// configured routes, but a crafted path must not grow it without limit.
	maxMemo = 64
	// maxKeyLen is the string_id CHECK of the table.
	maxKeyLen = 140
	// reloadTimeout bounds one background pack load.
	reloadTimeout = time.Minute
)

// ErrInvalidLocale is returned by writes for a locale that is not a valid tag.
var ErrInvalidLocale = errors.New("i18n: invalid locale")

var errReadOnly = errors.New("i18n: store has no database")

// PackSource returns the public catalogs of the installed language packs.
type PackSource func(ctx context.Context) ([]*i18n.PackFile, error)

// Snapshot is one immutable load of the override table and the language packs.
type Snapshot struct {
	res  *i18n.Resolver
	memo sync.Map // locale string -> i18n.Localizer
	n    atomic.Int32

	admEnglish i18n.Localizer            // built-in English admin text
	admLoc     map[string]i18n.Localizer // locale with admin text -> localizer; nil when none
	admLocales []string                  // sorted keys of admLoc
	admRes     *i18n.Resolver            // admin resolver; nil when no admin packs
	admMemo    sync.Map                  // tag -> adminHit, misses included
	admN       atomic.Int32
}

// adminHit is a memoised AdminFor lookup for a tag without an exact admin pack.
type adminHit struct {
	l  i18n.Localizer
	ok bool
}

func newSnapshot(cat, adm *i18n.Catalog, ov i18n.Overrides, packs *i18n.Packs) *Snapshot {
	sn := &Snapshot{res: i18n.NewPackResolver(cat, ov, packs)}
	sn.admEnglish = i18n.NewResolver(adm, nil).For("en")
	if locs := packs.AdminLocales(); len(locs) > 0 {
		ar := i18n.NewAdminResolver(adm, packs)
		sn.admLoc = make(map[string]i18n.Localizer, len(locs))
		for _, l := range locs {
			sn.admLoc[l] = ar.For(l)
		}
		sn.admLocales = locs
		sn.admRes = ar
	}
	return sn
}

// AdminFor returns the admin localizer of pref when a pack has admin text for
// it (or its base language in the same script), else of def, else built-in
// English. An explicit "en" picks English unless a pack has admin text for
// "en" itself. A tag with no admin text (its
// pack was removed) is skipped without notice.
func (sn *Snapshot) AdminFor(pref, def string) i18n.Localizer {
	if sn.admLoc == nil {
		return sn.admEnglish // no admin packs: no lookup, no allocation
	}
	if l, ok := sn.adminTag(pref); ok {
		return l
	}
	if l, ok := sn.adminTag(def); ok {
		return l
	}
	return sn.admEnglish
}

// adminTag looks tag up as stored; stored tags are already normalized, so
// neither the exact hit nor "en" parses. Other tags are resolved once per
// snapshot (bounded by maxMemo).
func (sn *Snapshot) adminTag(tag string) (i18n.Localizer, bool) {
	if tag == "" {
		return i18n.Localizer{}, false
	}
	if l, ok := sn.admLoc[tag]; ok {
		return l, true
	}
	if tag == "en" {
		return sn.admEnglish, true
	}
	if h, ok := sn.admMemo.Load(tag); ok {
		hh := h.(adminHit)
		return hh.l, hh.ok
	}
	h := sn.adminMiss(tag)
	if sn.admN.Load() < maxMemo {
		if _, loaded := sn.admMemo.LoadOrStore(tag, h); !loaded {
			sn.admN.Add(1)
		}
	}
	return h.l, h.ok
}

// adminMiss resolves a tag with no exact admin pack: its normalized form, "en",
// or the base language in the same script (fr-CA -> fr; sr-Latn never -> sr).
func (sn *Snapshot) adminMiss(tag string) adminHit {
	norm, ok := i18n.NormalizeLocale(tag)
	if !ok {
		return adminHit{}
	}
	if l, ok := sn.admLoc[norm]; ok {
		return adminHit{l, true}
	}
	if norm == "en" {
		return adminHit{sn.admEnglish, true}
	}
	if l := sn.admRes.For(norm); l.Localized() {
		return adminHit{l, true}
	}
	return adminHit{}
}

// AdminLocales lists the locales with admin text, sorted (a copy). English is
// implicit.
func (sn *Snapshot) AdminLocales() []string { return slices.Clone(sn.admLocales) }

// Resolver returns the resolver behind the snapshot.
func (sn *Snapshot) Resolver() *i18n.Resolver { return sn.res }

// HasOverrides reports whether any valid owner override was loaded.
func (sn *Snapshot) HasOverrides() bool { return sn.res.HasOverrides() }

// Localized reports whether the snapshot holds owner or pack text.
func (sn *Snapshot) Localized() bool { return sn.res.Localized() }

// For returns the localizer of locale. With owner or pack text the result is
// memoised per locale string, so a warm call makes no allocation.
func (sn *Snapshot) For(locale string) i18n.Localizer {
	if !sn.res.Localized() {
		return sn.res.For(locale)
	}
	if l, ok := sn.memo.Load(locale); ok {
		return l.(i18n.Localizer)
	}
	l := sn.res.For(locale)
	if sn.n.Load() >= maxMemo {
		return l
	}
	if actual, loaded := sn.memo.LoadOrStore(locale, l); loaded {
		return actual.(i18n.Localizer)
	}
	sn.n.Add(1)
	return l
}

// Store reads and writes hatamoto_i18n_overrides behind a TTL cache.
type Store struct {
	db     *database.DB
	logger *slog.Logger
	cat    *i18n.Catalog
	adm    *i18n.Catalog // admin catalog; admin pack files are checked against it

	mu       sync.RWMutex
	snap     *Snapshot
	loadedAt time.Time
	static   bool
	english  *Snapshot // served when a load fails and no snapshot exists

	// Language packs: compiled on the first refresh after SetPacks or
	// InvalidatePacks, not on every TTL.
	packSrc  PackSource
	themeCat *i18n.Catalog
	packs    *i18n.Packs // last compiled; guarded by mu
	// packsLoaded: packs holds a first load (guarded by mu). Until then a
	// load compiles on the caller's flight; after, in the background.
	packsLoaded bool
	reloading   atomic.Bool
	onReloaded  func() // guarded by mu
	packsDirty  atomic.Bool
	// packGen counts pack changes (SetPacks, InvalidatePacks). A load commits
	// its packs only while the generation it started under is current.
	packGen atomic.Uint64

	flight database.Flight[*Snapshot]
	// loader overrides load; nil means load. A test seam.
	loader func(context.Context) (i18n.Overrides, error)
}

// New returns a store over db. It touches the database on the first Get only.
func New(db *database.DB, logger *slog.Logger, cat *i18n.Catalog) *Store {
	adm := i18n.Admin()
	return &Store{db: db, logger: logger, cat: cat, adm: adm, english: newSnapshot(cat, adm, nil, nil)}
}

// NewStatic returns a store with a fixed snapshot and no database. Writes fail.
func NewStatic(cat *i18n.Catalog, ov i18n.Overrides) *Store {
	return NewStaticPacks(cat, ov, nil)
}

// NewStaticPacks is NewStatic with compiled language packs (tests).
func NewStaticPacks(cat *i18n.Catalog, ov i18n.Overrides, packs *i18n.Packs) *Store {
	return newStatic(cat, i18n.Admin(), ov, packs)
}

// NewStaticAdmin is NewStaticPacks with an admin catalog of the caller's
// choosing and no overrides (tests; the shipped catalog is empty until the
// admin strings land).
func NewStaticAdmin(cat, adm *i18n.Catalog, packs *i18n.Packs) *Store {
	return newStatic(cat, adm, nil, packs)
}

func newStatic(cat, adm *i18n.Catalog, ov i18n.Overrides, packs *i18n.Packs) *Store {
	s := &Store{cat: cat, adm: adm, static: true, english: newSnapshot(cat, adm, nil, nil)}
	s.snap = newSnapshot(cat, adm, ov, packs)
	return s
}

// AdminLocalizer returns the admin localizer of pref, else of def, else
// English (see Snapshot.AdminFor).
func (s *Store) AdminLocalizer(ctx context.Context, pref, def string) i18n.Localizer {
	return s.Get(ctx).AdminFor(pref, def)
}

// AdminLocales lists the locales with admin text, sorted; English is implicit.
func (s *Store) AdminLocales(ctx context.Context) []string { return s.Get(ctx).AdminLocales() }

// SetPacks makes the store serve language packs from src, checked against the
// store's catalog and theme (nil: no theme.default strings). Call it before
// serving; the next Get loads them.
func (s *Store) SetPacks(src PackSource, theme *i18n.Catalog) {
	s.mu.Lock()
	s.packSrc, s.themeCat, s.packsLoaded = src, theme, false
	s.mu.Unlock()
	s.markPacksDirty()
	s.Invalidate()
}

// markPacksDirty records a pack change. The dirty flag is set before the
// generation moves, so a load that sees the old generation also sees the flag.
func (s *Store) markPacksDirty() {
	s.packsDirty.Store(true)
	s.packGen.Add(1)
}

// OnPacksReloaded sets fn to run each time a background reload put new packs
// in effect (the first load, at boot, does not call it): the owner purges what
// was rendered with the previous packs.
func (s *Store) OnPacksReloaded(fn func()) {
	s.mu.Lock()
	s.onReloaded = fn
	s.mu.Unlock()
}

// InvalidatePacks recompiles the packs in the background. Until they are in
// effect, Get keeps serving the previous ones. Before the first load it only
// marks them, and the first Get loads them.
func (s *Store) InvalidatePacks() {
	s.markPacksDirty()
	s.mu.RLock()
	loaded := s.packsLoaded
	s.mu.RUnlock()
	if loaded {
		s.reloadPacksAsync()
		return
	}
	s.Invalidate()
}

// Catalog returns the English catalog the store validates against.
func (s *Store) Catalog() *i18n.Catalog { return s.cat }

// Get returns the current snapshot, never nil: fresh, else the last one when a
// load fails, else an English-only snapshot.
func (s *Store) Get(ctx context.Context) *Snapshot {
	s.mu.RLock()
	if s.snap != nil && (s.static || time.Since(s.loadedAt) < cacheTTL) {
		sn := s.snap
		s.mu.RUnlock()
		return sn
	}
	s.mu.RUnlock()

	sn, err := s.flight.DoCommit(ctx, s.refresh, s.commit)
	if err == nil {
		return sn
	}
	s.mu.RLock()
	stale := s.snap
	s.mu.RUnlock()
	if stale != nil {
		return stale
	}
	return s.english
}

// refresh is the shared load: one run serves every concurrent caller, so the
// failure is logged once per flight.
func (s *Store) refresh(ctx context.Context) (*Snapshot, error) {
	load := s.loader
	if load == nil {
		load = s.load
	}
	ov, err := load(ctx)
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("i18n override load failed, serving the last snapshot", slog.String("error", err.Error()))
		}
		return nil, err
	}
	return newSnapshot(s.cat, s.adm, ov, s.loadPacks(ctx)), nil
}

// loadPacks returns the compiled packs for a snapshot. Only the first load,
// the one at boot, compiles on the caller's flight. Later changes compile in
// the background (reloadPacks), so a request never waits for them and keeps
// the previous packs until the new ones are swapped in.
func (s *Store) loadPacks(ctx context.Context) *i18n.Packs {
	s.mu.RLock()
	src, loaded, packs := s.packSrc, s.packsLoaded, s.packs
	s.mu.RUnlock()
	if src == nil || !s.packsDirty.Load() {
		return packs
	}
	if loaded {
		s.reloadPacksAsync() // a failed reload is retried by the next refresh
		return packs
	}
	packs, _ = s.compilePacks(ctx)
	return packs
}

// compilePacks reads and compiles the packs when they are dirty, and commits
// them. It returns the packs now in effect and whether it committed. A failed
// load, or one that a newer pack change overtook, keeps the previous packs and
// leaves them dirty; stale reports the second case (worth another run at once).
func (s *Store) compilePacks(ctx context.Context) (packs *i18n.Packs, outcome packOutcome) {
	s.mu.RLock()
	src, theme, packs := s.packSrc, s.themeCat, s.packs
	s.mu.RUnlock()
	gen := s.packGen.Load()
	if src == nil || !s.packsDirty.CompareAndSwap(true, false) {
		return packs, packKept
	}
	files, err := src(ctx)
	if err != nil {
		s.packsDirty.Store(true)
		if s.logger != nil {
			s.logger.Warn("i18n language pack load failed, serving the previous packs", slog.String("error", err.Error()))
		}
		return packs, packFailed
	}
	compiled := i18n.CompilePacksWith(s.cat, s.adm, theme, files)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.packGen.Load() != gen { // the files changed while this load ran: it is stale
		s.packsDirty.Store(true)
		return packs, packStale
	}
	s.packs, s.packsLoaded = compiled, true
	return compiled, packCommitted
}

type packOutcome int

const (
	packKept      packOutcome = iota // nothing to load
	packFailed                       // the source failed: retry on the next refresh
	packStale                        // a newer change overtook the load: run again
	packCommitted                    // the new packs are in effect
)

// reloadPacksAsync compiles changed packs off the request path, one worker at
// a time. When they are in effect it expires the snapshot, so the next Get
// builds one with them, and calls the OnPacksReloaded hook.
func (s *Store) reloadPacksAsync() {
	if !s.reloading.CompareAndSwap(false, true) {
		return
	}
	go func() {
		for {
			again := s.reloadPacks()
			s.reloading.Store(false)
			// A change that arrived while the worker was finishing found it busy.
			if !again || !s.packsDirty.Load() || !s.reloading.CompareAndSwap(false, true) {
				return
			}
		}
	}()
}

// reloadPacks runs compilePacks until it settles and reports whether another
// pass may help (not after a source failure: that waits for the next refresh).
func (s *Store) reloadPacks() (again bool) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), reloadTimeout)
		_, outcome := s.compilePacks(ctx)
		cancel()
		switch outcome {
		case packCommitted:
			s.Invalidate()
			s.mu.RLock()
			hook := s.onReloaded
			s.mu.RUnlock()
			if hook != nil {
				hook()
			}
			return true
		case packStale:
			continue
		case packFailed:
			return false
		}
		return true
	}
}

// commit records a fresh load; the flight skips it when Invalidate ran meanwhile.
func (s *Store) commit(sn *Snapshot) {
	s.mu.Lock()
	s.snap = sn
	s.loadedAt = time.Now()
	s.mu.Unlock()
}

// Invalidate forces the next Get to load again. Writes call it.
func (s *Store) Invalidate() {
	if s.static {
		return
	}
	s.flight.Forget()
	s.mu.Lock()
	s.loadedAt = time.Time{} // expire, but keep the snapshot as the stale fallback
	s.mu.Unlock()
}

func (s *Store) load(ctx context.Context) (i18n.Overrides, error) {
	if s.db == nil {
		return nil, errReadOnly
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT locale, string_id, text FROM hatamoto_i18n_overrides`)
	if err != nil {
		return nil, fmt.Errorf("load i18n overrides: %w", err)
	}
	defer rows.Close()
	ov := i18n.Overrides{}
	for rows.Next() {
		var locale, key, text string
		if err := rows.Scan(&locale, &key, &text); err != nil {
			return nil, fmt.Errorf("scan i18n override: %w", err)
		}
		if ov[locale] == nil {
			ov[locale] = map[string]string{}
		}
		ov[locale][key] = text
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load i18n overrides: %w", err)
	}
	return ov, nil
}

// Set validates and upserts one override. Nothing reaches the database when
// the locale, key or text is invalid.
func (s *Store) Set(ctx context.Context, locale, key, text string) error {
	norm, ok := i18n.NormalizeLocale(locale)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidLocale, locale)
	}
	if err := s.cat.CheckOverride(key, text); err != nil {
		return err
	}
	if err := s.writable(); err != nil {
		return err
	}
	if err := s.exec(ctx, `
		INSERT INTO hatamoto_i18n_overrides (locale, string_id, text) VALUES ($1, $2, $3)
		ON CONFLICT (locale, string_id) DO UPDATE SET text = EXCLUDED.text, updated_at = now()`,
		norm, key, text); err != nil {
		return fmt.Errorf("save i18n override: %w", err)
	}
	s.Invalidate()
	return nil
}

// SetMany validates every row, then upserts them all in one transaction.
// Nothing reaches the database when any row is invalid.
func (s *Store) SetMany(ctx context.Context, locale string, rows map[string]string) error {
	return s.Apply(ctx, locale, rows, nil)
}

// Apply validates set, then in one transaction deletes the clear keys and
// upserts the set rows of one locale. Nothing is written when any set row is
// invalid or a key is in both. Clear keys are not checked against the catalog,
// so rows of IDs a newer core removed can still be deleted.
func (s *Store) Apply(ctx context.Context, locale string, set map[string]string, clear []string) error {
	norm, ok := i18n.NormalizeLocale(locale)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidLocale, locale)
	}
	keys := slices.Sorted(maps.Keys(set))
	var errs []error
	for _, k := range keys {
		if err := s.cat.CheckOverride(k, set[k]); err != nil {
			errs = append(errs, err)
		}
	}
	for _, k := range clear {
		if _, both := set[k]; both {
			errs = append(errs, fmt.Errorf("%s: set and cleared at once", k))
		}
		if k == "" || len(k) > maxKeyLen {
			errs = append(errs, fmt.Errorf("invalid key %q", k))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	if len(keys) == 0 && len(clear) == 0 {
		return nil
	}
	if err := s.writable(); err != nil {
		return err
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()
	err = database.InTx(ctx, conn, func(tx pgx.Tx) error {
		if len(clear) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_i18n_overrides WHERE locale = $1 AND string_id = ANY($2)`, norm, clear); err != nil {
				return err
			}
		}
		for _, k := range keys {
			if _, err := tx.Exec(ctx, `
				INSERT INTO hatamoto_i18n_overrides (locale, string_id, text) VALUES ($1, $2, $3)
				ON CONFLICT (locale, string_id) DO UPDATE SET text = EXCLUDED.text, updated_at = now()`,
				norm, k, set[k]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save i18n overrides: %w", err)
	}
	s.Invalidate()
	return nil
}

// Delete removes one override; a missing row is not an error.
func (s *Store) Delete(ctx context.Context, locale, key string) error {
	norm, ok := i18n.NormalizeLocale(locale)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidLocale, locale)
	}
	if err := s.writable(); err != nil {
		return err
	}
	if err := s.exec(ctx, `DELETE FROM hatamoto_i18n_overrides WHERE locale = $1 AND string_id = $2`, norm, key); err != nil {
		return fmt.Errorf("delete i18n override: %w", err)
	}
	s.Invalidate()
	return nil
}

// List returns key -> text of the stored rows of one locale, read straight
// from the database (no catalog filtering, no cache).
func (s *Store) List(ctx context.Context, locale string) (map[string]string, error) {
	norm, ok := i18n.NormalizeLocale(locale)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidLocale, locale)
	}
	if err := s.writable(); err != nil {
		return nil, err
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT string_id, text FROM hatamoto_i18n_overrides WHERE locale = $1`, norm)
	if err != nil {
		return nil, fmt.Errorf("list i18n overrides: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, text string
		if err := rows.Scan(&key, &text); err != nil {
			return nil, fmt.Errorf("scan i18n override: %w", err)
		}
		out[key] = text
	}
	return out, rows.Err()
}

func (s *Store) writable() error {
	if s.static || s.db == nil {
		return errReadOnly
	}
	return nil
}

func (s *Store) exec(ctx context.Context, sql string, args ...any) error {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()
	_, err = database.ExecAs(ctx, conn, sql, args...)
	return err
}
