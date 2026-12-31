package refindex

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Querier is what a pgx.Tx (or a savepoint) offers. Every sync statement runs on
// the caller's transaction, so a rolled-back save leaves the index unchanged.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// EmbedsFunc returns the entry embeds found in one entity's stored attributes:
// Path is the embedded field path, Value the entry id.
type EmbedsFunc func(attributes jsontext.Value) []Ref

// embedsOf is set once at init by internal/entity (refindex cannot import it); nil means no embed rows.
var embedsOf EmbedsFunc

// SetEmbeds registers the embed extractor. Call it only from a package init.
func SetEmbeds(fn EmbedsFunc) { embedsOf = fn }

// refRow is one row to insert; userEntity is uuid.Nil unless the user is an entity.
type refRow struct {
	userID     string
	path       string
	locale     string
	target     uuid.UUID
	userEntity uuid.UUID
}

// DeleteUserTx removes every row of one user.
func DeleteUserTx(ctx context.Context, q Querier, kind, userID string) error {
	if _, err := q.Exec(ctx, `DELETE FROM hatamoto_entry_refs WHERE user_kind = $1 AND user_id = $2`, kind, userID); err != nil {
		return fmt.Errorf("failed to clear %s refs of %s: %w", kind, userID, err)
	}
	return nil
}

// SyncEntitiesTx rewrites the rows of the given using entities from their stored
// attributes. An id with no row, or one in Trash, leaves no rows (a restore indexes it again). The entities are locked FOR
// SHARE before any index row is touched, so a concurrent rebuild waits for the
// save (the save's own order: entity row first, index rows second).
func SyncEntitiesTx(ctx context.Context, q Querier, ids ...uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	userIDs := make([]string, len(ids))
	for i, id := range ids {
		userIDs[i] = id.String()
	}
	type user struct {
		id         uuid.UUID
		locale     string
		attributes jsontext.Value
		schema     jsontext.Value
	}
	rows, err := q.Query(ctx, `
		SELECT e.id, e.locale, e.attributes, s.schema
		FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
		WHERE e.id = ANY($1) AND e.status <> 'trashed' ORDER BY e.id FOR SHARE OF e`, ids)
	if err != nil {
		return fmt.Errorf("failed to read entities for the ref index: %w", err)
	}
	var users []user
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.id, &u.locale, &u.attributes, &u.schema); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan an entity for the ref index: %w", err)
		}
		users = append(users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read entities for the ref index: %w", err)
	}
	// Locked first, as a save locks its entity before touching the index: the
	// other order deadlocks a rebuild batch with a save. The DELETE then also
	// sees the rows a save committed meanwhile.
	if _, err := q.Exec(ctx, `DELETE FROM hatamoto_entry_refs WHERE user_kind = ANY($1::text[]) AND user_id = ANY($2::text[])`,
		[]string{KindEntity, KindEmbed}, userIDs); err != nil {
		return fmt.Errorf("failed to clear entity refs: %w", err)
	}

	type found struct {
		user int
		Ref
	}
	var all []found
	var slugs []string
	seenSlug := map[string]bool{}
	for i, u := range users {
		for _, r := range Walk(u.schema, u.attributes) {
			all = append(all, found{i, r})
			if _, err := uuid.Parse(r.Value); err != nil && !seenSlug[r.Value] {
				seenSlug[r.Value] = true
				slugs = append(slugs, r.Value)
			}
		}
	}
	bySlug, err := resolveSlugs(ctx, q, slugs)
	if err != nil {
		return err
	}
	var out []refRow
	for _, f := range all {
		target, err := uuid.Parse(f.Value)
		if err != nil {
			t, ok := bySlug[f.Value]
			if !ok {
				continue
			}
			target = t
		}
		u := users[f.user]
		out = append(out, refRow{userID: u.id.String(), path: f.Path, locale: u.locale, target: target, userEntity: u.id})
	}
	if err := insertRows(ctx, q, KindEntity, out); err != nil {
		return err
	}
	if embedsOf == nil {
		return nil
	}
	var embeds []refRow
	for _, u := range users {
		n := 0
		for _, r := range embedsOf(u.attributes) {
			target, err := uuid.Parse(r.Value)
			if err != nil {
				continue
			}
			if n++; n > MaxRefsPerUser {
				break
			}
			embeds = append(embeds, refRow{userID: u.id.String(), path: r.Path, locale: u.locale, target: target, userEntity: u.id})
		}
	}
	return insertRows(ctx, q, KindEmbed, embeds)
}

