package entity

import (
	"context"
	"fmt"
)

// TrashedPublishedExists reports whether an entry in Trash that was published last lived at slug,
// under parentSlug when it is not empty, in one of schemaSlugs.
func (r *PostgresPublicRepository) TrashedPublishedExists(ctx context.Context, slug, parentSlug string, schemaSlugs []string) (bool, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to acquire connection: %w", err)
	}
	defer conn.Release()

	var ok bool
	err = conn.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM hatamoto_entities e
			JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
			WHERE e.status = 'trashed' AND e.trash_state->>'status' = 'published'
			  AND e.trash_state->>'slug' = $1 AND s.slug = ANY($2)
			  AND ($3 = '' OR EXISTS (SELECT 1 FROM hatamoto_entities p WHERE p.id = e.parent_id AND p.slug = $3)))`,
		slug, schemaSlugs, parentSlug).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("failed to look up a trashed entry: %w", err)
	}
	return ok, nil
}
