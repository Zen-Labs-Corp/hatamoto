package media

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// ErrGatedOffSite is returned when a gated level is set on a site whose media files are
// served from another address, where the core cannot check access.
var ErrGatedOffSite = errors.New("media: files are served from another address; access levels need core-served media")

const (
	// accessIndexTTL is how long a snapshot is trusted without a change notification
	// (the backstop for a second process).
	accessIndexTTL = 30 * time.Second
	// accessRetryEvery bounds the refresh attempts of a clean snapshot past its TTL.
	accessRetryEvery = time.Second
)

// Gated is a media item that is not public.
type Gated struct {
	ID     uuid.UUID
	Access entity.Access
}

// gatedRow is one stored access row with the file paths of its item.
type gatedRow struct {
	ID          uuid.UUID
	Access      []byte
	StoragePath string
	Paths       []string // every stored key of the item: original and variants
}

type accessSnap struct {
	at     time.Time
	byPath map[string]Gated
	byStem map[string]Gated
	byID   map[uuid.UUID]Gated
}

// AccessIndex holds a snapshot of every gated media item, so a request for an
// ungated file is a map miss and runs no query. A nil *AccessIndex gates nothing.
type AccessIndex struct {
	load    func(ctx context.Context) ([]gatedRow, error)
	store   func(ctx context.Context, id uuid.UUID, access []byte) error // nil access deletes the row
	offSite bool
	now     func() time.Time

	snap  atomic.Pointer[accessSnap]
	dirty atomic.Bool

	mu      sync.Mutex
	lastTry time.Time
}

// NewAccessIndex returns an index over hatamoto_media_access. offSite is
// ServedOffSite of the configuration; a nil db gates nothing and refuses Set.
func NewAccessIndex(db *database.DB, offSite bool) *AccessIndex {
	x := &AccessIndex{offSite: offSite, now: time.Now}
	if db == nil {
		x.load = func(context.Context) ([]gatedRow, error) { return nil, nil }
		x.store = func(context.Context, uuid.UUID, []byte) error { return errors.New("media: no database") }
		return x
	}
	x.load = func(ctx context.Context) ([]gatedRow, error) { return loadGatedRows(ctx, db) }
	x.store = func(ctx context.Context, id uuid.UUID, acc []byte) error { return storeAccess(ctx, db, id, acc) }
	return x
}

