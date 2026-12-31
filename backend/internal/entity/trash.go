package entity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/refindex"
)

// ErrParentTrashed refuses a restore whose parent is still in Trash.
var ErrParentTrashed = errors.New("the parent of this entry is in Trash: restore it first")

// trashState is what a move to Trash takes from the live row so a restore can give it back.
type trashState struct {
	Status              EntityStatus `json:"status"`
	Slug                string       `json:"slug"`
	ImportKey           *string      `json:"import_key,omitempty"`
	TranslationOriginal bool         `json:"translation_original,omitempty"`
	// Bylines holds the posts whose byline pointed at this person.
	Bylines []uuid.UUID `json:"bylines,omitempty"`
}

// TrashedEntity is one entry in Trash as the Trash list shows it.
type TrashedEntity struct {
	ID            uuid.UUID
	Name          string
	Slug          string
	Locale        string
	SchemaSlug    string
	SchemaName    string
	PrevStatus    EntityStatus
	TrashedAt     time.Time
	TrashedBy     *uuid.UUID
	TrashedByName string
	CreatedBy     *uuid.UUID
}

// TrashStore is the trash side of the entity repository.
type TrashStore interface {
	// Trash moves an entity to Trash; by is the user who did it, when known.
	Trash(ctx context.Context, id uuid.UUID, by *uuid.UUID) error
	// Restore brings a trashed entity back with its previous status and slug.
	Restore(ctx context.Context, id uuid.UUID) (*Entity, error)
	// Purge deletes an entity and its trashed descendants for good.
	Purge(ctx context.Context, id uuid.UUID) error
	// PurgeTrashed is Purge that deletes only while the row is still in Trash; otherwise ErrEntityNotFound.
	PurgeTrashed(ctx context.Context, id uuid.UUID) error
	// GetTrashed reads an entity that is in Trash.
	GetTrashed(ctx context.Context, id uuid.UUID) (*Entity, error)
	// TrashedPreviousStatus reads the status a trashed entity had before it moved to Trash.
	TrashedPreviousStatus(ctx context.Context, id uuid.UUID) (EntityStatus, error)
	// ListTrashed lists entities in Trash, newest first, older than before when it is set.
	ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedEntity, error)
}

var _ TrashStore = (*PostgresEntityRepository)(nil)

// trashTx moves id to Trash inside tx and returns the name and slug it had.
// It is shared by Repo.Trash and the changeset delete.
func trashTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, by *uuid.UUID) (name, slug string, err error) {
	st := trashState{}
	var importKey *string
	var schemaSlug string
	err = tx.QueryRow(ctx, `
		SELECT e.status, e.slug, e.name, e.metadata->>'import_key', e.translation_original, s.slug
		FROM hatamoto_entities e
		JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
		WHERE e.id = $1 AND e.status <> 'trashed'
		FOR UPDATE OF e`, id).Scan(&st.Status, &st.Slug, &name, &importKey, &st.TranslationOriginal, &schemaSlug)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrEntityNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("failed to read entity for Trash: %w", err)
	}
	st.ImportKey = importKey

	var kids bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_entities WHERE parent_id = $1 AND status <> 'trashed')`, id).Scan(&kids); err != nil {
		return "", "", fmt.Errorf("failed to check children: %w", err)
	}
	if kids {
		return "", "", ErrHasChildren
	}

	if schemaSlug == PersonSchemaSlug {
		rows, err := tx.Query(ctx, `SELECT id FROM hatamoto_entities WHERE byline_person_id = $1`, id)
		if err != nil {
			return "", "", fmt.Errorf("failed to read bylines: %w", err)
		}
		st.Bylines, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return "", "", fmt.Errorf("failed to read bylines: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_entities SET byline_person_id = NULL WHERE byline_person_id = $1`, id); err != nil {
			return "", "", fmt.Errorf("failed to clear bylines: %w", err)
		}
		// The login moves to a fresh profile; a restore brings the person back without it.
		if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_user_people WHERE entity_id = $1`, id); err != nil {
			return "", "", fmt.Errorf("failed to unlink the person's login: %w", err)
		}
	}

	raw, err := jsonx.Marshal(st)
	if err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE hatamoto_entities
		SET status = 'trashed', trashed_at = now(), trashed_by = $2,
		    slug = left(slug, 200) || '__trashed-' || left(id::text, 8),
		    metadata = metadata - 'import_key', translation_original = false, trash_state = $3
		WHERE id = $1`, id, by, raw); err != nil {
		return "", "", fmt.Errorf("failed to move entity to Trash: %w", err)
	}
	// What a trashed entry uses no longer counts as a use; a restore indexes it again.
	if err := refindex.SyncEntitiesTx(ctx, tx, id); err != nil {
		return "", "", err
	}
	return name, st.Slug, nil
}

