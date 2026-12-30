// Package previewpin stores the comments visitors pin on a preview site. A pin
// is review feedback on a private link, kept apart from public comments, and it
// is deleted with its preview site row.
package previewpin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

var (
	// ErrNotFound is returned for an unknown preview site or pin.
	ErrNotFound = errors.New("previewpin: not found")
	// ErrClosed is returned when the site is revoked, expired or has comments off.
	ErrClosed = errors.New("previewpin: comments closed")
	// ErrTooMany is returned when the site already has MaxOpen open pins.
	ErrTooMany = errors.New("previewpin: too many open pins")
)

// Bounds of a pin; the table CHECKs back them.
const (
	MaxOpen     = 200
	MaxBody     = 2000
	MaxName     = 100
	MaxPath     = 2048
	MaxSelector = 1024
)

// Pin is one stored pin.
type Pin struct {
	ID         uuid.UUID
	SiteID     uuid.UUID
	Seq        int
	PagePath   string
	Selector   string
	OffsetX    float64
	OffsetY    float64
	ViewportW  int
	Name       string
	Email      *string
	Body       string
	CreatedAt  time.Time
	ResolvedAt *time.Time
	ResolvedBy *uuid.UUID
}

// NewPin is the input of Create. The caller validates lengths.
type NewPin struct {
	SiteID    uuid.UUID
	PagePath  string
	Selector  string
	OffsetX   float64
	OffsetY   float64
	ViewportW int
	Name      string
	Email     *string
	Body      string
}

// Store persists pins in hatamoto_preview_pins.
type Store struct {
	db  *database.DB
	now func() time.Time
}

// New builds the store.
func New(db *database.DB) *Store { return &Store{db: db, now: time.Now} }

const pinColumns = `id, site_id, seq, page_path, selector, offset_x, offset_y, viewport_w,
	name, email, body, created_at, resolved_at, resolved_by`

