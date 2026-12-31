package media

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
)

// TrashedMedia is one media item in Trash as the Trash list shows it.
type TrashedMedia struct {
	ID            uuid.UUID
	Name          string
	MimeType      string
	Private       bool
	UploadedBy    *uuid.UUID
	TrashedAt     time.Time
	TrashedBy     *uuid.UUID
	TrashedByName string
}

// TrashRepository is the trash side of the media repository; the Postgres repository implements it.
type TrashRepository interface {
	// Trash moves the item, its access row and its avatar links into the trash table and returns the item.
	Trash(ctx context.Context, id uuid.UUID, by *uuid.UUID) (*Media, error)
	// ListTrashed lists trashed items, newest first, trashed before the given time when it is set.
	ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedMedia, error)
	// RestoreTrashed puts a trashed item back with its access row and avatar links.
	RestoreTrashed(ctx context.Context, id uuid.UUID) (*Media, error)
	// PurgeTrashed deletes the trash row and returns the item so its files can be removed.
	PurgeTrashed(ctx context.Context, id uuid.UUID) (*Media, error)
}

var _ TrashRepository = (*PostgresRepository)(nil)

// mediaFromRow decodes a to_jsonb(hatamoto_media) row into a Media.
func mediaFromRow(raw []byte) (*Media, error) {
	row := struct {
		Media
		Variants jsontext.Value `json:"variants"`
	}{}
	if err := jsonx.Unmarshal(raw, &row, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to decode trashed media: %w", err)
	}
	m := row.Media
	if string(row.Variants) == "null" {
		row.Variants = nil
	}
	if err := m.UnmarshalVariants(row.Variants); err != nil {
		return nil, fmt.Errorf("failed to unmarshal variants: %w", err)
	}
	return &m, nil
}

