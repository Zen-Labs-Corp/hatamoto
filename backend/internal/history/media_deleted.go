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

// deletedMediaSQL lists the paths of deleted media items that no live row
// owns, then every path of the live rows (live = true, no span). The live CTE
// is referenced twice, so it is materialised and hatamoto_media is scanned once.
const deletedMediaSQL = `WITH live AS (
	SELECT x.path, x.original FROM hatamoto_media m
	CROSS JOIN LATERAL (
		SELECT m.storage_path, true
		UNION ALL
		SELECT v->>'path', false FROM jsonb_array_elements(
			CASE WHEN jsonb_typeof(m.variants) = 'array' THEN m.variants ELSE '[]'::jsonb END) v
	) x(path, original)
	WHERE x.path IS NOT NULL AND x.path <> ''
), gone AS (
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
)
SELECT p.path, p.original, false, p.valid_from, p.valid_to FROM p
WHERE p.path IS NOT NULL AND p.path <> ''
  AND NOT EXISTS (SELECT 1 FROM live l WHERE l.path = p.path)
UNION ALL
SELECT l.path, l.original, true, NULL::timestamptz, NULL::timestamptz FROM live l`

// DeletedMedia lists every path of every deleted media item (a media_meta
// object with no open state) that no live media row owns, together with the
// paths of the live media rows (Live) in the same result so callers can tell
// them apart.
func (s *Store) DeletedMedia(ctx context.Context) ([]DeletedMediaPath, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("history deleted media: acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, deletedMediaSQL)
	if err != nil {
		return nil, fmt.Errorf("history deleted media: %w", err)
	}
	defer rows.Close()
	var out []DeletedMediaPath
	for rows.Next() {
		var d DeletedMediaPath
		var from, to *time.Time
		if err := rows.Scan(&d.Path, &d.Original, &d.Live, &from, &to); err != nil {
			return nil, fmt.Errorf("history deleted media: %w", err)
		}
		if from != nil {
			d.From = *from
		}
		if to != nil {
			d.To = *to
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("history deleted media: %w", err)
	}
	return out, nil
}
