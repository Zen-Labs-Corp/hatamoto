package packages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reasons a plugin data snapshot is taken (hatamoto_plugin_snapshots.reason).
const (
	// SnapshotUpdate is the copy taken before an update leaves a version.
	SnapshotUpdate = "update"
	// SnapshotRollback is the undo copy taken before an owner's rollback.
	SnapshotRollback = "rollback"
	// SnapshotAutoRollback is the undo copy taken before an automatic rollback.
	SnapshotAutoRollback = "auto_rollback"
)

// SnapshotRow is one plugin data snapshot (hatamoto_plugin_snapshots) without
// its kv rows and raw settings.
type SnapshotRow struct {
	ID                         int64
	Plugin, SHA256, NextSHA256 string
	// Reason is SnapshotUpdate, SnapshotRollback or SnapshotAutoRollback.
	Reason string
	// SchemaName is the hm_psnap_<id> schema holding the table data; "" when none was copied.
	SchemaName string
	// SchemaNote says why no schema was copied ("no database schema", "too large").
	SchemaNote             string
	HasSettings, HasGrants bool
	Grants                 []string
	// Failure is the load or migration failure that caused an automatic rollback.
	Failure   string
	CreatedAt time.Time
}

const snapshotColumns = `id, plugin, sha256, next_sha256, reason, COALESCE(schema_name, ''), schema_note,
	has_settings, has_grants, COALESCE(grants, '{}'), failure, created_at`

func scanSnapshot(row pgx.Row) (SnapshotRow, error) {
	var s SnapshotRow
	err := row.Scan(&s.ID, &s.Plugin, &s.SHA256, &s.NextSHA256, &s.Reason, &s.SchemaName, &s.SchemaNote,
		&s.HasSettings, &s.HasGrants, &s.Grants, &s.Failure, &s.CreatedAt)
	return s, err
}

// insertSnapshotTx records a snapshot of plugin's kv rows, its raw settings row
// (sealed values stay ciphertext) and its grants row in one statement, and
// returns its id. sha is the version whose data this is, next the version
// installed right after. The schema copy is linked afterwards with setSnapshotSchemaTx.
func insertSnapshotTx(ctx context.Context, tx pgx.Tx, plugin, sha, next, reason, failure string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO hatamoto_plugin_snapshots
		(plugin, sha256, next_sha256, reason, failure, kv, has_settings, settings, has_grants, grants, mail_per_hour)
		SELECT $1, $2, $3, $4, $5,
			COALESCE((SELECT jsonb_agg(jsonb_build_object('key', k.key, 'value', k.value, 'expires_at', k.expires_at, 'updated_at', k.updated_at))
				FROM hatamoto_plugin_kv k WHERE k.plugin = $1), '[]'::jsonb),
			s.plugin IS NOT NULL, s.settings, g.plugin IS NOT NULL, g.permissions, g.mail_per_hour
		FROM (SELECT 1) one
		LEFT JOIN hatamoto_plugin_settings s ON s.plugin = $1
		LEFT JOIN hatamoto_plugin_grants g ON g.plugin = $1
		RETURNING id`, plugin, sha, next, reason, failure).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("packages: snapshot %q: %w", plugin, err)
	}
	return id, nil
}

// setSnapshotSchemaTx links snapshot id to its schema copy, or records why there is none.
func setSnapshotSchemaTx(ctx context.Context, db execer, id int64, schema, note string) error {
	var name *string
	if schema != "" {
		name = &schema
	}
	if _, err := db.Exec(ctx, `UPDATE hatamoto_plugin_snapshots SET schema_name = $2, schema_note = $3 WHERE id = $1`, id, name, note); err != nil {
		return fmt.Errorf("packages: snapshot %d schema: %w", id, err)
	}
	return nil
}

// NewestSnapshot returns the newest snapshot of plugin that holds the data of
// version sha. It returns ErrNotFound when there is none.
func (s *Store) NewestSnapshot(ctx context.Context, plugin, sha string) (SnapshotRow, error) {
	row, err := scanSnapshot(s.pool.QueryRow(ctx, `SELECT `+snapshotColumns+` FROM hatamoto_plugin_snapshots
		WHERE plugin = $1 AND sha256 = $2 ORDER BY created_at DESC, id DESC LIMIT 1`, plugin, sha))
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("packages: newest snapshot %q: %w", plugin, err)
	}
	return row, nil
}

// Snapshots lists the snapshots of plugin, newest first.
func (s *Store) Snapshots(ctx context.Context, plugin string) ([]SnapshotRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+snapshotColumns+` FROM hatamoto_plugin_snapshots
		WHERE plugin = $1 ORDER BY created_at DESC, id DESC`, plugin)
	if err != nil {
		return nil, fmt.Errorf("packages: snapshots %q: %w", plugin, err)
	}
	defer rows.Close()
	var out []SnapshotRow
	for rows.Next() {
		r, err := scanSnapshot(rows)
		if err != nil {
			return nil, fmt.Errorf("packages: scan snapshot: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PendingUpdate reports the update snapshot that armed an automatic rollback
// watch: the plugin's newest snapshot is an update one whose next version is
// liveSHA and that was taken after since. A newer rollback row means the
// update was already undone, so nothing is pending.
func (s *Store) PendingUpdate(ctx context.Context, plugin, liveSHA string, since time.Time) (SnapshotRow, bool, error) {
	row, err := scanSnapshot(s.pool.QueryRow(ctx, `SELECT `+snapshotColumns+` FROM hatamoto_plugin_snapshots
		WHERE plugin = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, plugin))
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("packages: pending update %q: %w", plugin, err)
	}
	ok := row.Reason == SnapshotUpdate && row.NextSHA256 == liveSHA && row.CreatedAt.After(since)
	return row, ok, nil
}

