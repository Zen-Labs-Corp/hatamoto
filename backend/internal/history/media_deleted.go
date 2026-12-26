package history

import (
	"context"
	"fmt"
	"time"

	"hatamoto.dev/core/internal/database"
)

// DeletedMediaPath is one stored path of a media item that no longer exists,
// with one span [From, To) during which the item had it. A Live row instead
// names a path of an existing item (no span).
type DeletedMediaPath struct {
	Path     string
	Original bool // storage_path, not a variant
	Live     bool // owned by a live media row; From and To are zero
	From, To time.Time
}

// DeletedMedia lists every path of every deleted media item (a media_meta
// object with no open state) that no live media row owns, followed by the
// paths of the live media rows (Live) so callers can tell them apart.
func (s *Store) DeletedMedia(ctx context.Context) ([]DeletedMediaPath, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("history deleted media: acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, `WITH gone AS (
		SELECT h.valid_from, h.valid_to, h.snapshot FROM hatamoto_history h
		WHERE h.kind = 'media_meta' AND h.valid_to IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM hatamoto_history o
		      WHERE o.kind = 'media_meta' AND o.object_id = h.object_id AND o.valid_to IS NULL)
	), p AS (
		SELECT g.snapshot->>'storage_path' AS path, true AS original, g.valid_from, g.valid_to FROM gone g
		UNION ALL
		SELECT v->>'path', false, g.valid_from, g.valid_to FROM gone g,
		  jsonb_array_elements(CASE WHEN jsonb_typeof(g.snapshot->'variants') = 'array'
		                            THEN g.snapshot->'variants' ELSE '[]'::jsonb END) v
	), live AS (
		SELECT storage_path AS path FROM hatamoto_media
		UNION
		SELECT v->>'path' FROM hatamoto_media m,
		  jsonb_array_elements(CASE WHEN jsonb_typeof(m.variants) = 'array' THEN m.variants ELSE '[]'::jsonb END) v
	)
	SELECT p.path, p.original, p.valid_from, p.valid_to FROM p
	WHERE p.path IS NOT NULL AND p.path <> ''
	  AND NOT EXISTS (SELECT 1 FROM live l WHERE l.path = p.path)`)
	if err != nil {
		return nil, fmt.Errorf("history deleted media: %w", err)
	}
	defer rows.Close()
	var out []DeletedMediaPath
	for rows.Next() {
		var d DeletedMediaPath
		if err := rows.Scan(&d.Path, &d.Original, &d.From, &d.To); err != nil {
			return nil, fmt.Errorf("history deleted media: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("history deleted media: %w", err)
	}
	rows.Close()

	live, err := conn.Query(ctx, `SELECT storage_path, true FROM hatamoto_media
		UNION ALL
		SELECT v->>'path', false FROM hatamoto_media m,
		  jsonb_array_elements(CASE WHEN jsonb_typeof(m.variants) = 'array' THEN m.variants ELSE '[]'::jsonb END) v`)
	if err != nil {
		return nil, fmt.Errorf("history live media: %w", err)
	}
	defer live.Close()
	for live.Next() {
		d := DeletedMediaPath{Live: true}
		var p *string
		if err := live.Scan(&p, &d.Original); err != nil {
			return nil, fmt.Errorf("history live media: %w", err)
		}
		if p == nil || *p == "" {
			continue
		}
		d.Path = *p
		out = append(out, d)
	}
	if err := live.Err(); err != nil {
		return nil, fmt.Errorf("history live media: %w", err)
	}
	return out, nil
}
