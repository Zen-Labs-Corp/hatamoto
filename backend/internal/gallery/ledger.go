package gallery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/jsonx"
)

// Status is the state of one build attempt in the ledger.
type Status string

// Build statuses.
const (
	StatusQueued    Status = "queued"
	StatusBuilt     Status = "built"
	StatusFailed    Status = "failed"
	StatusPublished Status = "published"
)

const (
	maxLogBytes      = 64 << 10
	defaultListLimit = 100
)

// BuildRow is one ledger row: a single build attempt of a theme version.
type BuildRow struct {
	ID          int64
	Theme       string
	Version     string
	Status      Status
	Reasons     []string
	Log         string
	Files       int
	Bytes       int64
	DurationMS  int
	CoreVersion string
	StartedAt   time.Time
	FinishedAt  *time.Time
	PublishedAt *time.Time
}

// ListFilter narrows Ledger.List. A zero Limit means the default of 100 rows.
type ListFilter struct {
	Theme      string
	FailedOnly bool
	Limit      int
}

// ErrNoBuiltRow is returned by Ledger.Published when the ledger has no built row for the version,
// for example because the build ran in CI without a site database and the folder was synced over.
var ErrNoBuiltRow = errors.New("no built row in the ledger")

// Ledger records builds. The backing can change (Postgres today); serving never reads it.
type Ledger interface {
	// Start inserts a queued row and returns its id.
	Start(ctx context.Context, theme, version, coreVersion string) (int64, error)
	// Finish stores the outcome (built or failed) with counts, reasons and log on row id.
	Finish(ctx context.Context, id int64, r BuildRow) error
	// Published marks the newest built row of the version published and demotes the theme's
	// other published rows to built, in one transaction.
	Published(ctx context.Context, theme, version string, at time.Time) error
	// List returns rows newest first.
	List(ctx context.Context, f ListFilter) ([]BuildRow, error)
}

// NopLedger is used when no site database is configured (CI, local runs): it records nothing.
type NopLedger struct{}

// Start implements Ledger.
func (NopLedger) Start(context.Context, string, string, string) (int64, error) { return 0, nil }

// Finish implements Ledger.
func (NopLedger) Finish(context.Context, int64, BuildRow) error { return nil }

// Published implements Ledger.
func (NopLedger) Published(context.Context, string, string, time.Time) error { return nil }

// List implements Ledger.
func (NopLedger) List(context.Context, ListFilter) ([]BuildRow, error) { return nil, nil }

// PGLedger is the Postgres ledger over hatamoto_gallery_builds.
type PGLedger struct{ pool *pgxpool.Pool }

// NewPGLedger returns a ledger on pool.
func NewPGLedger(pool *pgxpool.Pool) *PGLedger { return &PGLedger{pool: pool} }

// Start implements Ledger.
func (l *PGLedger) Start(ctx context.Context, theme, version, coreVersion string) (int64, error) {
	var id int64
	err := l.pool.QueryRow(ctx,
		`INSERT INTO hatamoto_gallery_builds (theme, version, status, core_version, started_at)
		 VALUES ($1, $2, 'queued', $3, $4) RETURNING id`,
		theme, version, coreVersion, time.Now().UTC()).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("gallery ledger start: %w", err)
	}
	return id, nil
}

// Finish implements Ledger.
func (l *PGLedger) Finish(ctx context.Context, id int64, r BuildRow) error {
	if r.Status != StatusBuilt && r.Status != StatusFailed {
		return fmt.Errorf("gallery ledger finish: status %q is not built or failed", r.Status)
	}
	reasons := r.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	raw, err := jsonx.Marshal(reasons)
	if err != nil {
		return fmt.Errorf("gallery ledger finish: %w", err)
	}
	// The column check caps the log at 65536 characters; bytes are a safe upper bound.
	log := r.Log
	// Truncation can cut a multi-byte rune, which Postgres would reject, so invalid bytes are dropped.
	if len(log) > maxLogBytes {
		log = log[:maxLogBytes]
	}
	tag, err := l.pool.Exec(ctx,
		`UPDATE hatamoto_gallery_builds
		    SET status = $2, reasons = $3, log = $4, files = $5, bytes = $6, duration_ms = $7, finished_at = $8
		  WHERE id = $1`,
		id, string(r.Status), raw, strings.ToValidUTF8(log, ""), r.Files, r.Bytes, r.DurationMS, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("gallery ledger finish: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("gallery ledger finish: no row with id %d", id)
	}
	return nil
}

// Published implements Ledger.
func (l *PGLedger) Published(ctx context.Context, theme, version string, at time.Time) error {
	tx, err := l.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("gallery ledger published: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`UPDATE hatamoto_gallery_builds SET status = 'built' WHERE theme = $1 AND status = 'published'`, theme); err != nil {
		return fmt.Errorf("gallery ledger published: %w", err)
	}
	// The demotion above may have touched the very row we promote again; the promotion runs after it.
	tag, err := tx.Exec(ctx,
		`UPDATE hatamoto_gallery_builds SET status = 'published', published_at = $3
		  WHERE id = (SELECT id FROM hatamoto_gallery_builds
		               WHERE theme = $1 AND version = $2 AND status = 'built'
		               ORDER BY started_at DESC, id DESC LIMIT 1)`,
		theme, version, at.UTC())
	if err != nil {
		return fmt.Errorf("gallery ledger published: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("gallery ledger published: %w for %s@%s", ErrNoBuiltRow, theme, version)
	}
	return tx.Commit(ctx)
}

// List implements Ledger. Failures are one query, filtered by status in SQL.
func (l *PGLedger) List(ctx context.Context, f ListFilter) ([]BuildRow, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	rows, err := l.pool.Query(ctx,
		`SELECT id, theme, version, status, reasons, log, files, bytes, duration_ms, core_version,
		        started_at, finished_at, published_at
		   FROM hatamoto_gallery_builds
		  WHERE ($1 = '' OR theme = $1) AND (NOT $2 OR status = 'failed')
		  ORDER BY started_at DESC, id DESC LIMIT $3`,
		f.Theme, f.FailedOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("gallery ledger list: %w", err)
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanRow)
}

func scanRow(row pgx.CollectableRow) (BuildRow, error) {
	var r BuildRow
	var status string
	var reasons []byte
	if err := row.Scan(&r.ID, &r.Theme, &r.Version, &status, &reasons, &r.Log, &r.Files, &r.Bytes,
		&r.DurationMS, &r.CoreVersion, &r.StartedAt, &r.FinishedAt, &r.PublishedAt); err != nil {
		return BuildRow{}, err
	}
	r.Status = Status(status)
	if err := jsonx.Unmarshal(reasons, &r.Reasons); err != nil {
		return BuildRow{}, fmt.Errorf("decode reasons: %w", err)
	}
	r.StartedAt = r.StartedAt.UTC()
	for _, t := range []**time.Time{&r.FinishedAt, &r.PublishedAt} {
		if *t != nil {
			u := (*t).UTC()
			*t = &u
		}
	}
	return r, nil
}