// Trash implements TrashRepository.
func (r *PostgresRepository) Trash(ctx context.Context, id uuid.UUID, by *uuid.UUID) (*Media, error) {
	var m *Media
	err := database.InTx(ctx, r.db.Pool(), func(tx pgx.Tx) error {
		var row, access []byte
		if err := tx.QueryRow(ctx, `SELECT to_jsonb(m) FROM hatamoto_media m WHERE m.id = $1 FOR UPDATE`, id).Scan(&row); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMediaNotFound
			}
			return fmt.Errorf("failed to read media: %w", err)
		}
		err := tx.QueryRow(ctx, `SELECT to_jsonb(a) FROM hatamoto_media_access a WHERE a.media_id = $1`, id).Scan(&access)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to read media access: %w", err)
		}
		var authors []uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(id), '{}') FROM hatamoto_authors WHERE avatar_media_id = $1`, id).Scan(&authors); err != nil {
			return fmt.Errorf("failed to read avatar links: %w", err)
		}
		if authors == nil {
			authors = []uuid.UUID{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_media_trash (id, row, access, avatar_authors, trashed_by) VALUES ($1, $2, $3, $4, $5)`,
			id, row, access, authors, by); err != nil {
			return fmt.Errorf("failed to move media to trash: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_media WHERE id = $1`, id); err != nil {
			return fmt.Errorf("failed to delete media: %w", err)
		}
		var derr error
		m, derr = mediaFromRow(row)
		return derr
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// ListTrashed implements TrashRepository.
func (r *PostgresRepository) ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedMedia, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `
		SELECT t.id, COALESCE(t.row->>'original_filename', ''), COALESCE(t.row->>'mime_type', ''),
		       COALESCE(t.row->>'private', 'false') = 'true', (t.row->>'uploaded_by')::uuid,
		       t.trashed_at, t.trashed_by, COALESCE(u.name, '')
		FROM hatamoto_media_trash t
		LEFT JOIN hatamoto_users u ON u.id = t.trashed_by
		WHERE ($1::timestamptz IS NULL OR t.trashed_at < $1)
		ORDER BY t.trashed_at DESC, t.id
		LIMIT $2`, before, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list trashed media: %w", err)
	}
	defer rows.Close()
	var out []TrashedMedia
	for rows.Next() {
		var t TrashedMedia
		if err := rows.Scan(&t.ID, &t.Name, &t.MimeType, &t.Private, &t.UploadedBy, &t.TrashedAt, &t.TrashedBy, &t.TrashedByName); err != nil {
			return nil, fmt.Errorf("failed to scan trashed media: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RestoreTrashed implements TrashRepository.
func (r *PostgresRepository) RestoreTrashed(ctx context.Context, id uuid.UUID) (*Media, error) {
	err := database.InTx(ctx, r.db.Pool(), func(tx pgx.Tx) error {
		var row, access []byte
		var authors []uuid.UUID
		err := tx.QueryRow(ctx, `SELECT row, access, avatar_authors FROM hatamoto_media_trash WHERE id = $1 FOR UPDATE`, id).Scan(&row, &access, &authors)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMediaNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to read trashed media: %w", err)
		}
		if err := restoreRow(ctx, tx, "hatamoto_media", row); err != nil {
			return err
		}
		if access != nil {
			if err := restoreRow(ctx, tx, "hatamoto_media_access", access); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_authors SET avatar_media_id = $1 WHERE id = ANY($2) AND avatar_media_id IS NULL`, id, authors); err != nil {
			return fmt.Errorf("failed to restore avatar links: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_media_trash WHERE id = $1`, id); err != nil {
			return fmt.Errorf("failed to clear trash row: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, id)
}

// restoreRow inserts a to_jsonb row back into table, over the stored columns the table still has.
func restoreRow(ctx context.Context, tx pgx.Tx, table string, row []byte) error {
	rows, err := tx.Query(ctx, `
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'NEVER' AND jsonb_exists($2::jsonb, column_name)
		ORDER BY ordinal_position`, table, row)
	if err != nil {
		return fmt.Errorf("failed to read %s columns: %w", table, err)
	}
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan %s columns: %w", table, err)
		}
		cols = append(cols, pgx.Identifier{c}.Sanitize())
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read %s columns: %w", table, err)
	}
	list := strings.Join(cols, ", ")
	if _, err := tx.Exec(ctx, `INSERT INTO `+table+` (`+list+`) SELECT `+list+` FROM jsonb_populate_record(NULL::`+table+`, $1)`, row); err != nil {
		return fmt.Errorf("failed to restore %s row: %w", table, err)
	}
	return nil
}

// PurgeTrashed implements TrashRepository.
func (r *PostgresRepository) PurgeTrashed(ctx context.Context, id uuid.UUID) (*Media, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	var row []byte
	err = conn.QueryRow(ctx, `DELETE FROM hatamoto_media_trash WHERE id = $1 RETURNING row`, id).Scan(&row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMediaNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to purge trashed media: %w", err)
	}
	return mediaFromRow(row)
}

// trashedKeys adds the storage keys of public items in Trash to keys: their files stay until purge.
func (r *PostgresRepository) trashedKeys(ctx context.Context, keys map[string]struct{}) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT row FROM hatamoto_media_trash WHERE COALESCE(row->>'private', 'false') <> 'true'`)
	if err != nil {
		return fmt.Errorf("failed to list trashed media keys: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row []byte
		if err := rows.Scan(&row); err != nil {
			return fmt.Errorf("failed to scan trashed media keys: %w", err)
		}
		m, err := mediaFromRow(row)
		if err != nil {
			return err
		}
		for _, k := range MediaKeys([]*Media{m}) {
			keys[k] = struct{}{}
		}
	}
	return rows.Err()
}

// Restore puts a media item back from Trash.
func (s *Service) Restore(ctx context.Context, id uuid.UUID) (*Media, error) {
	tr, ok := s.repo.(TrashRepository)
	if !ok {
		return nil, ErrMediaNotFound
	}
	defer s.idLocks.lock(id)()
	m, err := tr.RestoreTrashed(ctx, id)
	if err != nil {
		return nil, err
	}
	s.notifyChanged(ctx)
	s.record(ctx, "media.restored", id.String(), map[string]any{"name": m.OriginalFilename})
	return m, nil
}

// Purge deletes a media item in Trash for good and removes its files unless kept history uses them.
func (s *Service) Purge(ctx context.Context, id uuid.UUID) error {
	tr, ok := s.repo.(TrashRepository)
	if !ok {
		return ErrMediaNotFound
	}
	defer s.idLocks.lock(id)()
	m, err := tr.PurgeTrashed(ctx, id)
	if err != nil {
		return err
	}
	s.record(ctx, "media.purged", id.String(), map[string]any{"name": m.OriginalFilename})
	s.removeFiles(ctx, m)
	return nil
}

// ListTrashed lists the media items in Trash, newest first.
func (s *Service) ListTrashed(ctx context.Context, before *time.Time, limit int) ([]TrashedMedia, error) {
	tr, ok := s.repo.(TrashRepository)
	if !ok {
		return nil, nil
	}
	return tr.ListTrashed(ctx, before, limit)
}

// actorOf is the signed-in user of ctx, nil for a background caller.
func actorOf(ctx context.Context) *uuid.UUID {
	if id, ok := database.GetUserID(ctx); ok && id != uuid.Nil {
		return &id
	}
	return nil
}
