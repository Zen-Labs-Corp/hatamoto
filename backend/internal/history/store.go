package history

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/internal/database"
)

// Store reads (and prunes) the history table. The triggers own all writes.
type Store struct {
	db       *database.DB
	capYears func(context.Context) (*int, error) // nil: no cap applied to Start/Earliest
}

// WithRetention makes Start and Earliest report no time before the owner's cap
// (RetentionFloor): states before it may already be pruned. Call it once, at setup.
func (s *Store) WithRetention(capYears func(context.Context) (*int, error)) *Store {
	s.capYears = capYears
	return s
}

// floor clamps t to the cap floor when a cap is set.
func (s *Store) floor(ctx context.Context, t time.Time) (time.Time, error) {
	if s.capYears == nil {
		return t, nil
	}
	years, err := s.capYears(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("history retention: %w", err)
	}
	if f, capped := RetentionFloor(time.Now(), years); capped && f.After(t) {
		return f, nil
	}
	return t, nil
}

// NewStore returns a Store on db.
func NewStore(db *database.DB) *Store { return &Store{db: db} }

const versionCols = `id, kind, object_id, snapshot, op, valid_from, valid_to, changed_by, ended_by`

func scanVersion(row pgx.Row) (Version, error) {
	var v Version
	var kind string
	var snap []byte
	if err := row.Scan(&v.ID, &kind, &v.ObjectID, &snap, &v.Op, &v.ValidFrom, &v.ValidTo, &v.ChangedBy, &v.EndedBy); err != nil {
		return Version{}, err
	}
	v.Kind = Kind(kind)
	v.Snapshot = snap
	return v, nil
}

// AsOf returns the state of one object at the given time. It is strict: a time
// before the first recorded state yields ErrNotFound.
func (s *Store) AsOf(ctx context.Context, k Kind, objectID string, at time.Time) (*Version, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	v, err := scanVersion(conn.QueryRow(ctx, `SELECT `+versionCols+` FROM hatamoto_history
		WHERE kind = $1 AND object_id = $2 AND valid_from <= $3 AND (valid_to IS NULL OR valid_to > $3)
		ORDER BY valid_from DESC LIMIT 1`, string(k), objectID, at))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("history as of: %w", err)
	}
	return &v, nil
}

// AllAsOf returns the state of every object of a kind at the given time,
// ordered by object id.
func (s *Store) AllAsOf(ctx context.Context, k Kind, at time.Time) ([]Version, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, `SELECT `+versionCols+` FROM hatamoto_history
		WHERE kind = $1 AND valid_from <= $2 AND (valid_to IS NULL OR valid_to > $2)
		ORDER BY object_id`, string(k), at)
	if err != nil {
		return nil, fmt.Errorf("history all as of: %w", err)
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, fmt.Errorf("scan history: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// queryTime runs a single-row time query and releases the connection before
// returning, so no connection is held while the retention cap is read.
func (s *Store) queryTime(ctx context.Context, query string, args ...any) (*time.Time, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()
	var t *time.Time
	if err := conn.QueryRow(ctx, query, args...).Scan(&t); err != nil {
		return nil, err
	}
	return t, nil
}

// Start returns the earliest recorded time of a kind, or the cap floor when the
// Store has a cap and it is later; ok is false when the kind has no rows.
func (s *Store) Start(ctx context.Context, k Kind) (time.Time, bool, error) {
	t, err := s.queryTime(ctx, `SELECT min(valid_from) FROM hatamoto_history WHERE kind = $1`, string(k))
	if err != nil {
		return time.Time{}, false, fmt.Errorf("history start: %w", err)
	}
	if t == nil {
		return time.Time{}, false, nil
	}
	f, err := s.floor(ctx, *t)
	if err != nil {
		return time.Time{}, false, err
	}
	return f, true, nil
}

// Earliest is the first instant every kind has state: the latest baseline time (the
// baselines are taken by two migrations), or the first recorded time when no baseline
// row is left, or the cap floor when the Store has a cap and it is later. ok is
// false on an empty history.
func (s *Store) Earliest(ctx context.Context) (time.Time, bool, error) {
	t, err := s.queryTime(ctx, `SELECT coalesce(
		(SELECT max(valid_from) FROM hatamoto_history WHERE op = 'baseline'),
		(SELECT min(valid_from) FROM hatamoto_history))`)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("history earliest: %w", err)
	}
	if t == nil {
		return time.Time{}, false, nil
	}
	f, err := s.floor(ctx, *t)
	if err != nil {
		return time.Time{}, false, err
	}
	return f, true, nil
}

// Prune deletes states that ended before the given time, and the kept theme package
// versions created before it that no remaining theme_active state and no installed
// package uses, except the three newest versions of each theme, which always stay so
// a rollback finds something; it returns how many rows went. A zero time never prunes.
func (s *Store) Prune(ctx context.Context, before time.Time) (int64, error) {
	if before.IsZero() {
		return 0, nil
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return 0, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("prune history: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM hatamoto_history WHERE valid_to IS NOT NULL AND valid_to < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune history: %w", err)
	}
	n := tag.RowsAffected()
	// After the history delete, so references are computed on the surviving rows.
	tag, err = tx.Exec(ctx, `DELETE FROM hatamoto_package_versions v
		WHERE v.kind = 'theme' AND v.created_at < $1
		  AND NOT EXISTS (SELECT 1 FROM hatamoto_history h WHERE h.kind = $2
		                  AND h.snapshot->>'name' = v.name AND h.snapshot->>'sha256' = v.sha256)
		  AND NOT EXISTS (SELECT 1 FROM hatamoto_packages p WHERE p.kind = 'theme'
		                  AND p.name = v.name AND p.sha256 = v.sha256)
		  AND v.sha256 NOT IN (SELECT k.sha256 FROM hatamoto_package_versions k
		                       WHERE k.kind = v.kind AND k.name = v.name
		                       ORDER BY k.created_at DESC, k.sha256 DESC LIMIT 3)`, before, string(KindThemeActive))
	if err != nil {
		return 0, fmt.Errorf("prune theme versions: %w", err)
	}
	n += tag.RowsAffected()
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("prune history: %w", err)
	}
	return n, nil
}