// AutoRollbackNotices returns, per plugin, the newest snapshot when it is an
// automatic rollback taken after since. A later change of any kind makes the
// notice stale.
func (s *Store) AutoRollbackNotices(ctx context.Context, since time.Time) ([]SnapshotRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+snapshotColumns+` FROM (
			SELECT DISTINCT ON (plugin) * FROM hatamoto_plugin_snapshots ORDER BY plugin, created_at DESC, id DESC
		) newest WHERE reason = $1 AND created_at > $2 ORDER BY plugin`, SnapshotAutoRollback, since)
	if err != nil {
		return nil, fmt.Errorf("packages: rollback notices: %w", err)
	}
	defer rows.Close()
	var out []SnapshotRow
	for rows.Next() {
		r, err := scanSnapshot(rows)
		if err != nil {
			return nil, fmt.Errorf("packages: scan snapshot: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// restoreDataTx writes the kv rows, the raw settings row and the grants row of
// snapshot id back (a missing settings or grants row in the snapshot deletes
// the live one). It returns the restored permissions and whether the snapshot
// had a grants row, so the caller can refresh the in-memory grants.
func restoreDataTx(ctx context.Context, tx pgx.Tx, id int64) (grants []string, hadGrants bool, err error) {
	var plugin string
	var hasSettings bool
	var mail *int32
	err = tx.QueryRow(ctx, `SELECT plugin, has_settings, has_grants, COALESCE(grants, '{}'), mail_per_hour
		FROM hatamoto_plugin_snapshots WHERE id = $1`, id).Scan(&plugin, &hasSettings, &hadGrants, &grants, &mail)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("packages: read snapshot %d: %w", id, err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM hatamoto_plugin_kv WHERE plugin = $1`, plugin); err != nil {
		return nil, false, fmt.Errorf("packages: restore kv %q: %w", plugin, err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO hatamoto_plugin_kv (plugin, key, value, expires_at, updated_at)
		SELECT s.plugin, e->>'key', e->'value', (e->>'expires_at')::timestamptz, (e->>'updated_at')::timestamptz
		FROM hatamoto_plugin_snapshots s, jsonb_array_elements(s.kv) e WHERE s.id = $1`, id); err != nil {
		return nil, false, fmt.Errorf("packages: restore kv %q: %w", plugin, err)
	}
	if hasSettings {
		_, err = tx.Exec(ctx, `INSERT INTO hatamoto_plugin_settings (plugin, settings)
			SELECT plugin, settings FROM hatamoto_plugin_snapshots WHERE id = $1
			ON CONFLICT (plugin) DO UPDATE SET settings = EXCLUDED.settings, updated_at = now()`, id)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM hatamoto_plugin_settings WHERE plugin = $1`, plugin)
	}
	if err != nil {
		return nil, false, fmt.Errorf("packages: restore settings %q: %w", plugin, err)
	}
	if hadGrants {
		_, err = tx.Exec(ctx, `INSERT INTO hatamoto_plugin_grants (plugin, permissions, mail_per_hour)
			VALUES ($1, $2, $3)
			ON CONFLICT (plugin) DO UPDATE SET permissions = EXCLUDED.permissions, mail_per_hour = EXCLUDED.mail_per_hour, updated_at = now()`,
			plugin, grants, mail)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM hatamoto_plugin_grants WHERE plugin = $1`, plugin)
	}
	if err != nil {
		return nil, false, fmt.Errorf("packages: restore grants %q: %w", plugin, err)
	}
	return grants, hadGrants, nil
}

// deleteSnapshotsTx deletes the snapshot rows ids. The caller drops their schemas.
func deleteSnapshotsTx(ctx context.Context, tx pgx.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_plugin_snapshots WHERE id = ANY($1)`, ids); err != nil {
		return fmt.Errorf("packages: delete snapshots: %w", err)
	}
	return nil
}
