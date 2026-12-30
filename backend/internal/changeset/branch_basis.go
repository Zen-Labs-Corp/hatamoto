package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/entity"
)

// schemaFingerprintTx is the fingerprint of the live content type slug, "" when the type does not exist.
func schemaFingerprintTx(ctx context.Context, q rowQuerier, slug string) (string, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT schema FROM hatamoto_entity_schemas WHERE slug = $1`, slug).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the content type: %w", err)
	}
	return entity.SchemaFingerprint(slug, jsontext.Value(raw))
}

// itemFingerprint is the content type fingerprint to store for an item: entity upserts only, "" otherwise.
// The type is the payload's schema, else the type of the live entity the item targets.
func itemFingerprint(ctx context.Context, q rowQuerier, it Item) (string, error) {
	if it.Kind != KindEntity || it.Op != OpUpsert {
		return "", nil
	}
	var p entityPayload
	if err := decodePayload(it.Payload, &p); err != nil {
		return "", err
	}
	slug := p.Schema
	if slug == "" && it.TargetID != "" {
		err := q.QueryRow(ctx, `SELECT s.slug FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON s.id = e.schema_id WHERE e.id = $1::uuid`,
			it.TargetID).Scan(&slug)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("failed to read the content type of the entity: %w", err)
		}
	}
	if slug == "" {
		return "", nil
	}
	return schemaFingerprintTx(ctx, q, slug)
}

// Since is the time the item was based on live: BasedAt, else the time inside
// BaseToken (entity and table kinds), else the zero time.
func (b BranchItem) Since() time.Time {
	if b.BasedAt != nil {
		return *b.BasedAt
	}
	if b.BaseToken == "" {
		return time.Time{}
	}
	if b.Kind == KindEntity {
		if _, t, err := parseEntityToken(b.BaseToken); err == nil && t != nil {
			return *t
		}
		return time.Time{}
	}
	if t, err := parseTime(b.BaseToken); err == nil && t != nil {
		return *t
	}
	return time.Time{}
}
