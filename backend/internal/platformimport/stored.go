package platformimport

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/wpimport"
)

// storedEntry finds the entity an earlier import wrote for p by its global
// import key, whatever the export file or ref was called then. nil means there
// is none yet. edited is true when the entity changed in Hatamoto after the
// importer last wrote it: the newest stamp over every ref of this source is
// compared with the entity's updated_at.
func (r *Runner) storedEntry(ctx context.Context, p *Post) (ent *entity.Entity, edited bool, err error) {
	pool := r.d.DB.Pool()
	var id uuid.UUID
	err = pool.QueryRow(ctx, `SELECT id FROM hatamoto_entities WHERE metadata ? 'import_key' AND metadata->>'import_key' = $1`,
		keyOf(r.exp.Source, p.Kind, p.ID)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	ent, err = r.d.Entities.GetEntity(ctx, id)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, false, nil // deleted in between: the import creates it again
	}
	if err != nil {
		return nil, false, err
	}
	var hash string
	err = pool.QueryRow(ctx, `SELECT hash FROM hatamoto_import_map
		WHERE kind = $1 AND target_id = $2 AND hash <> '' AND starts_with(source, $3)
		ORDER BY updated_at DESC LIMIT 1`, wpimport.KindEntity, ent.ID, r.exp.Source+":").Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return ent, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	was, perr := time.Parse(time.RFC3339Nano, hash)
	return ent, perr == nil && !ent.UpdatedAt.Equal(was), nil
}
