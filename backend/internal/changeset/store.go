package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/jsonx"
)

type changesetRow struct {
	ID        int64
	RunID     uuid.UUID
	Plugin    string
	State     string
	ExpiresAt time.Time
	Kind      ChangesetKind
	Requester string
	Stages    []StageSpec
	// Items and PayloadBytes are the running totals the staging quota reads.
	Items        int64
	PayloadBytes int64
}

// lockChangeset reads and row-locks a changeset.
func lockChangeset(ctx context.Context, tx pgx.Tx, id int64) (changesetRow, error) {
	var c changesetRow
	var kind string
	var stages []byte
	err := tx.QueryRow(ctx, `SELECT id, run_id, plugin, state, expires_at, kind, requested_by, stages, item_count, payload_bytes FROM hatamoto_changesets WHERE id = $1 FOR UPDATE`, id).
		Scan(&c.ID, &c.RunID, &c.Plugin, &c.State, &c.ExpiresAt, &kind, &c.Requester, &stages, &c.Items, &c.PayloadBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("failed to read changeset: %w", err)
	}
	c.Kind = ChangesetKind(kind)
	if c.Stages, err = decodeStages(stages); err != nil {
		return c, err
	}
	return c, nil
}

func decodeStages(raw []byte) ([]StageSpec, error) {
	var st []StageSpec
	if err := jsonx.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("failed to read changeset stages: %w", err)
	}
	return st, nil
}

func loadItems(ctx context.Context, tx rowsQuerier, csID int64, reverse bool) ([]StoredItem, error) {
	order := "ASC"
	if reverse {
		order = "DESC"
	}
	rows, err := tx.Query(ctx, `
		SELECT id, seq, kind, op, COALESCE(source_key, ''), COALESCE(target_id, ''), COALESCE(base_token, ''),
		       payload, before, blob_keys, COALESCE(result, ''), COALESCE(result_detail, ''), COALESCE(after_token, ''), COALESCE(before_token, ''),
		       suggested_by IS NOT NULL
		FROM hatamoto_changeset_items WHERE changeset_id = $1 ORDER BY seq `+order, csID)
	if err != nil {
		return nil, fmt.Errorf("failed to read items: %w", err)
	}
	defer rows.Close()
	var out []StoredItem
	for rows.Next() {
		var it StoredItem
		var kind string
		var payload, before []byte
		if err := rows.Scan(&it.ID, &it.Seq, &kind, &it.Op, &it.SourceKey, &it.TargetID, &it.BaseToken,
			&payload, &before, &it.BlobKeys, &it.Result, &it.ResultDetail, &it.AfterToken, &it.BeforeToken, &it.Suggested); err != nil {
			return nil, err
		}
		it.Kind = Kind(kind)
		it.Payload = jsontext.Value(payload)
		if before != nil {
			it.Before = jsontext.Value(before)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// rowsQuerier is what loadItems needs: a transaction or the pool.
type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// rowQuerier is what mappedTarget needs: a transaction or the pool.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func mappedTarget(ctx context.Context, tx rowQuerier, origin string, kind Kind, sourceKey string) (string, error) {
	if sourceKey == "" {
		return "", nil
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT target_id FROM hatamoto_changeset_source_keys WHERE origin = $1 AND kind = $2 AND source_key = $3`,
		origin, string(kind), sourceKey).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read source key: %w", err)
	}
	return id, nil
}

func saveMapping(ctx context.Context, tx pgx.Tx, origin string, kind Kind, sourceKey, targetID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO hatamoto_changeset_source_keys (origin, kind, source_key, target_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (origin, kind, source_key) DO UPDATE SET target_id = EXCLUDED.target_id`,
		origin, string(kind), sourceKey, targetID)
	if err != nil {
		return fmt.Errorf("failed to save source key: %w", err)
	}
	return nil
}

func dropMapping(ctx context.Context, tx pgx.Tx, origin string, kind Kind, sourceKey string) error {
	_, err := tx.Exec(ctx, `DELETE FROM hatamoto_changeset_source_keys WHERE origin = $1 AND kind = $2 AND source_key = $3`,
		origin, string(kind), sourceKey)
	if err != nil {
		return fmt.Errorf("failed to drop source key: %w", err)
	}
	return nil
}