// resolveSlugs maps each slug to the newest published entity with that slug,
// across schemas (the rule the render path uses for a slug reference).
func resolveSlugs(ctx context.Context, q Querier, slugs []string) (map[string]uuid.UUID, error) {
	out := make(map[string]uuid.UUID, len(slugs))
	if len(slugs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT ON (slug) slug, id FROM hatamoto_entities
		WHERE status = 'published' AND slug = ANY($1)
		ORDER BY slug, published_at DESC NULLS LAST, created_at DESC, id`, slugs)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve reference slugs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		var id uuid.UUID
		if err := rows.Scan(&slug, &id); err != nil {
			return nil, fmt.Errorf("failed to scan a reference slug: %w", err)
		}
		out[slug] = id
	}
	return out, rows.Err()
}

func insertRows(ctx context.Context, q Querier, kind string, rows []refRow) error {
	if len(rows) == 0 {
		return nil
	}
	userIDs := make([]string, len(rows))
	paths := make([]string, len(rows))
	locales := make([]string, len(rows))
	targets := make([]uuid.UUID, len(rows))
	userEntities := make([]*uuid.UUID, len(rows))
	for i, r := range rows {
		userIDs[i], paths[i], locales[i], targets[i] = r.userID, r.path, r.locale, r.target
		if r.userEntity != uuid.Nil {
			id := r.userEntity
			userEntities[i] = &id
		}
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, locale, target_entity_id, user_entity_id)
		SELECT $1, u, p, l, t, e FROM unnest($2::text[], $3::text[], $4::text[], $5::uuid[], $6::uuid[]) AS x(u, p, l, t, e)
		ON CONFLICT DO NOTHING`, kind, userIDs, paths, locales, targets, userEntities); err != nil {
		return fmt.Errorf("failed to write %s refs: %w", kind, err)
	}
	return nil
}

// SyncMenuTx rewrites the rows of one menu: one per item that links to an entry.
func SyncMenuTx(ctx context.Context, q Querier, menuID uuid.UUID) error {
	if err := DeleteUserTx(ctx, q, KindMenuItem, menuID.String()); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, locale, target_entity_id, user_entity_id)
		SELECT $1, menu_id::text, id::text, '', entity_id, NULL
		FROM hatamoto_menu_items WHERE menu_id = $2 AND link_type = 'entity' AND entity_id IS NOT NULL
		ON CONFLICT DO NOTHING`, KindMenuItem, menuID); err != nil {
		return fmt.Errorf("failed to write menu refs: %w", err)
	}
	return nil
}

// SyncThemeTx rewrites the rows of one theme from its stored settings, read
// against the settings_schema of the installed theme package. Only id values are
// indexed (the settings form stores ids).
func SyncThemeTx(ctx context.Context, q Querier, theme string) error {
	if err := DeleteUserTx(ctx, q, KindThemeSetting, theme); err != nil {
		return err
	}
	var schema, settings jsontext.Value
	err := q.QueryRow(ctx, `SELECT manifest->'settings_schema' FROM hatamoto_packages WHERE kind = 'theme' AND name = $1`, theme).Scan(&schema)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("failed to read the settings schema of %s: %w", theme, err)
	}
	err = q.QueryRow(ctx, `SELECT settings FROM hatamoto_theme_settings WHERE theme = $1`, theme).Scan(&settings)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("failed to read the settings of %s: %w", theme, err)
	}
	var out []refRow
	for _, r := range Walk(schema, settings) {
		if id, err := uuid.Parse(r.Value); err == nil {
			out = append(out, refRow{userID: theme, path: r.Path, target: id})
		}
	}
	return insertRows(ctx, q, KindThemeSetting, out)
}
