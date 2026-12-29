package media

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/database"
)

// PrivateRepository is the optional repository capability behind private
// folders. The Service type-asserts for it, so Repository and its test fakes
// stay as they are; a repository without it treats every folder as public.
type PrivateRepository interface {
	// FolderPrivate reports whether the folder is flagged private. The match
	// ignores case and the leading slash, like the folder filter.
	FolderPrivate(ctx context.Context, folder string) (bool, error)
	// SetFolderPrivate flags or unflags a folder (upsert).
	SetFolderPrivate(ctx context.Context, folder string, private bool, by *uuid.UUID) error
	// FolderIDs lists the committed files (run_id IS NULL) of a folder whose
	// private column equals private.
	FolderIDs(ctx context.Context, folder string, private bool) ([]uuid.UUID, error)
	// SetLocation stores where a file's bytes now live: private, storage_path,
	// filename, public_url, variants and updated_at.
	SetLocation(ctx context.Context, m *Media) error
	// ReferencedPrivateKeys returns the storage path and variant paths of every
	// private record.
	ReferencedPrivateKeys(ctx context.Context) (map[string]struct{}, error)
}

var _ PrivateRepository = (*PostgresRepository)(nil)

// FolderPrivate implements PrivateRepository.
func (r *PostgresRepository) FolderPrivate(ctx context.Context, folder string) (bool, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var private bool
	err = conn.QueryRow(ctx, `
		SELECT COALESCE(bool_or(private), false) FROM hatamoto_media_folders
		WHERE lower(ltrim(name, '/')) = lower(ltrim($1, '/'))`, folder).Scan(&private)
	if err != nil {
		return false, fmt.Errorf("failed to read folder privacy: %w", err)
	}
	return private, nil
}

// SetFolderPrivate implements PrivateRepository.
func (r *PostgresRepository) SetFolderPrivate(ctx context.Context, folder string, private bool, by *uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `
		INSERT INTO hatamoto_media_folders (name, private, updated_at, updated_by)
		VALUES ($1, $2, now(), $3)
		ON CONFLICT (name) DO UPDATE
		SET private = EXCLUDED.private, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		folder, private, by)
	if err != nil {
		return fmt.Errorf("failed to set folder privacy: %w", err)
	}
	return nil
}

// FolderIDs implements PrivateRepository.
func (r *PostgresRepository) FolderIDs(ctx context.Context, folder string, private bool) ([]uuid.UUID, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `
		SELECT id FROM hatamoto_media
		WHERE run_id IS NULL AND private = $2
		  AND lower(ltrim(folder, '/')) = lower(ltrim($1, '/'))
		ORDER BY created_at, id`, folder, private)
	if err != nil {
		return nil, fmt.Errorf("failed to list folder files: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan folder file: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetLocation implements PrivateRepository.
func (r *PostgresRepository) SetLocation(ctx context.Context, m *Media) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	variants, err := m.MarshalVariants()
	if err != nil {
		return fmt.Errorf("failed to marshal variants: %w", err)
	}
	res, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_media
		SET private = $2, storage_path = $3, filename = $4, public_url = $5,
		    variants = $6, updated_at = now()
		WHERE id = $1`,
		m.ID, m.Private, m.StoragePath, m.Filename, m.PublicURL, variants)
	if err != nil {
		return fmt.Errorf("failed to set media location: %w", err)
	}
	if res.RowsAffected() == 0 {
		return ErrMediaNotFound
	}
	return nil
}

// ReferencedPrivateKeys implements PrivateRepository.
func (r *PostgresRepository) ReferencedPrivateKeys(ctx context.Context) (map[string]struct{}, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT storage_path, variants FROM hatamoto_media WHERE private`)
	if err != nil {
		return nil, fmt.Errorf("failed to list private media keys: %w", err)
	}
	defer rows.Close()
	keys := map[string]struct{}{}
	for rows.Next() {
		var m Media
		var variants []byte
		if err := rows.Scan(&m.StoragePath, &variants); err != nil {
			return nil, fmt.Errorf("failed to scan private media keys: %w", err)
		}
		if err := m.UnmarshalVariants(variants); err != nil {
			return nil, fmt.Errorf("failed to unmarshal variants: %w", err)
		}
		for _, k := range allKeys([]*Media{&m}) {
			keys[k] = struct{}{}
		}
	}
	return keys, rows.Err()
}
