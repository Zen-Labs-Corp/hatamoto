package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// Suggestion states a plugin reads with SuggestionStates.
const (
	SuggestionOpen     = "open"
	SuggestionAccepted = "accepted"
	SuggestionDeclined = "declined"
	SuggestionNone     = "none"
)

// suggestPayload is the payload of a suggested edit: the schema the entry
// belongs to, and the top-level attribute values to set (Fields are their keys).
type suggestPayload struct {
	Schema     string                    `json:"schema"`
	Attributes map[string]jsontext.Value `json:"attributes"`
	Fields     []string                  `json:"fields"`
}

// checkSuggestion refuses a suggested edit that is not well formed or whose
// entry is not one the plugin may suggest to: it must exist, be of the
// payload's schema, and not be the plugin's own (that goes the ordinary way).
func checkSuggestion(ctx context.Context, tx pgx.Tx, plugin string, it Item) error {
	if it.Kind != KindEntity || it.Op != OpUpsert || it.TargetID == "" || len(it.BlobKeys) > 0 || it.BaseToken != "" {
		return fmt.Errorf("%w: a suggested edit changes one existing entry", ErrInvalidItem)
	}
	id, err := uuid.Parse(it.TargetID)
	if err != nil {
		return fmt.Errorf("%w: target %q is not an id", ErrInvalidItem, it.TargetID)
	}
	var p suggestPayload
	if err := jsonx.Unmarshal(it.Payload, &p); err != nil {
		return fmt.Errorf("%w: a suggested edit carries a schema and attributes", ErrInvalidItem)
	}
	keys := make([]string, 0, len(p.Attributes))
	for k := range p.Attributes {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) == 0 || !slices.Equal(keys, p.Fields) {
		return fmt.Errorf("%w: the fields of a suggested edit are the keys of its attributes", ErrInvalidItem)
	}
	var origin, schema string
	err = tx.QueryRow(ctx, `
		SELECT e.origin, s.slug FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON s.id = e.schema_id WHERE e.id = $1`, id).
		Scan(&origin, &schema)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %s", entity.ErrEntityNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("failed to read the entry: %w", err)
	}
	if schema != p.Schema {
		return fmt.Errorf("%w: entry %s is not of type %q", ErrNotOwned, id, p.Schema)
	}
	if origin == Origin(plugin) {
		return fmt.Errorf("%w: entry %s belongs to the plugin, so it is not a suggestion", ErrInvalidItem, id)
	}
	return nil
}

