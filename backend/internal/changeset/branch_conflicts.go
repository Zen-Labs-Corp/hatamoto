package changeset

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/entity"
)

// ConflictReason says why a branch item conflicts with live.
type ConflictReason string

const (
	// ConflictLiveChanged: the live object changed after the item's BaseToken.
	ConflictLiveChanged ConflictReason = "live_changed"
	// ConflictLiveGone: the live object the item changes was deleted.
	ConflictLiveGone ConflictReason = "live_gone"
	// ConflictURLTaken: another live entry holds the slug (URL) the branch entry claims.
	ConflictURLTaken ConflictReason = "url_taken"
	// ConflictTypeChanged: the entry's content type changed shape on live since the item was saved.
	ConflictTypeChanged ConflictReason = "type_changed"
)

// BranchConflict is one branch item that conflicts with live, with every reason found.
type BranchConflict struct {
	ItemID  int64
	Kind    Kind
	Key     string
	Reasons []ConflictReason
	// ClashID is the live entry holding the URL, for ConflictURLTaken.
	ClashID string
	// LiveToken is the live token the item was compared with, "" when none was read. Keep branch posts it back.
	LiveToken string
}

// BranchConflicts lists the items of the branch changeset csID that conflict
// with live, in item order. It works the conflicts out now, in a read-only
// transaction, and never writes.
func (e *Engine) BranchConflicts(ctx context.Context, csID int64) ([]BranchConflict, error) {
	tx, err := e.readTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin read: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only
	items, err := readBranchItems(ctx, tx, csID)
	if err != nil {
		return nil, err
	}
	live, err := liveTokens(ctx, tx, items)
	if err != nil {
		return nil, err
	}
	changed, err := changedTypes(ctx, tx, items)
	if err != nil {
		return nil, err
	}
	deleted := branchDeletedIDs(items)
	var out []BranchConflict
	for _, it := range items {
		c := BranchConflict{ItemID: it.ID, Kind: it.Kind, Key: it.TargetID}
		if c.Key == "" {
			c.Key = it.SourceKey
		}
		if tok, ok := live[it.ID]; ok && it.BaseToken != "" {
			c.LiveToken = tok
			switch {
			case tok == "":
				c.Reasons = append(c.Reasons, ConflictLiveGone)
			case tok != it.BaseToken:
				c.Reasons = append(c.Reasons, ConflictLiveChanged)
			}
		}
		if changed[it.ID] {
			c.Reasons = append(c.Reasons, ConflictTypeChanged)
		}
		clash, err := urlClash(ctx, tx, it, deleted)
		if err != nil {
			return nil, err
		}
		if clash != "" {
			c.Reasons = append(c.Reasons, ConflictURLTaken)
			c.ClashID = clash
		}
		if len(c.Reasons) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// readBranchItems loads the items of the changeset in item order.
func readBranchItems(ctx context.Context, q pgx.Tx, csID int64) ([]BranchItem, error) {
	rows, err := q.Query(ctx, branchItemSelect+` WHERE changeset_id = $1 ORDER BY seq`, csID)
	if err != nil {
		return nil, fmt.Errorf("failed to read the branch items: %w", err)
	}
	defer rows.Close()
	var items []BranchItem
	for rows.Next() {
		b, err := scanBranchItem(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read the branch items: %w", err)
		}
		items = append(items, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the branch items: %w", err)
	}
	return items, nil
}

// liveTokens is the live token of every item that has a target and a BaseToken,
// by item id ("" when the live object is gone). Table kinds are read in one
// query per kind. Settings kinds read the value without a row lock, because
// the transaction is read-only. Items it cannot read a token for are left out.
func liveTokens(ctx context.Context, tx pgx.Tx, items []BranchItem) (map[int64]string, error) {
	out := map[int64]string{}
	byKind := map[Kind][]BranchItem{}
	for _, it := range items {
		if it.TargetID == "" || it.BaseToken == "" {
			continue
		}
		if isSettingsKind(it.Kind) {
			v, err := settingLiveValue(ctx, tx, it.Kind, it.TargetID, false)
			if errors.Is(err, ErrInvalidItem) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out[it.ID] = SettingToken(v)
			continue
		}
		if _, ok := originTables[it.Kind]; ok {
			byKind[it.Kind] = append(byKind[it.Kind], it)
		}
	}
	for kind, group := range byKind {
		ids := make([]uuid.UUID, 0, len(group))
		byID := map[string][]int64{}
		for _, it := range group {
			id, err := uuid.Parse(it.TargetID)
			if err != nil {
				continue
			}
			ids = append(ids, id)
			byID[id.String()] = append(byID[id.String()], it.ID)
			out[it.ID] = ""
		}
		toks, err := tokensOf(ctx, tx, kind, ids)
		if err != nil {
			return nil, err
		}
		for id, tok := range toks {
			for _, itemID := range byID[id] {
				out[itemID] = tok
			}
		}
	}
	return out, nil
}

// tokensOf reads the live tokens of the objects of one table kind, by id.
func tokensOf(ctx context.Context, tx pgx.Tx, kind Kind, ids []uuid.UUID) (map[string]string, error) {
	toks := map[string]string{}
	if len(ids) == 0 {
		return toks, nil
	}
	var rows pgx.Rows
	var err error
	if kind == KindEntity {
		rows, err = tx.Query(ctx, `SELECT id::text, version, updated_at FROM hatamoto_entities WHERE id = ANY($1::uuid[])`, ids)
	} else {
		rows, err = tx.Query(ctx, `SELECT id::text, 0, COALESCE(updated_at, created_at) FROM `+originTables[kind]+` WHERE id = ANY($1::uuid[])`, ids)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read live tokens: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var version int
		var at time.Time
		if err := rows.Scan(&id, &version, &at); err != nil {
			return nil, fmt.Errorf("failed to read live tokens: %w", err)
		}
		if kind == KindEntity {
			toks[id] = EntityToken(version, at)
		} else {
			toks[id] = TimeToken(at)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read live tokens: %w", err)
	}
	return toks, nil
}

// changedTypes marks the entity items whose stored content type fingerprint no
// longer matches the live type. A missing type counts as changed; an item with
// no stored fingerprint counts as unchanged.
func changedTypes(ctx context.Context, tx pgx.Tx, items []BranchItem) (map[int64]bool, error) {
	slugs := map[string]bool{}
	for _, it := range items {
		if it.Kind == KindEntity && it.SchemaFP != "" {
			slugs[fingerprintSlug(it.SchemaFP)] = true
		}
	}
	out := map[int64]bool{}
	if len(slugs) == 0 {
		return out, nil
	}
	list := make([]string, 0, len(slugs))
	for s := range slugs {
		list = append(list, s)
	}
	rows, err := tx.Query(ctx, `SELECT slug, schema FROM hatamoto_entity_schemas WHERE slug = ANY($1)`, list)
	if err != nil {
		return nil, fmt.Errorf("failed to read the content types: %w", err)
	}
	defer rows.Close()
	current := map[string]string{}
	for rows.Next() {
		var slug string
		var raw []byte
		if err := rows.Scan(&slug, &raw); err != nil {
			return nil, fmt.Errorf("failed to read the content types: %w", err)
		}
		fp, err := entity.SchemaFingerprint(slug, raw)
		if err != nil {
			return nil, err
		}
		current[slug] = fp
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the content types: %w", err)
	}
	for _, it := range items {
		if it.Kind == KindEntity && it.SchemaFP != "" && current[fingerprintSlug(it.SchemaFP)] != it.SchemaFP {
			out[it.ID] = true
		}
	}
	return out, nil
}

// fingerprintSlug is the content type slug of a fingerprint "slug@xxxx".
func fingerprintSlug(fp string) string {
	if i := strings.LastIndex(fp, "@"); i >= 0 {
		return fp[:i]
	}
	return fp
}

// branchDeletedIDs lists the entities the branch deletes; they free their URL.
func branchDeletedIDs(items []BranchItem) []uuid.UUID {
	ids := []uuid.UUID{}
	for _, it := range items {
		if it.Kind != KindEntity || it.Op != OpDelete {
			continue
		}
		if id, err := uuid.Parse(it.TargetID); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// urlClash returns the id of the live entry that holds the slug an entity
// upsert item claims, "" when none does. The predicate follows the unique
// slug indexes and the und/language rule of the entity service.
func urlClash(ctx context.Context, tx pgx.Tx, it BranchItem, deleted []uuid.UUID) (string, error) {
	if it.Kind != KindEntity || it.Op != OpUpsert {
		return "", nil
	}
	var p entityPayload
	if err := decodePayload(it.Payload, &p); err != nil {
		return "", nil //nolint:nilerr // an unreadable payload claims no URL
	}
	if p.Schema == "" || p.Slug == "" {
		return "", nil
	}
	var self *uuid.UUID
	if it.TargetID != "" {
		id, err := uuid.Parse(it.TargetID)
		if err != nil {
			return "", nil //nolint:nilerr // not an entity id
		}
		self = &id
	}
	var clash string
	err := tx.QueryRow(ctx, `
		SELECT e.id::text FROM public.hatamoto_entities e
		JOIN public.hatamoto_entity_schemas s ON s.id = e.schema_id AND s.slug = $1
		WHERE e.slug = $2 AND e.variant_key IS NULL
		  AND ($3::uuid IS NULL OR e.id <> $3)
		  AND NOT (e.id = ANY($4::uuid[]))
		  AND (NOT e.slug_nested OR (NOT $5::bool AND COALESCE(e.parent_id, '00000000-0000-0000-0000-000000000000'::uuid)
		                                              = COALESCE($6::uuid, '00000000-0000-0000-0000-000000000000'::uuid)))
		  AND (e.locale = COALESCE(NULLIF($7::text, ''), public.hatamoto_site_language())
		       OR (e.locale = 'und') <> (COALESCE(NULLIF($7::text, ''), public.hatamoto_site_language()) = 'und'))
		LIMIT 1`,
		p.Schema, p.Slug, self, deleted, p.ParentKey != "", p.ParentID, p.Locale).Scan(&clash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to check the URL: %w", err)
	}
	return clash, nil
}