// restoreTrashedTx gives a trashed row back its state. It is shared by
// Repo.Restore and RestoreChangesetTx.
func restoreTrashedTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var raw []byte
	var parent *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT trash_state, parent_id FROM hatamoto_entities WHERE id = $1 AND status = 'trashed' FOR UPDATE`, id).Scan(&raw, &parent)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrEntityNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to read trashed entity: %w", err)
	}
	var st trashState
	if err := jsonx.Unmarshal(raw, &st, jsonx.StoredLoose); err != nil {
		return fmt.Errorf("failed to read trash state: %w", err)
	}
	if parent != nil {
		var inTrash bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_entities WHERE id = $1 AND status = 'trashed')`, *parent).Scan(&inTrash); err != nil {
			return fmt.Errorf("failed to check parent: %w", err)
		}
		if inTrash {
			return ErrParentTrashed
		}
	}
	var clash string
	err = tx.QueryRow(ctx, `
		SELECT o.locale FROM hatamoto_entities o, hatamoto_entities e
		WHERE e.id = $1 AND e.translation_group IS NOT NULL AND o.translation_group = e.translation_group
		  AND o.id <> e.id AND o.locale = e.locale AND o.variant_key IS NOT DISTINCT FROM e.variant_key
		  AND o.status <> 'trashed' AND e.locale <> $2
		LIMIT 1`, id, LocaleShared).Scan(&clash)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrLocaleTaken, clash)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("failed to check group locales: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE hatamoto_entities e
		SET status = $2, slug = $3, trashed_at = NULL, trashed_by = NULL, trash_state = NULL,
		    metadata = CASE WHEN $4::text IS NOT NULL AND NOT EXISTS (
		        SELECT 1 FROM hatamoto_entities o WHERE o.id <> e.id AND o.metadata->>'import_key' = $4::text)
		      THEN e.metadata || jsonb_build_object('import_key', $4::text) ELSE e.metadata END,
		    translation_original = $5 AND NOT EXISTS (
		        SELECT 1 FROM hatamoto_entities o
		        WHERE o.translation_group = e.translation_group AND o.translation_original AND o.id <> e.id)
		WHERE e.id = $1`, id, string(st.Status), st.Slug, st.ImportKey, st.TranslationOriginal)
	if err != nil {
		if isPgUniqueViolation(err) {
			return slugConflict(err)
		}
		return fmt.Errorf("failed to restore entity: %w", err)
	}
	if len(st.Bylines) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_entities SET byline_person_id = $1 WHERE id = ANY($2) AND byline_person_id IS NULL`, id, st.Bylines); err != nil {
			return fmt.Errorf("failed to restore bylines: %w", err)
		}
	}
	return refindex.SyncEntitiesTx(ctx, tx, id)
}

