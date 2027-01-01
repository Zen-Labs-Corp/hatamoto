package refindex

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Store reads the index. Plain database queries: never under a content source.
type Store struct{ db *database.DB }

// NewStore returns a Store on db.
func NewStore(db *database.DB) *Store { return &Store{db: db} }

// UseView is one place an entry is used.
type UseView struct {
	Kind      string
	UserID    string
	FieldPath string
	Locale    string
	// Name is the entity name, the menu name or the theme name.
	Name string
	// Detail is the menu item label; the field path for entities and themes.
	Detail string
	// Status is the using entity's status; empty for menus and themes.
	Status string
	// EntityID is the using entity (kind entity).
	EntityID *uuid.UUID
}

// usageTargets maps each requested id ($1) to itself and its translation group.
// Keep the requested id even after deletion: usage rows can outlive a target.
// UNION avoids counting the requested member twice, or duplicate input ids.
const usageTargets = `WITH requested AS (
	SELECT DISTINCT unnest($1::uuid[]) AS id
), targets AS (
	SELECT id AS requested_id, id AS target_id FROM requested
	UNION
	SELECT q.id, sibling.id FROM requested q
	JOIN hatamoto_entities original ON original.id = q.id
	JOIN hatamoto_entities sibling ON sibling.translation_group = original.translation_group
) `

// liveUses selects the rows whose user still exists, joined to the user and
// the expanded targets; an entry's own use of itself is left out.
const liveUses = `
	FROM hatamoto_entry_refs r
	JOIN targets t ON t.target_id = r.target_entity_id
	LEFT JOIN hatamoto_entities e ON r.user_kind IN ('entity', 'embed') AND e.id = r.user_entity_id
	LEFT JOIN hatamoto_menus m ON r.user_kind = 'menu_item' AND m.id::text = r.user_id
	LEFT JOIN hatamoto_menu_items mi ON r.user_kind = 'menu_item' AND mi.id::text = r.field_path
	LEFT JOIN hatamoto_theme_settings ts ON r.user_kind = 'theme_setting' AND ts.theme = r.user_id
	WHERE (e.id IS NOT NULL OR m.id IS NOT NULL OR ts.theme IS NOT NULL)
	  AND r.user_entity_id IS DISTINCT FROM r.target_entity_id`

// Uses lists up to limit uses of target's translation group (users that still
// exist; an entry's own use of itself is left out) and the exact total.
func (s *Store) Uses(ctx context.Context, target uuid.UUID, limit int) ([]UseView, int, error) {
	ids := []uuid.UUID{target}
	var total int
	if err := s.db.Pool().QueryRow(ctx, usageTargets+`SELECT count(*) `+liveUses, ids).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count entry uses: %w", err)
	}
	if total == 0 || limit <= 0 {
		return nil, total, nil
	}
	rows, err := s.db.Pool().Query(ctx, usageTargets+`
		SELECT r.user_kind, r.user_id, r.field_path, r.locale,
		       COALESCE(e.name, m.name, ts.theme, ''),
		       CASE r.user_kind WHEN 'menu_item' THEN COALESCE(mi.label, '') ELSE r.field_path END,
		       COALESCE(e.status, ''), e.id
		`+liveUses+`
		ORDER BY CASE r.user_kind WHEN 'entity' THEN 0 WHEN 'embed' THEN 0 WHEN 'menu_item' THEN 1 ELSE 2 END,
		         COALESCE(e.name, m.name, ts.theme, ''), r.field_path, r.user_id
		LIMIT $2`, ids, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list entry uses: %w", err)
	}
	defer rows.Close()
	var out []UseView
	for rows.Next() {
		var u UseView
		if err := rows.Scan(&u.Kind, &u.UserID, &u.FieldPath, &u.Locale, &u.Name, &u.Detail, &u.Status, &u.EntityID); err != nil {
			return nil, 0, fmt.Errorf("failed to scan an entry use: %w", err)
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// CountByTargets returns the number of uses of each id's translation group
// (ids with none are absent from the map): one query, whatever len(ids).
func (s *Store) CountByTargets(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.Pool().Query(ctx, usageTargets+`SELECT t.requested_id, count(*) `+liveUses+` GROUP BY t.requested_id`, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to count entry uses: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("failed to scan an entry use count: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}

// UsersOf is what a purge needs: the distinct using entities of targets and
// their translation groups (group members themselves excluded) and whether a
// menu or theme setting uses any of them, in which case every page shows it.
func (s *Store) UsersOf(ctx context.Context, targets []uuid.UUID) (entityIDs []uuid.UUID, everyPage bool, err error) {
	if len(targets) == 0 {
		return nil, false, nil
	}
	rows, err := s.db.Pool().Query(ctx, usageTargets+`
		SELECT DISTINCT r.user_kind, e.id `+liveUses+` AND NOT (e.id IS NOT NULL AND e.id IN (SELECT target_id FROM targets))`, targets)
	if err != nil {
		return nil, false, fmt.Errorf("failed to list entry users: %w", err)
	}
	defer rows.Close()
	seen := map[uuid.UUID]bool{} // a page that references and embeds a target appears under two kinds
	for rows.Next() {
		var kind string
		var id *uuid.UUID
		if err := rows.Scan(&kind, &id); err != nil {
			return nil, false, fmt.Errorf("failed to scan an entry user: %w", err)
		}
		if id != nil {
			if !seen[*id] {
				seen[*id] = true
				entityIDs = append(entityIDs, *id)
			}
		} else {
			everyPage = true
		}
	}
	return entityIDs, everyPage, rows.Err()
}
