package previewpin

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Due is one preview site whose creator is owed a digest mail.
type Due struct {
	SiteID    uuid.UUID
	Name      string
	CreatedBy *uuid.UUID
	NewPins   int
	FirstPage string
}

// MarkPending re-queues a site for the digest, after a failed immediate mail. It
// moves last_notified_at back to since (Mail.Since), so the digest counts the
// pins the failed mail covered; nil since clears the stamp.
func (s *Store) MarkPending(ctx context.Context, siteID uuid.UUID, since *time.Time) error {
	if _, err := s.db.Pool().Exec(ctx, `
		UPDATE hatamoto_preview_sites
		   SET notify_pending = true,
		       last_notified_at = CASE WHEN $2::timestamptz IS NULL THEN NULL
		                               ELSE LEAST(last_notified_at, $2::timestamptz) END
		 WHERE id = $1`, siteID, since); err != nil {
		return fmt.Errorf("previewpin: mark pending: %w", err)
	}
	return nil
}

// ClaimDigest claims every active site that is pending and was last mailed more
// than an hour ago, and stamps it in the same statement, so two replicas never
// both send. Sites with NewPins == 0 are returned too; the caller skips the mail.
func (s *Store) ClaimDigest(ctx context.Context) ([]Due, error) {
	rows, err := s.db.Pool().Query(ctx, `
		WITH due AS (
		  SELECT id, last_notified_at AS prev FROM hatamoto_preview_sites
		   WHERE notify_pending AND revoked_at IS NULL AND expires_at > $1
		     AND (last_notified_at IS NULL OR last_notified_at <= $1 - interval '1 hour')
		   FOR UPDATE SKIP LOCKED)
		UPDATE hatamoto_preview_sites s SET notify_pending = false, last_notified_at = $1
		  FROM due WHERE s.id = due.id
		RETURNING s.id, s.name, s.created_by,
		  (SELECT count(*) FROM hatamoto_preview_pins p
		    WHERE p.site_id = s.id AND p.created_at > COALESCE(due.prev, '-infinity')),
		  COALESCE((SELECT p.page_path FROM hatamoto_preview_pins p
		    WHERE p.site_id = s.id AND p.created_at > COALESCE(due.prev, '-infinity')
		    ORDER BY p.seq LIMIT 1), '')`, s.now().UTC())
	if err != nil {
		return nil, fmt.Errorf("previewpin: claim digest: %w", err)
	}
	defer rows.Close()
	var out []Due
	for rows.Next() {
		var d Due
		if err := rows.Scan(&d.SiteID, &d.Name, &d.CreatedBy, &d.NewPins, &d.FirstPage); err != nil {
			return nil, fmt.Errorf("previewpin: claim digest: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