// writeTx runs fn in a transaction and, when ctx carries an audit actor, records action on id
// with the detail fn returned before it commits.
func (r *PostgresEntityRepository) writeTx(ctx context.Context, action string, id uuid.UUID, fn func(tx pgx.Tx) (map[string]any, error)) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }() // no-op after commit
	detail, err := fn(tx)
	if err != nil {
		return err
	}
	if a, ok := r.auditActor(ctx); ok {
		if err := r.recordTx(ctx, tx, a, action, id, detail); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// Trash implements TrashStore. The audit row keeps the delete action: the user's act did not change.
func (r *PostgresEntityRepository) Trash(ctx context.Context, id uuid.UUID, by *uuid.UUID) error {
	return r.writeTx(ctx, auditDelete, id, func(tx pgx.Tx) (map[string]any, error) {
		name, slug, err := trashTx(ctx, tx, id, by)
		return map[string]any{"name": name, "slug": slug}, err
	})
}

// Restore implements TrashStore.
func (r *PostgresEntityRepository) Restore(ctx context.Context, id uuid.UUID) (*Entity, error) {
	err := r.writeTx(ctx, auditRestore, id, func(tx pgx.Tx) (map[string]any, error) {
		if err := restoreTrashedTx(ctx, tx, id); err != nil {
			return nil, err
		}
		var name, slug string
		err := tx.QueryRow(ctx, `SELECT name, slug FROM hatamoto_entities WHERE id = $1`, id).Scan(&name, &slug)
		return map[string]any{"name": name, "slug": slug}, err
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, id)
}

// Purge implements TrashStore: the entity and its trashed descendants go in one statement.
func (r *PostgresEntityRepository) Purge(ctx context.Context, id uuid.UUID) error {
	return r.purge(ctx, id, false)
}

// PurgeTrashed implements TrashStore: like Purge, but a row that is not in Trash is left alone.
func (r *PostgresEntityRepository) PurgeTrashed(ctx context.Context, id uuid.UUID) error {
	return r.purge(ctx, id, true)
}

func (r *PostgresEntityRepository) purge(ctx context.Context, id uuid.UUID, trashedOnly bool) error {
	return r.writeTx(ctx, auditPurge, id, func(tx pgx.Tx) (map[string]any, error) {
		var name, slug string
		err := tx.QueryRow(ctx, `
			WITH RECURSIVE d(id) AS (
				SELECT id FROM hatamoto_entities WHERE id = $1 AND (NOT $2 OR status = 'trashed')
				UNION
				SELECT e.id FROM hatamoto_entities e JOIN d ON e.parent_id = d.id WHERE e.status = 'trashed'
			), gone AS (
				DELETE FROM hatamoto_entities WHERE id IN (SELECT id FROM d) RETURNING id, name, slug
			)
			SELECT name, slug FROM gone WHERE id = $1`, id, trashedOnly).Scan(&name, &slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEntityNotFound
		}
		if err != nil {
			if isPgUniqueViolation(err) {
				// Live children would be re-rooted onto a taken slug.
				return nil, ErrHasChildren
			}
			return nil, fmt.Errorf("failed to purge entity: %w", err)
		}
		return map[string]any{"name": name, "slug": slug}, nil
	})
}

// GetTrashed implements TrashStore.
func (r *PostgresEntityRepository) GetTrashed(ctx context.Context, id uuid.UUID) (*Entity, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	var e Entity
	var s EntitySchema
	err = conn.QueryRow(ctx, `
		SELECT
			e.id, e.schema_id, e.name, e.slug, e.locale, e.status, e.attributes, e.metadata,
			e.version, e.created_by, e.updated_by, e.created_at, e.updated_at, e.published_at, e.parent_id, e.author_id, e.byline_person_id, e.byline_org, e.sort_order,
			s.id, s.name, s.slug, s.description, s.schema, s.is_builtin, s.created_at, s.updated_at, s.settings
		FROM hatamoto_entities e
		JOIN hatamoto_entity_schemas s ON e.schema_id = s.id
		WHERE e.id = $1 AND e.status = 'trashed'`, id).Scan(
		&e.ID, &e.SchemaID, &e.Name, &e.Slug, &e.Locale, &e.Status, &e.Attributes, &e.Metadata,
		&e.Version, &e.CreatedBy, &e.UpdatedBy, &e.CreatedAt, &e.UpdatedAt, &e.PublishedAt, &e.ParentID, &e.AuthorID, &e.BylinePersonID, &e.BylineOrg, &e.SortOrder,
		&s.ID, &s.Name, &s.Slug, &s.Description, &s.Schema, &s.IsBuiltin, &s.CreatedAt, &s.UpdatedAt, &s.Settings,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEntityNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get trashed entity: %w", err)
	}
	e.Schema = &s
	return &e, nil
}

// TrashedPreviousStatus reads the status a trashed entity had before it moved to Trash.
func (r *PostgresEntityRepository) TrashedPreviousStatus(ctx context.Context, id uuid.UUID) (EntityStatus, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Release()
	var prev *string
	err = conn.QueryRow(ctx, `SELECT trash_state->>'status' FROM hatamoto_entities WHERE id = $1 AND status = 'trashed'`, id).Scan(&prev)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && prev == nil) {
		return "", ErrEntityNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to read trash state: %w", err)
	}
	return EntityStatus(*prev), nil
}

// ListTrashed implements TrashStore.
func (r *PostgresEntityRepository) ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedEntity, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	if limit <= 0 {
		limit = MaxListLimit
	}
	rows, err := conn.Query(ctx, `
		SELECT e.id, e.name, COALESCE(e.trash_state->>'slug', e.slug), e.locale, s.slug, s.name,
		       COALESCE(e.trash_state->>'status', ''), e.trashed_at, e.trashed_by,
		       COALESCE(NULLIF(u.name, ''), u.email, ''), e.created_by
		FROM hatamoto_entities e
		JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
		LEFT JOIN hatamoto_users u ON u.id = e.trashed_by
		WHERE e.status = 'trashed' AND ($1::timestamptz IS NULL OR e.trashed_at < $1)
		ORDER BY e.trashed_at DESC, e.id
		LIMIT $2`, before, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list trash: %w", err)
	}
	defer rows.Close()
	var out []TrashedEntity
	for rows.Next() {
		var t TrashedEntity
		var prev string
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Locale, &t.SchemaSlug, &t.SchemaName, &prev, &t.TrashedAt, &t.TrashedBy, &t.TrashedByName, &t.CreatedBy); err != nil {
			return nil, fmt.Errorf("failed to list trash: %w", err)
		}
		t.PrevStatus = EntityStatus(prev)
		out = append(out, t)
	}
	return out, rows.Err()
}
