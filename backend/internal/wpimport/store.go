package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/jsonx"
)

// Kinds of the id map.
const (
	KindEntity = "entity" // posts, pages and custom post types
	KindTerm   = "term"
	// KindTermID maps a WordPress term id ("category:3") to the term, for the
	// plain-permalink addresses that name a term by its id (/?cat=3).
	KindTermID   = "term_id"
	KindAuthor   = "author"
	KindMedia    = "media"
	KindMenu     = "menu"
	KindRedirect = "redirect"
	// KindRedirectRule is a rule from the old site's redirect plugin or found by
	// probing. It is its own kind because the redirects step deletes every
	// KindRedirect row it no longer wants; rules are never pruned.
	KindRedirectRule = "redirect_rule"
)

// Run statuses.
const (
	RunRunning   = "running"
	RunCompleted = "completed"
	RunFailed    = "failed"
	RunScanned   = "scanned"
)

// Run is one row of hatamoto_import_runs.
type Run struct {
	ID        uuid.UUID
	Source    string
	SourceRef string
	Status    string
	Phase     string
	Options   jsontext.Value
	Report    jsontext.Value
	Error     string
}

// Store persists runs and the source-id to Hatamoto-id map.
type Store struct {
	pool *pgxpool.Pool
	// source is the import source runs are recorded with.
	source string
	// ref scopes map rows to one source site ("wordpress:https://example.com").
	ref string
}

// NewSourceStore is NewStore for any import source: runs are recorded with
// source and the id map is scoped by "<source>:<ref>".
func NewSourceStore(pool *pgxpool.Pool, source, sourceRef string) *Store {
	return &Store{pool: pool, source: source,
		ref: source + ":" + strings.ToLower(strings.TrimRight(strings.TrimSpace(sourceRef), "/"))}
}

// NewStore returns a store for one WordPress site.
func NewStore(pool *pgxpool.Pool, sourceRef string) *Store {
	return NewSourceStore(pool, SourceName, sourceRef)
}

// Ref is the source reference runs and map rows of this store carry.
func (s *Store) Ref() string { return s.ref }

// StartRun records a new run. A WordPress run that is not a plain scan starts
// with undo enabled; a scan gets it when the run resumes it (ResumeRun).
func (s *Store) StartRun(ctx context.Context, status string, options any) (*Run, error) {
	opts, err := jsonx.Marshal(options)
	if err != nil {
		return nil, err
	}
	r := &Run{Source: s.source, SourceRef: s.ref, Status: status, Options: opts}
	err = s.pool.QueryRow(ctx, `INSERT INTO hatamoto_import_runs (source, source_ref, status, options, undo_state, undo_since)
		SELECT $1, $2, $3, $4, CASE WHEN $5 THEN 'ready' ELSE 'none' END, CASE WHEN $5 THEN now() END RETURNING id`,
		s.source, s.ref, status, opts, s.source == SourceName && status != RunScanned).Scan(&r.ID)
	return r, err
}

// GetRun loads a run; a run of another source site is an error.
func (s *Store) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	r := &Run{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT source, source_ref, status, phase, options, report, error FROM hatamoto_import_runs WHERE id = $1`, id).
		Scan(&r.Source, &r.SourceRef, &r.Status, &r.Phase, &r.Options, &r.Report, &r.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("import run %s not found", id)
	}
	return r, err
}

// ResumeRun marks a run running again. Resuming a scanned WordPress run (the
// wizard start) enables undo for it; a resumed run keeps the undo state it had,
// so a run from before undo existed stays without it.
func (s *Store) ResumeRun(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET
		undo_state = CASE WHEN status = 'scanned' AND source = $2 THEN 'ready' ELSE undo_state END,
		undo_since = CASE WHEN status = 'scanned' AND source = $2 THEN now() ELSE undo_since END,
		status = 'running', error = '', finished_at = NULL WHERE id = $1`, id, SourceName)
	return err
}

// RunNumber returns how many runs of this source, plain scans excluded, started
// up to and including the given one.
func (s *Store) RunNumber(ctx context.Context, id uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_import_runs WHERE source_ref = $1 AND status <> 'scanned'
		AND started_at <= (SELECT started_at FROM hatamoto_import_runs WHERE id = $2)`, s.ref, id).Scan(&n)
	return n, err
}

// SetPhase records the phase a run reached.
func (s *Store) SetPhase(ctx context.Context, id uuid.UUID, phase string) error {
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET phase = $2 WHERE id = $1`, id, phase)
	return err
}

// FinishRun stores the outcome of a run.
func (s *Store) FinishRun(ctx context.Context, id uuid.UUID, status string, report any, runErr error) error {
	rep, err := jsonx.Marshal(report)
	if err != nil {
		return err
	}
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
	}
	_, err = s.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET status = $2, report = $3, error = $4, finished_at = now() WHERE id = $1`, id, status, rep, msg)
	return err
}

// Lookup returns the Hatamoto id a source id was imported as.
func (s *Store) Lookup(ctx context.Context, kind, sourceID string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT target_id FROM hatamoto_import_map WHERE source = $1 AND kind = $2 AND source_id = $3`, s.ref, kind, sourceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// LookupWithHash is Lookup that also returns the stored hash, for callers that
// compare it with the current state of the target.
func (s *Store) LookupWithHash(ctx context.Context, kind, sourceID string) (uuid.UUID, string, bool, error) {
	var id uuid.UUID
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT target_id, hash FROM hatamoto_import_map WHERE source = $1 AND kind = $2 AND source_id = $3`, s.ref, kind, sourceID).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", false, nil
	}
	return id, hash, err == nil, err
}

// HasLayout reports whether the entity a source id was imported as holds a page
// doc written by the Divi import (node ids dv-N). One query, no attribute load.
func (s *Store) HasLayout(ctx context.Context, kind, sourceID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(e.attributes->'page_doc'->'nodes'->0->>'id' LIKE 'dv-%', false)
		FROM hatamoto_import_map m JOIN hatamoto_entities e ON e.id = m.target_id
		WHERE m.source = $1 AND m.kind = $2 AND m.source_id = $3`, s.ref, kind, sourceID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// LookupHash returns a target imported with the same content hash (media dedup).
func (s *Store) LookupHash(ctx context.Context, kind, hash string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT target_id FROM hatamoto_import_map WHERE source = $1 AND kind = $2 AND hash = $3 LIMIT 1`, s.ref, kind, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// Put records or updates a mapping.
func (s *Store) Put(ctx context.Context, run uuid.UUID, kind, sourceID string, target uuid.UUID, hash string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO hatamoto_import_map (source, kind, source_id, target_id, hash, run_id) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (source, kind, source_id) DO UPDATE SET target_id = EXCLUDED.target_id, hash = EXCLUDED.hash, run_id = EXCLUDED.run_id, updated_at = now()`,
		s.ref, kind, sourceID, target, hash, run)
	return err
}

