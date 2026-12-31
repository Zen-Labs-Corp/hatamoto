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
	clashes, err := urlClashesFor(ctx, tx, items, items)
	if err != nil {
		return nil, err
	}
	return buildBranchConflicts(items, live, changed, clashes), nil
}

// BranchItemConflict checks a single item of branch changeset csID for
// conflicts (one token lookup, one content-type fingerprint lookup, one URL
// clash check). Returns nil, nil when the item is not found or has no conflict.
func (e *Engine) BranchItemConflict(ctx context.Context, csID int64, itemID int64) (*BranchConflict, error) {
	tx, err := e.readTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin read: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only
	items, err := readBranchItems(ctx, tx, csID)
	if err != nil {
		return nil, err
	}
	var target *BranchItem
	for i := range items {
		if items[i].ID == itemID {
			target = &items[i]
			break
		}
	}
	if target == nil {
		return nil, nil
	}
	single := []BranchItem{*target}
	live, err := liveTokens(ctx, tx, single)
	if err != nil {
		return nil, err
	}
	changed, err := changedTypes(ctx, tx, single)
	if err != nil {
		return nil, err
	}
	clashes, err := urlClashesFor(ctx, tx, single, items)
	if err != nil {
		return nil, err
	}
	list := buildBranchConflicts(single, live, changed, clashes)
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

func buildBranchConflicts(items []BranchItem, live map[int64]string, changed map[int64]bool, clashes map[int64]string) []BranchConflict {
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
		if clash := clashes[it.ID]; clash != "" {
			c.Reasons = append(c.Reasons, ConflictURLTaken)
			c.ClashID = clash
		}
		if len(c.Reasons) > 0 {
			out = append(out, c)
		}
	}
	return out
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

type urlClaim struct {
	itemID    int64
	key       string
	self      *uuid.UUID
	schema    string
	slug      string
	locale    string
	parent    *uuid.UUID
	parentKey string
}

func extractURLClaims(items []BranchItem) []urlClaim {
	claims := make([]urlClaim, 0, len(items))
	for _, it := range items {
		if it.Kind != KindEntity || it.Op != OpUpsert {
			continue
		}
		var p entityPayload
		if err := decodePayload(it.Payload, &p); err != nil || p.Schema == "" || p.Slug == "" {
			continue // an unreadable payload claims no URL
		}
		var self *uuid.UUID
		if it.TargetID != "" {
			id, err := uuid.Parse(it.TargetID)
			if err != nil {
				continue // not an entity id
			}
			self = &id
		}
		key := it.TargetID
		if key == "" {
			key = it.SourceKey
		}
		if key == "" {
			key = fmt.Sprintf("item:%d", it.ID)
		}
		claims = append(claims, urlClaim{
			itemID:    it.ID,
			key:       key,
			self:      self,
			schema:    p.Schema,
			slug:      p.Slug,
			locale:    p.Locale,
			parent:    p.ParentID,
			parentKey: p.ParentKey,
		})
	}
	return claims
}

// branchExcludedLiveIDs lists the live entity ids whose live URL should not be
// compared against branch claims: entries deleted on the branch (they free their
// URL) and entries updated on the branch with a valid URL payload (their branch
// URL is checked by branchPeerURLClashes instead of their stale live row).
func branchExcludedLiveIDs(items []BranchItem) []uuid.UUID {
	ids := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, it := range items {
		if it.Kind != KindEntity {
			continue
		}
		switch it.Op {
		case OpDelete:
			if id, err := uuid.Parse(it.TargetID); err == nil && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		case OpUpsert:
			if it.TargetID == "" {
				continue
			}
			id, err := uuid.Parse(it.TargetID)
			if err != nil || seen[id] {
				continue
			}
			var p entityPayload
			if err := decodePayload(it.Payload, &p); err != nil || p.Schema == "" || p.Slug == "" {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func sameUUIDPtr(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// branchPeerURLClashes checks each claim in checked against every other claim
// in peers for the same schema, slug, parent (when the schema uses nested
// slugs), and conflicting locale.
func branchPeerURLClashes(checked []urlClaim, peers []urlClaim, nestedBySchema map[string]bool, siteLang string) map[int64]string {
	out := map[int64]string{}
	for _, a := range checked {
		locA := a.locale
		if locA == "" {
			locA = siteLang
		}
		isNested := nestedBySchema[a.schema]
		for _, b := range peers {
			if a.itemID == b.itemID {
				continue
			}
			if a.self != nil && b.self != nil && *a.self == *b.self {
				continue
			}
			if a.schema != b.schema || a.slug != b.slug {
				continue
			}
			if isNested {
				if a.parentKey != "" || b.parentKey != "" {
					if a.parentKey == "" || a.parentKey != b.parentKey {
						continue
					}
				} else if !sameUUIDPtr(a.parent, b.parent) {
					continue
				}
			}
			locB := b.locale
			if locB == "" {
				locB = siteLang
			}
			if locA == locB || (locA == "und") != (locB == "und") {
				out[a.itemID] = b.key
				break
			}
		}
	}
	return out
}

// urlClashesFor returns, by item id, the id/key of the live entry or peer
// branch item that holds the slug an entity upsert item in checked claims;
// items whose URL is free are left out. allItems provides the branch context
// (deleted/moved live rows and peer branch claims).
func urlClashes(ctx context.Context, tx pgx.Tx, items []BranchItem, deleted []uuid.UUID) (map[int64]string, error) {
	excluded := branchExcludedLiveIDs(items)
	seen := make(map[uuid.UUID]bool, len(excluded))
	for _, id := range excluded {
		seen[id] = true
	}
	for _, id := range deleted {
		if !seen[id] {
			seen[id] = true
			excluded = append(excluded, id)
		}
	}
	return urlClashesWithExcluded(ctx, tx, items, items, excluded)
}

func urlClashesFor(ctx context.Context, tx pgx.Tx, checked []BranchItem, allItems []BranchItem) (map[int64]string, error) {
	return urlClashesWithExcluded(ctx, tx, checked, allItems, branchExcludedLiveIDs(allItems))
}

func urlClashesWithExcluded(ctx context.Context, tx pgx.Tx, checked []BranchItem, allItems []BranchItem, excluded []uuid.UUID) (map[int64]string, error) {
	out := map[int64]string{}
	claims := extractURLClaims(checked)
	if len(claims) == 0 {
		return out, nil
	}
	ords := make([]int64, 0, len(claims))
	schemas := make([]string, 0, len(claims))
	slugs := make([]string, 0, len(claims))
	locales := make([]string, 0, len(claims))
	selves := make([]*uuid.UUID, 0, len(claims))
	parents := make([]*uuid.UUID, 0, len(claims))
	nested := make([]bool, 0, len(claims))
	for _, c := range claims {
		ords = append(ords, c.itemID)
		schemas = append(schemas, c.schema)
		slugs = append(slugs, c.slug)
		locales = append(locales, c.locale)
		selves = append(selves, c.self)
		parents = append(parents, c.parent)
		nested = append(nested, c.parentKey != "")
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (c.ord) c.ord, e.id::text
		FROM unnest($1::bigint[], $2::text[], $3::text[], $4::uuid[], $5::uuid[], $6::bool[], $7::text[])
		     AS c(ord, schema, slug, self, parent, nested, locale)
		JOIN public.hatamoto_entity_schemas s ON s.slug = c.schema
		JOIN public.hatamoto_entities e ON e.schema_id = s.id AND e.slug = c.slug
		WHERE e.variant_key IS NULL
		  AND (c.self IS NULL OR e.id <> c.self)
		  AND NOT (e.id = ANY(COALESCE($8::uuid[], '{}')))
		  AND (NOT e.slug_nested OR (NOT c.nested AND COALESCE(e.parent_id, '00000000-0000-0000-0000-000000000000'::uuid)
		                                              = COALESCE(c.parent, '00000000-0000-0000-0000-000000000000'::uuid)))
		  AND (e.locale = COALESCE(NULLIF(c.locale, ''), public.hatamoto_site_language())
		       OR (e.locale = 'und') <> (COALESCE(NULLIF(c.locale, ''), public.hatamoto_site_language()) = 'und'))
		ORDER BY c.ord, e.id`,
		ords, schemas, slugs, selves, parents, nested, locales, excluded)
	if err != nil {
		return nil, fmt.Errorf("failed to check the URLs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ord int64
		var clash string
		if err := rows.Scan(&ord, &clash); err != nil {
			return nil, fmt.Errorf("failed to check the URLs: %w", err)
		}
		out[ord] = clash
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to check the URLs: %w", err)
	}

	peers := extractURLClaims(allItems)
	if len(peers) > 1 {
		uniqueSchemas := make([]string, 0, len(claims))
		seenSchema := map[string]bool{}
		for _, c := range claims {
			if !seenSchema[c.schema] {
				seenSchema[c.schema] = true
				uniqueSchemas = append(uniqueSchemas, c.schema)
			}
		}
		nestedBySchema := map[string]bool{}
		var siteLang string
		srows, err := tx.Query(ctx, `
			SELECT s.slug, public.entity_schema_nested(s.settings), public.hatamoto_site_language()
			FROM public.hatamoto_entity_schemas s
			WHERE s.slug = ANY($1)`, uniqueSchemas)
		if err != nil {
			return nil, fmt.Errorf("failed to read schema URL rules: %w", err)
		}
		defer srows.Close()
		for srows.Next() {
			var slug string
			var isNested bool
			var lang string
			if err := srows.Scan(&slug, &isNested, &lang); err != nil {
				return nil, fmt.Errorf("failed to read schema URL rules: %w", err)
			}
			nestedBySchema[slug] = isNested
			siteLang = lang
		}
		if err := srows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read schema URL rules: %w", err)
		}
		for id, clash := range branchPeerURLClashes(claims, peers, nestedBySchema, siteLang) {
			if _, exists := out[id]; !exists {
				out[id] = clash
			}
		}
	}
	return out, nil
}
