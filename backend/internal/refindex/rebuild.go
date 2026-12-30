package refindex

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

const rebuildBatch = 500

// Stats is what one Rebuild did.
type Stats struct {
	Entities, Menus, Themes, Rows int
	// Skipped is true when another rebuild held the lock.
	Skipped bool
}

// Rebuild recomputes the whole table from the stored rows: entities in keyset
// batches (one transaction each), then every menu, then every theme, then the
// rows whose user is gone. It never empties the table first, so the editors keep
// showing uses while it runs. Safe to run twice and while the site is in use; a
// second concurrent run returns Skipped.
func Rebuild(ctx context.Context, db *database.DB) (Stats, error) {
	var st Stats
	conn, err := db.GetConn(ctx)
	if err != nil {
		return st, fmt.Errorf("failed to get a connection for the ref rebuild: %w", err)
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('hatamoto_entry_refs_rebuild'))`).Scan(&locked); err != nil {
		return st, fmt.Errorf("failed to lock the ref rebuild: %w", err)
	}
	if !locked {
		st.Skipped = true
		return st, nil
	}
	defer func() {
		// Not the request ctx: it may be cancelled, and the lock must not outlive the run.
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('hatamoto_entry_refs_rebuild'))`)
	}()

	pool := db.Pool()
	last := uuid.Nil
	for {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		ids, err := nextEntityBatch(ctx, db, last)
		if err != nil {
			return st, err
		}
		if len(ids) == 0 {
			break
		}
		if err := database.InTx(ctx, pool, func(tx pgx.Tx) error { return SyncEntitiesTx(ctx, tx, ids...) }); err != nil {
			return st, fmt.Errorf("failed to rebuild entity refs: %w", err)
		}
		st.Entities += len(ids)
		last = ids[len(ids)-1]
	}

	if err := database.InTx(ctx, pool, func(tx pgx.Tx) error {
		menus, err := stringsOf(ctx, tx, `SELECT id::text FROM hatamoto_menus ORDER BY id`)
		if err != nil {
			return err
		}
		for _, m := range menus {
			id, err := uuid.Parse(m)
			if err != nil {
				continue
			}
			if err := SyncMenuTx(ctx, tx, id); err != nil {
				return err
			}
		}
		st.Menus = len(menus)
		return nil
	}); err != nil {
		return st, fmt.Errorf("failed to rebuild menu refs: %w", err)
	}

	if err := database.InTx(ctx, pool, func(tx pgx.Tx) error {
		themes, err := stringsOf(ctx, tx, `SELECT theme FROM hatamoto_theme_settings ORDER BY theme`)
		if err != nil {
			return err
		}
		for _, th := range themes {
			if err := SyncThemeTx(ctx, tx, th); err != nil {
				return err
			}
		}
		st.Themes = len(themes)
		return nil
	}); err != nil {
		return st, fmt.Errorf("failed to rebuild theme refs: %w", err)
	}

	if _, err := pool.Exec(ctx, `
		DELETE FROM hatamoto_entry_refs r WHERE
		  (r.user_kind = 'menu_item' AND NOT EXISTS (SELECT 1 FROM hatamoto_menus m WHERE m.id::text = r.user_id))
		  OR (r.user_kind = 'theme_setting' AND NOT EXISTS (SELECT 1 FROM hatamoto_theme_settings t WHERE t.theme = r.user_id))
		  OR (r.user_kind IN ('entity', 'embed') AND r.user_entity_id IS NULL)`); err != nil {
		return st, fmt.Errorf("failed to drop orphan refs: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_entry_refs`).Scan(&st.Rows); err != nil {
		return st, fmt.Errorf("failed to count refs: %w", err)
	}
	return st, nil
}

// nextEntityBatch is the ids after last, in id order.
func nextEntityBatch(ctx context.Context, db *database.DB, last uuid.UUID) ([]uuid.UUID, error) {
	rows, err := db.Pool().Query(ctx, `SELECT id FROM hatamoto_entities WHERE id > $1 ORDER BY id LIMIT $2`, last, rebuildBatch)
	if err != nil {
		return nil, fmt.Errorf("failed to list entities for the ref rebuild: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan an entity id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func stringsOf(ctx context.Context, q Querier, sql string) ([]string, error) {
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("failed to list rows for the ref rebuild: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("failed to scan a row for the ref rebuild: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