func scan(row pgx.Row) (*Pin, error) {
	var p Pin
	err := row.Scan(&p.ID, &p.SiteID, &p.Seq, &p.PagePath, &p.Selector, &p.OffsetX, &p.OffsetY,
		&p.ViewportW, &p.Name, &p.Email, &p.Body, &p.CreatedAt, &p.ResolvedAt, &p.ResolvedBy)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func collect(rows pgx.Rows) ([]Pin, error) {
	defer rows.Close()
	var out []Pin
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// Mail is an immediate creator mail the store released: every open pin created
// since the previous stamp (Since, nil when the site was never mailed), so one
// mail also covers pins an unsent digest was holding. After a failed send, pass
// Since to MarkPending.
type Mail struct {
	Since     *time.Time
	Count     int
	FirstPage string
}

// Create stores a pin with the next seq of its site in one transaction that
// holds the site row lock, so seq and the open-pin cap are race-free. It also
// stamps the creator notification: the returned Mail is non-nil when the caller
// must mail the creator now (mailReady and no mail within the last hour);
// otherwise the site is left pending for the hourly digest.
func (s *Store) Create(ctx context.Context, p NewPin, mailReady bool) (pin *Pin, mail *Mail, err error) {
	now := s.now().UTC()
	err = database.InTx(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		var allow, active bool
		var prev *time.Time
		if err := tx.QueryRow(ctx, `
			SELECT allow_comments, revoked_at IS NULL AND expires_at > $2, last_notified_at
			  FROM hatamoto_preview_sites WHERE id = $1 FOR UPDATE`,
			p.SiteID, now).Scan(&allow, &active, &prev); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if !allow || !active {
			return ErrClosed
		}
		var open, maxSeq int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE resolved_at IS NULL), COALESCE(max(seq), 0)
			  FROM hatamoto_preview_pins WHERE site_id = $1`, p.SiteID).Scan(&open, &maxSeq); err != nil {
			return err
		}
		if open >= MaxOpen {
			return ErrTooMany
		}
		created, err := scan(tx.QueryRow(ctx, `
			INSERT INTO hatamoto_preview_pins
			       (site_id, seq, page_path, selector, offset_x, offset_y, viewport_w, name, email, body, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING `+pinColumns,
			p.SiteID, maxSeq+1, p.PagePath, p.Selector, p.OffsetX, p.OffsetY, p.ViewportW,
			p.Name, p.Email, p.Body, now))
		if err != nil {
			return err
		}
		pin = created
		send := mailReady && (prev == nil || !prev.After(now.Add(-time.Hour)))
		if !send {
			_, err := tx.Exec(ctx, `UPDATE hatamoto_preview_sites SET notify_pending = true WHERE id = $1`, p.SiteID)
			return err
		}
		m := &Mail{Since: prev}
		if err := tx.QueryRow(ctx, `
			SELECT count(*), COALESCE((array_agg(page_path ORDER BY seq))[1], '')
			  FROM hatamoto_preview_pins
			 WHERE site_id = $1 AND resolved_at IS NULL AND created_at > COALESCE($2::timestamptz, '-infinity')`,
			p.SiteID, prev).Scan(&m.Count, &m.FirstPage); err != nil {
			return err
		}
		mail = m
		_, err = tx.Exec(ctx, `UPDATE hatamoto_preview_sites SET last_notified_at = $2, notify_pending = false WHERE id = $1`, p.SiteID, now)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrClosed) || errors.Is(err, ErrTooMany) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("previewpin: create: %w", err)
	}
	return pin, mail, nil
}

// ListPage returns the open pins of one page, in seq order. A revoked or expired
// site, or one with comments off, returns ErrClosed (ErrNotFound if it is gone).
func (s *Store) ListPage(ctx context.Context, siteID uuid.UUID, path string) ([]Pin, error) {
	var allow, active bool
	if err := s.db.Pool().QueryRow(ctx, `
		SELECT allow_comments, revoked_at IS NULL AND expires_at > $2
		  FROM hatamoto_preview_sites WHERE id = $1`, siteID, s.now().UTC()).Scan(&allow, &active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("previewpin: list page: %w", err)
	}
	if !allow || !active {
		return nil, ErrClosed
	}
	rows, err := s.db.Pool().Query(ctx, `
		SELECT `+pinColumns+` FROM hatamoto_preview_pins
		 WHERE site_id = $1 AND page_path = $2 AND resolved_at IS NULL ORDER BY seq`, siteID, path)
	if err != nil {
		return nil, fmt.Errorf("previewpin: list page: %w", err)
	}
	return collect(rows)
}

// List returns the open or the resolved pins of a site, newest first.
func (s *Store) List(ctx context.Context, siteID uuid.UUID, resolved bool) ([]Pin, error) {
	rows, err := s.db.Pool().Query(ctx, `
		SELECT `+pinColumns+` FROM hatamoto_preview_pins
		 WHERE site_id = $1 AND (resolved_at IS NOT NULL) = $2 ORDER BY seq DESC`, siteID, resolved)
	if err != nil {
		return nil, fmt.Errorf("previewpin: list: %w", err)
	}
	return collect(rows)
}

// Counts returns how many pins of the site are open and resolved.
func (s *Store) Counts(ctx context.Context, siteID uuid.UUID) (open, resolved int, err error) {
	err = s.db.Pool().QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE resolved_at IS NULL), count(*) FILTER (WHERE resolved_at IS NOT NULL)
		  FROM hatamoto_preview_pins WHERE site_id = $1`, siteID).Scan(&open, &resolved)
	if err != nil {
		return 0, 0, fmt.Errorf("previewpin: counts: %w", err)
	}
	return open, resolved, nil
}

// Get returns one pin by id; ErrNotFound when there is none.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (*Pin, error) {
	p, err := scan(s.db.Pool().QueryRow(ctx, `SELECT `+pinColumns+` FROM hatamoto_preview_pins WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("previewpin: get: %w", err)
	}
	return p, nil
}

// Resolve marks an open pin of the site resolved; false when it was not open.
func (s *Store) Resolve(ctx context.Context, siteID, pinID, by uuid.UUID) (bool, error) {
	tag, err := s.db.Pool().Exec(ctx, `
		UPDATE hatamoto_preview_pins SET resolved_at = $3, resolved_by = $4
		 WHERE id = $2 AND site_id = $1 AND resolved_at IS NULL`, siteID, pinID, s.now().UTC(), by)
	if err != nil {
		return false, fmt.Errorf("previewpin: resolve: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// Reopen marks a resolved pin of the site open again; false when it was not resolved.
func (s *Store) Reopen(ctx context.Context, siteID, pinID uuid.UUID) (bool, error) {
	tag, err := s.db.Pool().Exec(ctx, `
		UPDATE hatamoto_preview_pins SET resolved_at = NULL, resolved_by = NULL
		 WHERE id = $2 AND site_id = $1 AND resolved_at IS NOT NULL`, siteID, pinID)
	if err != nil {
		return false, fmt.Errorf("previewpin: reopen: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// Site returns a preview site's name, whether it is still active (not revoked,
// not expired) and its expiry; ErrNotFound when there is no such site.
func (s *Store) Site(ctx context.Context, siteID uuid.UUID) (name string, active bool, expires time.Time, err error) {
	err = s.db.Pool().QueryRow(ctx, `
		SELECT name, revoked_at IS NULL AND expires_at > $2, expires_at
		  FROM hatamoto_preview_sites WHERE id = $1`, siteID, s.now().UTC()).Scan(&name, &active, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, time.Time{}, ErrNotFound
	}
	if err != nil {
		return "", false, time.Time{}, fmt.Errorf("previewpin: site: %w", err)
	}
	return name, active, expires, nil
}

// SetAllowComments turns pin comments on or off for a site.
func (s *Store) SetAllowComments(ctx context.Context, siteID uuid.UUID, on bool) error {
	tag, err := s.db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET allow_comments = $2 WHERE id = $1`, siteID, on)
	if err != nil {
		return fmt.Errorf("previewpin: allow comments: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