// MediaReferenced reports whether any of keys (storage paths or file names)
// appears in recorded history other than the media item's own metadata, or in
// an entity version.
func (s *Store) MediaReferenced(ctx context.Context, mediaID string, keys []string) (bool, error) {
	var ks []string
	for _, k := range keys {
		if k != "" {
			ks = append(ks, k)
		}
	}
	if len(ks) == 0 {
		return false, nil
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return false, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return false, fmt.Errorf("history media referenced: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return mediaReferenced(ctx, tx, mediaID, ks)
}

// mediaReferencedSQL prefilters rows with LIKE on the bare text expression, which
// the trigram indexes serve ($3: one pattern per needle), then checks the exact
// keys ($2) with strpos: the index is lossy, every row holding a key holds that
// key's needle. Run inside mediaReferenced's transaction (seq scan off).
const mediaReferencedSQL = `SELECT
	EXISTS (SELECT 1 FROM hatamoto_history h
		WHERE NOT (h.kind = 'media_meta' AND h.object_id = $1)
		  AND (h.snapshot::text) LIKE ANY ($3::text[])
		  AND EXISTS (SELECT 1 FROM unnest($2::text[]) k WHERE strpos(h.snapshot::text, k) > 0))
	OR EXISTS (SELECT 1 FROM hatamoto_entity_versions v
		WHERE (v.attributes::text) LIKE ANY ($3::text[])
		  AND EXISTS (SELECT 1 FROM unnest($2::text[]) k WHERE strpos(v.attributes::text, k) > 0))`

// txQuerier is a transaction (or the test's rolled-back one).
type txQuerier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// likeContains is the LIKE pattern matching s literally anywhere in a text.
func likeContains(s string) string {
	return "%" + likeEscaper.Replace(s) + "%"
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// minNeedle: a shorter common prefix would match most rows, so the keys
// themselves are the needles then.
const minNeedle = 8

// mediaNeedles returns strings every row that holds one of keys must contain:
// mediaID when it is a key, and the longest common prefix of the other keys
// (cut back to valid UTF-8), or those keys themselves when the prefix is short.
func mediaNeedles(mediaID string, keys []string) []string {
	var needles, paths []string
	for _, k := range keys {
		if k == mediaID {
			if len(needles) == 0 {
				needles = append(needles, k)
			}
			continue
		}
		paths = append(paths, k)
	}
	if len(paths) == 0 {
		return needles
	}
	p := paths[0]
	for _, k := range paths[1:] {
		n := 0
		for n < len(p) && n < len(k) && p[n] == k[n] {
			n++
		}
		p = p[:n]
	}
	for !utf8.ValidString(p) {
		p = p[:len(p)-1]
	}
	if len(p) >= minNeedle {
		return append(needles, p)
	}
	return append(needles, paths...)
}

// mediaReferenced must run inside a transaction: the planner costs jsonb::text
// at almost nothing and would pick a seq scan over the trigram indexes, so the
// transaction turns seq scans off for this query only.
func mediaReferenced(ctx context.Context, tx txQuerier, mediaID string, keys []string) (bool, error) {
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		return false, fmt.Errorf("history media referenced: %w", err)
	}
	needles := mediaNeedles(mediaID, keys)
	patterns := make([]string, len(needles))
	for i, n := range needles {
		patterns[i] = likeContains(n)
	}
	var ok bool
	if err := tx.QueryRow(ctx, mediaReferencedSQL, mediaID, keys, patterns).Scan(&ok); err != nil {
		return false, fmt.Errorf("history media referenced: %w", err)
	}
	return ok, nil
}

// SetActor records the acting user for the rest of the transaction; the
// triggers read it. The setting is transaction-local.
func SetActor(ctx context.Context, tx database.Execer, id uuid.UUID) error {
	return database.SetActor(ctx, tx, id)
}
