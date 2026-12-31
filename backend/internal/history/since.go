package history

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Edit is one state that started after an instant, or a removal (Removed=true, Actor=EndedBy).
type Edit struct {
	Version
	Removed bool
	Actor   *uuid.UUID // ChangedBy for a new state, EndedBy for a removal
	At      time.Time  // ValidFrom, or ValidTo for a removal
}

// sinceSQL lists the states that started after $3 and the removals after $3
// (a closed row with no successor state), for one object and, when $4, for the
// menu items whose snapshot belongs to that menu. $1 kind, $2 object id.
const sinceSQL = `SELECT ` + versionCols + `, removed, actor, at FROM (
	(SELECT ` + versionCols + `, false AS removed, changed_by AS actor, valid_from AS at
	 FROM hatamoto_history
	 WHERE op <> 'baseline' AND valid_from > $3
	   AND ((kind = $1 AND object_id = $2)
	     OR ($4 AND kind = 'menu_item' AND snapshot->>'menu_id' = $2)))
	UNION ALL
	(SELECT ` + versionCols + `, true AS removed, ended_by AS actor, valid_to AS at
	 FROM hatamoto_history h
	 WHERE valid_to > $3
	   AND NOT EXISTS (SELECT 1 FROM hatamoto_history n
	                   WHERE n.kind = h.kind AND n.object_id = h.object_id AND n.valid_from = h.valid_to)
	   AND ((kind = $1 AND object_id = $2)
	     OR ($4 AND kind = 'menu_item' AND snapshot->>'menu_id' = $2)))
) e ORDER BY at, id`

// Since returns the edits of one object after at, oldest first. When withChildren is true and k is
// KindMenu, it also returns the edits of menu_item rows whose snapshot menu_id = objectID.
func (s *Store) Since(ctx context.Context, k Kind, objectID string, at time.Time, withChildren bool) ([]Edit, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, sinceSQL, string(k), objectID, at, withChildren && k == KindMenu)
	if err != nil {
		return nil, fmt.Errorf("history since: %w", err)
	}
	defer rows.Close()
	var out []Edit
	for rows.Next() {
		var e Edit
		var kind string
		var snap []byte
		if err := rows.Scan(&e.ID, &kind, &e.ObjectID, &snap, &e.Op, &e.ValidFrom, &e.ValidTo, &e.ChangedBy, &e.EndedBy,
			&e.Removed, &e.Actor, &e.At); err != nil {
			return nil, fmt.Errorf("scan history since: %w", err)
		}
		e.Kind = Kind(kind)
		e.Snapshot = snap
		out = append(out, e)
	}
	return out, rows.Err()
}

// ChildrenAsOf returns the menu_item versions of one menu at an instant, ordered by object id.
func (s *Store) ChildrenAsOf(ctx context.Context, menuID string, at time.Time) ([]Version, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, `SELECT `+versionCols+` FROM hatamoto_history
		WHERE kind = 'menu_item' AND snapshot->>'menu_id' = $1
		  AND valid_from <= $2 AND (valid_to IS NULL OR valid_to > $2)
		ORDER BY object_id`, menuID, at)
	if err != nil {
		return nil, fmt.Errorf("history children as of: %w", err)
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