// replaceOpenSuggestion deletes the open suggestion of by on target, if any,
// in this or another staged changeset, so a plugin has one open suggestion per
// entry. The changesets are locked in id order, and the counters of each
// follow the deleted row. cur is already locked.
func replaceOpenSuggestion(ctx context.Context, tx pgx.Tx, cur int64, by, target string) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT i.changeset_id FROM hatamoto_changeset_items i
		JOIN hatamoto_changesets c ON c.id = i.changeset_id
		WHERE i.suggested_by = $1 AND i.target_id = $2 AND i.result IS NULL AND c.state = 'staged'
		ORDER BY 1`, by, target)
	if err != nil {
		return fmt.Errorf("failed to find the open suggestion: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if id == cur {
			continue
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM hatamoto_changesets WHERE id = $1 FOR UPDATE`, id); err != nil {
			return fmt.Errorf("failed to lock a changeset: %w", err)
		}
	}
	del, err := tx.Query(ctx, `
		DELETE FROM hatamoto_changeset_items i USING hatamoto_changesets c
		WHERE c.id = i.changeset_id AND c.state = 'staged'
		  AND i.suggested_by = $1 AND i.target_id = $2 AND i.result IS NULL
		RETURNING i.changeset_id, octet_length(i.payload::text)`, by, target)
	if err != nil {
		return fmt.Errorf("failed to replace the open suggestion: %w", err)
	}
	type drop struct{ items, bytes int64 }
	dropped := map[int64]drop{}
	for del.Next() {
		var id, n int64
		if err := del.Scan(&id, &n); err != nil {
			del.Close()
			return err
		}
		d := dropped[id]
		dropped[id] = drop{d.items + 1, d.bytes + n}
	}
	del.Close()
	if err := del.Err(); err != nil {
		return err
	}
	for id, d := range dropped {
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_changesets SET item_count = item_count - $2, payload_bytes = payload_bytes - $3 WHERE id = $1`,
			id, d.items, d.bytes); err != nil {
			return fmt.Errorf("failed to count the replaced suggestion: %w", err)
		}
	}
	return nil
}

// SuggestionStates reads, per entry id, where the newest suggestion of plugin
// stands: open (staged, undecided), accepted (applied), declined (dropped,
// skipped or reverted) or none. Discarding or expiring a changeset deletes
// its items, so those read none.
func (e *Engine) SuggestionStates(ctx context.Context, plugin string, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = SuggestionNone
	}
	rows, err := e.DB.Pool().Query(ctx, `
		SELECT DISTINCT ON (target_id) target_id, COALESCE(result, '')
		FROM hatamoto_changeset_items
		WHERE suggested_by = $1 AND target_id = ANY($2)
		ORDER BY target_id, (result IS NULL) DESC, id DESC`, Origin(plugin), ids)
	if err != nil {
		return nil, fmt.Errorf("failed to read the suggestions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, result string
		if err := rows.Scan(&id, &result); err != nil {
			return nil, err
		}
		switch result {
		case "":
			out[id] = SuggestionOpen
		case ResultApplied:
			out[id] = SuggestionAccepted
		default:
			out[id] = SuggestionDeclined
		}
	}
	return out, rows.Err()
}

// publishSuggestion applies an accepted suggested edit: the suggested keys
// over the entry as it is now, and nothing else, with the origin left as it
// was. The entry may have changed hands or gone since the item was staged;
// the item is then skipped. It never goes through the ordinary writer path,
// which would stamp the plugin's origin on the entry.
func (e *Engine) publishSuggestion(ctx context.Context, tx pgx.Tx, cs changesetRow, it StoredItem, res *Result) error {
	w, ok := e.Writers[KindEntity].(EntityWriter)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoWriter, KindEntity)
	}
	target := it.TargetID
	skip := func(result, reason string) error {
		res.Skipped++
		res.Conflicts = append(res.Conflicts, ConflictItem{Seq: it.Seq, Kind: it.Kind, TargetID: target, Reason: reason})
		return recordResult(ctx, tx, it.ID, result, reason, target, nil, "")
	}
	switch err := checkSuggestion(ctx, tx, cs.Plugin, it.Item); {
	case errors.Is(err, entity.ErrEntityNotFound):
		return skip(ResultSkippedOther, reasonGone)
	case errors.Is(err, ErrNotOwned), errors.Is(err, ErrInvalidItem):
		return skip(ResultSkippedOther, ReasonNotOwned)
	case err != nil:
		return err
	}
	beforeTok, err := liveToken(ctx, tx, KindEntity, target)
	if err != nil {
		return err
	}
	out, err := w.ApplySuggestion(ctx, tx, it.Item, target)
	if err != nil {
		return err
	}
	if out.Conflict {
		return skip(ResultSkippedConflict, out.Detail)
	}
	if err := recordResult(ctx, tx, it.ID, ResultApplied, "", out.TargetID, out.Before, beforeTok); err != nil {
		return err
	}
	if e.AuditTx != nil {
		var p suggestPayload
		if err := jsonx.Unmarshal(it.Payload, &p); err != nil {
			return err
		}
		if err := e.AuditTx(ctx, tx, "entity.suggestion_accept", out.TargetID,
			map[string]any{"changeset": cs.ID, "plugin": cs.Plugin, "fields": p.Fields}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
	}
	res.Applied++
	res.Items = append(res.Items, AppliedItem{Kind: it.Kind, TargetID: out.TargetID, Before: out.Before, PathMoved: out.PathMoved})
	return nil
}