// All returns every mapping of a kind (source id to target id).
func (s *Store) All(ctx context.Context, kind string) (map[string]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `SELECT source_id, target_id FROM hatamoto_import_map WHERE source = $1 AND kind = $2`, s.ref, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]uuid.UUID{}
	for rows.Next() {
		var k string
		var id uuid.UUID
		if err := rows.Scan(&k, &id); err != nil {
			return nil, err
		}
		out[k] = id
	}
	return out, rows.Err()
}

// Hashes returns the stored hash of every mapping of a kind (source id to hash).
func (s *Store) Hashes(ctx context.Context, kind string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT source_id, hash FROM hatamoto_import_map WHERE source = $1 AND kind = $2`, s.ref, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, h string
		if err := rows.Scan(&k, &h); err != nil {
			return nil, err
		}
		out[k] = h
	}
	return out, rows.Err()
}

// OtherCompletedRuns counts the completed runs of this source other than id.
func (s *Store) OtherCompletedRuns(ctx context.Context, id uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_import_runs WHERE source_ref = $1 AND status = $2 AND id <> $3`, s.ref, RunCompleted, id).Scan(&n)
	return n, err
}

// Delete forgets a mapping.
func (s *Store) Delete(ctx context.Context, kind, sourceID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1 AND kind = $2 AND source_id = $3`, s.ref, kind, sourceID)
	return err
}

// EditedEntities returns the source ids of imported entities that were changed
// in Hatamoto after the importer last wrote them: the hash of an entity row is
// the updated_at the importer left behind.
func (s *Store) EditedEntities(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.source_id, e.updated_at, m.hash FROM hatamoto_import_map m
		JOIN hatamoto_entities e ON e.id = m.target_id
		WHERE m.source = $1 AND m.kind = $2 AND m.hash <> ''`, s.ref, KindEntity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id, hash string
		var updated time.Time
		if err := rows.Scan(&id, &updated, &hash); err != nil {
			return nil, err
		}
		if was, err := time.Parse(time.RFC3339Nano, hash); err == nil && !updated.Equal(was) {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// PublishedEntity is an imported entity that is public now.
type PublishedEntity struct{ SourceID, Schema, Name string }

// PublishedEntities returns the imported entities of this source that are
// published, by name.
func (s *Store) PublishedEntities(ctx context.Context) ([]PublishedEntity, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.source_id, c.slug, e.name FROM hatamoto_import_map m
		JOIN hatamoto_entities e ON e.id = m.target_id
		JOIN hatamoto_entity_schemas c ON c.id = e.schema_id
		WHERE m.source = $1 AND m.kind = $2 AND e.status = 'published' AND e.variant_key IS NULL
		ORDER BY e.name, m.source_id`, s.ref, KindEntity)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PublishedEntity])
}

// DeletedEntities returns the source ids of imported entities that no longer
// exist or sit in Trash: the owner deleted them in Hatamoto after an import.
// The id map keeps the row (no foreign key), which is how a re-run knows.
func (s *Store) DeletedEntities(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.source_id FROM hatamoto_import_map m
		WHERE m.source = $1 AND m.kind = $2
		  AND NOT EXISTS (SELECT 1 FROM hatamoto_entities e WHERE e.id = m.target_id AND e.status <> 'trashed')`, s.ref, KindEntity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// stamp is the hash recorded for an entity row.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// AdoptLegacyKey keeps the import key of a multisite subsite that was imported
// while exports were read under their network's address: when this site's own
// address has no import runs yet, and the network address has runs of a site
// with this site's title, the site stays keyed by the network address, so a
// re-import updates the pages the earlier import made instead of adding a
// second copy of each. The title check keeps an import of the network's main
// site (same address, other content) from being taken for it.
func AdoptLegacyKey(ctx context.Context, pool *pgxpool.Pool, d *Dump) error {
	title := strings.TrimSpace(d.Site.Title)
	if d.Site.NetworkURL == "" || d.Site.KeyURL != "" || title == "" {
		return nil
	}
	var own, legacy bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM hatamoto_import_runs WHERE source_ref = $1),
		       EXISTS (SELECT 1 FROM hatamoto_import_runs WHERE source_ref = $2
		               AND COALESCE(report->'report'->'site'->>'Title', report->'site'->>'Title') = $3)`,
		NewStore(pool, d.Site.URL).Ref(), NewStore(pool, d.Site.NetworkURL).Ref(), title).Scan(&own, &legacy)
	if err != nil {
		return err
	}
	if !own && legacy {
		d.Site.KeyURL = d.Site.NetworkURL
	}
	return nil
}