func loadGatedRows(ctx context.Context, db *database.DB) ([]gatedRow, error) {
	conn, err := db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT a.media_id, a.access, m.storage_path, m.variants
		FROM hatamoto_media_access a JOIN hatamoto_media m ON m.id = a.media_id`)
	if err != nil {
		return nil, fmt.Errorf("failed to list gated media: %w", err)
	}
	defer rows.Close()
	var out []gatedRow
	for rows.Next() {
		var g gatedRow
		var variants []byte
		m := &Media{}
		if err := rows.Scan(&g.ID, &g.Access, &g.StoragePath, &variants); err != nil {
			return nil, fmt.Errorf("failed to scan gated media: %w", err)
		}
		m.StoragePath = g.StoragePath
		if err := m.UnmarshalVariants(variants); err != nil {
			return nil, fmt.Errorf("failed to unmarshal variants: %w", err)
		}
		g.Paths = MediaKeys([]*Media{m})
		out = append(out, g)
	}
	return out, rows.Err()
}

func storeAccess(ctx context.Context, db *database.DB, id uuid.UUID, acc []byte) error {
	conn, err := db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if acc == nil {
		_, err = conn.Exec(ctx, `DELETE FROM hatamoto_media_access WHERE media_id = $1`, id)
	} else {
		_, err = conn.Exec(ctx, `INSERT INTO hatamoto_media_access (media_id, access) VALUES ($1, $2)
			ON CONFLICT (media_id) DO UPDATE SET access = EXCLUDED.access, updated_at = now()`, id, acc)
	}
	if err != nil {
		return fmt.Errorf("failed to store media access: %w", err)
	}
	return nil
}

// stemOf is the path without its extension: "a/b/photo.jpg" -> "a/b/photo".
func stemOf(p string) string {
	return strings.TrimSuffix(p, path.Ext(p))
}

// FileStems returns the stem of a cleaned media path and, when its base name
// ends in "_<suffix>", the stem without it (see Lookup).
func FileStems(p string) (stem, parent string, hasParent bool) {
	stem = stemOf(p)
	parent, hasParent = stemWithoutSuffix(stem)
	return
}

// stemWithoutSuffix drops one trailing "_<suffix>" of the stem's base name
// ("a/photo_large" -> "a/photo"); ok is false when there is none.
func stemWithoutSuffix(stem string) (string, bool) {
	i := strings.LastIndexByte(stem, '_')
	if i <= strings.LastIndexByte(stem, '/')+1 {
		return "", false
	}
	return stem[:i], true
}

func buildSnap(rows []gatedRow, at time.Time) *accessSnap {
	s := &accessSnap{at: at, byPath: map[string]Gated{}, byStem: map[string]Gated{}, byID: map[uuid.UUID]Gated{}}
	for _, r := range rows {
		g := Gated{ID: r.ID, Access: entity.AccessOf(jsontext.Value(`{"access":` + string(r.Access) + `}`))}
		if !g.Access.Gated() { // a stored "public" row gates nothing
			continue
		}
		s.byID[r.ID] = g
		for _, p := range r.Paths {
			s.byPath[p] = g
		}
		if r.StoragePath != "" {
			s.byStem[stemOf(r.StoragePath)] = g
		}
	}
	return s
}

// snapshot returns the current snapshot, loading it when missing, dirty or
// past its TTL. Without a usable snapshot it returns the load error.
func (x *AccessIndex) snapshot(ctx context.Context) (*accessSnap, error) {
	if s := x.snap.Load(); s != nil && !x.dirty.Load() && x.now().Sub(s.at) < accessIndexTTL {
		return s, nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	s := x.snap.Load()
	now := x.now()
	if s != nil && !x.dirty.Load() {
		if now.Sub(s.at) < accessIndexTTL || now.Sub(x.lastTry) < accessRetryEvery {
			return s, nil
		}
	}
	x.lastTry = now
	wasDirty := x.dirty.Swap(false) // an Invalidate during the load sets it again
	rows, err := x.load(ctx)
	if err != nil {
		if s != nil && !wasDirty {
			return s, nil // a clean snapshot past its TTL stays, retried later
		}
		x.dirty.Store(true)
		return nil, err
	}
	ns := buildSnap(rows, x.now())
	x.snap.Store(ns)
	return ns, nil
}

// Invalidate marks the snapshot stale: the next lookup reloads it.
func (x *AccessIndex) Invalidate() {
	if x != nil {
		x.dirty.Store(true)
	}
}

// OffSite reports whether media files are served from another address.
func (x *AccessIndex) OffSite() bool { return x != nil && x.offSite }

// Lookup finds the gated item a /media/ path belongs to: the original, one of
// its variants, or a file with the stem of the original (variants regenerated
// without a change notification are named <stem>_<size><ext>). Over-gating a
// file that shares a stem is the safe direction. An error means the answer is
// unknown and the caller must fail closed.
func (x *AccessIndex) Lookup(ctx context.Context, rel string) (Gated, bool, error) {
	if x == nil {
		return Gated{}, false, nil
	}
	s, err := x.snapshot(ctx)
	if err != nil {
		return Gated{}, false, err
	}
	if len(s.byPath) == 0 {
		return Gated{}, false, nil
	}
	p := path.Clean(strings.TrimPrefix(rel, "/"))
	if g, ok := s.byPath[p]; ok {
		return g, true, nil
	}
	stem := stemOf(p)
	if g, ok := s.byStem[stem]; ok {
		return g, true, nil
	}
	if parent, ok := stemWithoutSuffix(stem); ok {
		if g, ok := s.byStem[parent]; ok {
			return g, true, nil
		}
	}
	return Gated{}, false, nil
}

// Get returns the access level of an item; public when it has no row.
func (x *AccessIndex) Get(ctx context.Context, id uuid.UUID) (entity.Access, error) {
	if x == nil {
		return entity.Access{Level: entity.LevelPublic}, nil
	}
	s, err := x.snapshot(ctx)
	if err != nil {
		return entity.Access{}, err
	}
	if g, ok := s.byID[id]; ok {
		return g.Access, nil
	}
	return entity.Access{Level: entity.LevelPublic}, nil
}

// Set stores the access level of an item (public removes the row) and
// invalidates the snapshot. A gated level on an off-site install is refused.
func (x *AccessIndex) Set(ctx context.Context, id uuid.UUID, acc entity.Access) error {
	if x == nil {
		return errors.New("media: access levels are not available")
	}
	raw, err := canonicalAccess(acc)
	if err != nil {
		return err
	}
	if acc.Level == entity.LevelPublic {
		raw = nil
	} else if x.offSite {
		return ErrGatedOffSite
	}
	if err := x.store(ctx, id, raw); err != nil {
		return err
	}
	x.Invalidate()
	return nil
}

func canonicalAccess(acc entity.Access) ([]byte, error) {
	var raw []byte
	if acc.Level == entity.LevelTiers {
		tiers, err := jsonx.Marshal(acc.Tiers)
		if err != nil {
			return nil, err
		}
		raw = []byte(`{"level":"tiers","tiers":` + string(tiers) + `}`)
	} else {
		raw = []byte(`{"level":` + strconv.Quote(string(acc.Level)) + `}`)
	}
	if err := entity.ValidateAccess(jsontext.Value(raw)); err != nil {
		return nil, err
	}
	return raw, nil
}

// GatedURL reports whether u ("/media/<rel>" or an absolute URL with that
// path) names a gated file. A lookup error counts as gated.
func (x *AccessIndex) GatedURL(ctx context.Context, u string) bool {
	if x == nil {
		return false
	}
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	rel, ok := strings.CutPrefix(pu.Path, "/media/")
	if !ok {
		return false
	}
	_, gated, err := x.Lookup(ctx, rel)
	return gated || err != nil
}

// ServedOffSite reports whether media files are served from an address other
// than the core's /media path. A base of "/media", or an absolute URL whose
// path is /media on the host of publicBase, is core-served; anything else,
// including an absolute URL with no publicBase, is off-site (the restrictive answer).
func ServedOffSite(mediaBase, publicBase string) bool {
	b := strings.TrimRight(mediaBase, "/")
	if b == "" || b == "/media" {
		return false
	}
	mu, err := url.Parse(b)
	if err != nil || mu.Host == "" || mu.Path != "/media" || publicBase == "" {
		return true
	}
	pu, err := url.Parse(publicBase)
	if err != nil || pu.Host == "" {
		return true
	}
	return !strings.EqualFold(mu.Host, pu.Host)
}
