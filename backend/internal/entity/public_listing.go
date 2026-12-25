package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"hatamoto.dev/core/internal/contentsource"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

// ListFilter narrows a public listing. Only published base rows (never
// variants) are listed; every set field must match.
type ListFilter struct {
	// SchemaSlugs restricts to these schemas (empty: any schema).
	SchemaSlugs []string
	// TermID restricts to entities attached to the term.
	TermID uuid.UUID
	// AuthorID restricts to entities written by this author.
	AuthorID uuid.UUID
	// PersonID restricts to entities credited to this person.
	PersonID uuid.UUID
	// Search is a websearch-syntax query matched against the entity's
	// full-text vector (name, excerpt, content), best match first; words
	// inside Japanese, Chinese and Korean text match too (search_cjk.go). Entities
	// marked no_index never appear in search results.
	Search string
	// ExcludeOptedOut leaves out entities the owner kept out of AI feeds
	// (attributes.seo.include_in_llms_txt = false) and noindex entities
	// (NoIndexSQL): the public content API and the knowledge graph list the
	// same set, and the total stays exact.
	ExcludeOptedOut bool
	// ExcludeSchemaSlugs leaves entities of these schemas out of a Search; it
	// is how noindex types stay out of site search results and their paging.
	ExcludeSchemaSlugs []string
	// Attr restricts to entities whose attribute Attr equals AttrEq (a string,
	// or the number/boolean AttrEq spells, or an array containing that value), or that have the attribute at all
	// when AttrEq is empty and AttrEqSet is false. With AttrEqSet an empty
	// AttrEq matches the empty string only. The match is a JSONB containment test (@>), served
	// by the GIN index on attributes. An invalid key matches nothing.
	Attr, AttrEq string
	AttrEqSet    bool
	// RangeAttr with RangeMin and/or RangeMax keeps entities whose numeric
	// attribute RangeAttr is >= RangeMin and < RangeMax (a nil bound is open).
	// Entities whose attribute is not a plain number never match; an invalid
	// key matches nothing.
	RangeAttr          string
	RangeMin, RangeMax *float64
	// Conds are ANDed with every other field; an invalid key or a value of the
	// wrong kind matches nothing, and an entity lacking the attribute never
	// matches (CondNe included); CondNe also excludes an array holding the value.
	Conds []AttrCond
	// IncludeScheduled adds scheduled entities (published_at is their date) to
	// the published ones. Drafts and archived entities never appear.
	IncludeScheduled bool
	// Order is "" (newest first), "-published_at", "published_at", "name",
	// "-name", "updated_at", "-updated_at", "manual" (the stored order, ties by
	// created_at then id), "-manual", "attr:<key>" or "-attr:<key>" (numeric values sort as numbers,
	// before the rest; entities lacking the attribute last). Anything else
	// gives the default order.
	Order string
	// ExcludeID leaves this entity out (e.id <> ExcludeID) when set.
	ExcludeID uuid.UUID
	// IDs restricts to these ids when non-nil; an empty non-nil slice matches
	// nothing.
	IDs []uuid.UUID
	// Slugs restricts to entities with one of these slugs when non-nil (any
	// schema and visible locale, so one slug can match several rows); an empty
	// non-nil slice matches nothing.
	Slugs []string
	// Offset skips this many more rows on top of (page-1)*perPage; clamped to
	// 0..MaxListOffset. The returned total stays the raw match count.
	Offset int
}

// MaxListOffset caps ListFilter.Offset.
const MaxListOffset = 1000

// attrKeyRE is a valid attribute key for Attr and "attr:<key>" orders.
var attrKeyRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidAttrKey reports whether k can be used as a filter or order attribute.
func ValidAttrKey(k string) bool { return attrKeyRE.MatchString(k) }

// attrNumberRE matches the text of a plain decimal number.
const attrNumberRE = `^-?[0-9]+(\.[0-9]+)?$`

// orderSQL is the ORDER BY of a listing for spec; arg binds a parameter.
func orderSQL(spec string, arg func(any) string) string {
	const newest = "e.published_at DESC NULLS LAST, e.created_at DESC, e.id"
	dir := "ASC"
	if strings.HasPrefix(spec, "-") {
		dir, spec = "DESC", spec[1:]
	}
	switch {
	case spec == "published_at":
		return "e.published_at " + dir + " NULLS LAST, e.created_at " + dir + ", e.id"
	case spec == "updated_at":
		return "e.updated_at " + dir + ", e.id"
	case spec == "name":
		return "e.name " + dir + ", e.id"
	case spec == "manual":
		return "e.sort_order " + dir + ", e.created_at " + dir + ", e.id " + dir
	case strings.HasPrefix(spec, "attr:") && ValidAttrKey(spec[5:]):
		k := arg(spec[5:])
		return "CASE WHEN e.attributes->>" + k + "::text ~ '" + attrNumberRE + "' THEN (e.attributes->>" + k + "::text)::numeric END " +
			dir + " NULLS LAST, e.attributes->>" + k + "::text " + dir + " NULLS LAST, " + newest
	}
	return newest
}

// numericAttrSQL is the numeric value of the attribute whose key is the
// placeholder k (NULL when the attribute is absent or not a plain number).
func numericAttrSQL(k string) string {
	return "CASE WHEN e.attributes->>" + k + "::text ~ '" + attrNumberRE + "' THEN (e.attributes->>" + k + "::text)::numeric END"
}

// rangeSQL returns the WHERE terms of f's numeric range filter (none when it
// has no bound); arg binds a parameter.
func rangeSQL(f ListFilter, arg func(any) string) []string {
	if f.RangeAttr == "" || (f.RangeMin == nil && f.RangeMax == nil) {
		return nil
	}
	if !ValidAttrKey(f.RangeAttr) {
		return []string{"FALSE"}
	}
	k := arg(f.RangeAttr)
	var out []string
	if f.RangeMin != nil {
		out = append(out, numericAttrSQL(k)+" >= "+arg(*f.RangeMin)+"::numeric")
	}
	if f.RangeMax != nil {
		out = append(out, numericAttrSQL(k)+" < "+arg(*f.RangeMax)+"::numeric")
	}
	return out
}

// AttrOp is one comparison of an AttrCond.
type AttrOp uint8

// The comparisons of an AttrCond.
const (
	CondEq     AttrOp = iota + 1 // attributes[Key] equals Text (number and boolean spellings too)
	CondNe                       // the attribute is present and not equal to Text
	CondLt                       // numeric attribute < Num
	CondLe                       // numeric attribute <= Num
	CondGt                       // numeric attribute > Num
	CondGe                       // numeric attribute >= Num
	CondDateGe                   // ISO date attribute >= Text (YYYY-MM-DD)
	CondDateLt                   // ISO date attribute < Text
	CondDateLe                   // ISO date attribute <= Text
)

// AttrCond is one condition on a top-level attribute.
type AttrCond struct {
	Key  string
	Op   AttrOp
	Text string
	Num  float64
}

// isoDateRE is the text form of a date attribute and of a date condition value.
var isoDateRE = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// isoDateSQL is the pattern guard of the date comparisons.
const isoDateSQL = `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`

// condSQL returns the WHERE terms of f.Conds; arg binds a parameter.
func condSQL(f ListFilter, arg func(any) string) []string {
	out := make([]string, 0, len(f.Conds))
	for _, c := range f.Conds {
		out = append(out, c.sql(arg))
	}
	return out
}

func (c AttrCond) sql(arg func(any) string) string {
	if !ValidAttrKey(c.Key) {
		return "FALSE"
	}
	switch c.Op {
	case CondEq, CondNe:
		has := ""
		if c.Op == CondNe {
			has = "e.attributes ? " + arg(c.Key) + "::text AND NOT "
		}
		var alts []string
		for _, doc := range attrContains(c.Key, c.Text) {
			alts = append(alts, "e.attributes @> "+arg(doc)+"::jsonb")
		}
		if len(alts) == 0 {
			alts = []string{"FALSE"}
		}
		match := "(" + strings.Join(alts, " OR ") + ")"
		if c.Op == CondEq {
			return match
		}
		return "(" + has + match + ")"
	case CondLt, CondLe, CondGt, CondGe:
		cmp := map[AttrOp]string{CondLt: " < ", CondLe: " <= ", CondGt: " > ", CondGe: " >= "}[c.Op]
		k := arg(c.Key)
		return numericAttrSQL(k) + cmp + arg(c.Num) + "::numeric"
	case CondDateGe, CondDateLt, CondDateLe:
		if !isoDateRE.MatchString(c.Text) {
			return "FALSE"
		}
		cmp := map[AttrOp]string{CondDateGe: " >= ", CondDateLt: " < ", CondDateLe: " <= "}[c.Op]
		k := arg(c.Key)
		return "(e.attributes->>" + k + "::text ~ '" + isoDateSQL + "' AND e.attributes->>" + k + "::text" + cmp + arg(c.Text) + "::text)"
	}
	return "FALSE"
}

// attrContains are the JSONB documents an attribute equal to v matches: the
// scalar spellings of v, then each one wrapped in a one-element array, so an
// array attribute (a checkbox list) matches when it contains v (@> is element
// containment).
func attrContains(key, v string) []string {
	forms := []any{v}
	// NaN and Inf parse but are not JSON numbers: they stay plain strings.
	if f, err := strconv.ParseFloat(v, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && strconv.FormatFloat(f, 'f', -1, 64) == v {
		forms = append(forms, jsontext.Value(v))
	}
	if v == "true" || v == "false" {
		forms = append(forms, v == "true")
	}
	out := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		if b, err := jsonx.Marshal(map[string]any{key: f}); err == nil {
			out = append(out, string(b))
		}
	}
	for _, f := range forms {
		if b, err := jsonx.Marshal(map[string]any{key: []any{f}}); err == nil {
			out = append(out, string(b))
		}
	}
	return out
}

// ListPublishedFiltered returns one page of published entities matching f and
// the total number of matches. Without a search the order is newest first.
func (r *PostgresPublicRepository) ListPublishedFiltered(ctx context.Context, f ListFilter, page, perPage int) ([]*Entity, int, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to acquire connection: %w", err)
	}
	defer conn.Release()

	page = max(page, 1)
	if perPage < 1 || perPage > 100 {
		perPage = 12
	}

	status := "e.status = 'published'"
	if f.IncludeScheduled {
		status = "e.status IN ('published', 'scheduled')"
	}
	var (
		where []string
		args  []any
	)
	rank := ""
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where = []string{status, "e.variant_key IS NULL", HiddenPersonFor(arg(VisibleLocales(ctx)))}
	if f.Attr != "" {
		switch {
		case !ValidAttrKey(f.Attr):
			where = append(where, "FALSE")
		case f.AttrEq == "" && !f.AttrEqSet:
			where = append(where, "e.attributes ? "+arg(f.Attr)+"::text")
		default:
			var alts []string
			for _, doc := range attrContains(f.Attr, f.AttrEq) {
				alts = append(alts, "e.attributes @> "+arg(doc)+"::jsonb")
			}
			if len(alts) == 0 {
				alts = []string{"FALSE"}
			}
			where = append(where, "("+strings.Join(alts, " OR ")+")")
		}
	}
	where = append(where, rangeSQL(f, arg)...)
	where = append(where, condSQL(f, arg)...)
	if len(f.SchemaSlugs) > 0 {
		where = append(where, "s.slug = ANY("+arg(f.SchemaSlugs)+")")
	}
	if f.TermID != uuid.Nil {
		where = append(where, "EXISTS (SELECT 1 FROM hatamoto_entity_terms et WHERE et.entity_id = e.id AND et.term_id = "+arg(f.TermID)+")")
	}
	if f.AuthorID != uuid.Nil {
		where = append(where, "e.author_id = "+arg(f.AuthorID))
	}
	if f.PersonID != uuid.Nil {
		where = append(where, "e.byline_person_id = "+arg(f.PersonID))
	}
	if f.ExcludeID != uuid.Nil {
		where = append(where, "e.id <> "+arg(f.ExcludeID))
	}
	if f.IDs != nil {
		where = append(where, "e.id = ANY("+arg(f.IDs)+")")
	}
	if f.Slugs != nil {
		where = append(where, "e.slug = ANY("+arg(f.Slugs)+")")
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		// A query with Japanese, Chinese or Korean text matches the bigram
		// index of those runs (search_cjk.go); any other query is read by
		// websearch_to_tsquery exactly as before.
		var tsq string
		if cjk := segmentlessTSQuery(q); cjk != "" {
			tsq = "to_tsquery('simple', " + arg(cjk) + ")"
		} else {
			tsq = "websearch_to_tsquery('simple', " + arg(q) + ")"
		}
		where = append(where,
			"e.search_vector @@ "+tsq,
			"NOT "+NoIndexSQL)
		if len(f.ExcludeSchemaSlugs) > 0 {
			where = append(where, "s.slug <> ALL("+arg(f.ExcludeSchemaSlugs)+")")
		}
		rank = "ts_rank(e.search_vector, " + tsq + ") DESC, "
	}
	if f.ExcludeOptedOut {
		where = append(where, "NOT "+OptedOutSQL, "NOT "+NoIndexSQL)
	}
	cond := strings.Join(where, " AND ")
	from := `FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON e.schema_id = s.id WHERE ` + cond

	var total int
	if err := conn.QueryRow(ctx, contentsource.Shadow(ctx, "SELECT COUNT(*) "+from), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count entities: %w", err)
	}
	order := rank + orderSQL(f.Order, arg) // after the count: its parameters are not part of it
	limit, offset := arg(perPage), arg((page-1)*perPage+min(max(f.Offset, 0), MaxListOffset))
	rows, err := conn.Query(ctx, contentsource.Shadow(ctx, `
		SELECT e.id, e.schema_id, e.name, e.slug, e.locale, e.status, e.attributes, e.metadata,
			e.version, e.created_by, e.updated_by, e.created_at, e.updated_at, e.published_at,
			COALESCE(e.editorial, '{}'::jsonb),
			e.parent_id,
			s.id, s.name, s.slug, s.description, s.schema, s.is_builtin, s.created_at, s.updated_at, s.settings
		`+from+` ORDER BY `+order+` LIMIT `+limit+` OFFSET `+offset), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list entities: %w", err)
	}
	defer rows.Close()

	items := []*Entity{}
	for rows.Next() {
		var e Entity
		var s EntitySchema
		if err := rows.Scan(
			&e.ID, &e.SchemaID, &e.Name, &e.Slug, &e.Locale, &e.Status, &e.Attributes, &e.Metadata,
			&e.Version, &e.CreatedBy, &e.UpdatedBy, &e.CreatedAt, &e.UpdatedAt, &e.PublishedAt,
			&e.Editorial,
			&e.ParentID,
			&s.ID, &s.Name, &s.Slug, &s.Description, &s.Schema, &s.IsBuiltin, &s.CreatedAt, &s.UpdatedAt, &s.Settings,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan entity: %w", err)
		}
		e.Schema = &s
		items = append(items, &e)
	}
	return items, total, rows.Err()
}

// OptedOutSQL is true for an entity row aliased e whose owner turned off
// "Include in /llms.txt". It compares the stored JSON instead of casting it,
// so a malformed value never fails the query; only the boolean false opts out,
// as in the Go check the single-entry reads use.
const OptedOutSQL = `COALESCE(e.attributes->'seo'->'include_in_llms_txt' = 'false'::jsonb, false)`

// NoIndexSQL is true for an entity row aliased e that must stay out of
// sitemaps and search: metadata.no_index, attributes.no_index or an
// attributes.seo.robots value containing "noindex".
const NoIndexSQL = `(COALESCE(e.metadata->>'no_index', 'false') = 'true'
	OR COALESCE(e.attributes->>'no_index', 'false') = 'true'
	OR COALESCE(e.attributes->'seo'->>'robots', '') ILIKE '%noindex%')`

// HiddenPersonFor returns the public visibility predicate (schema aliased s,
// entity e); ph is the placeholder of a text[] argument holding the visible
// locales (bind VisibleLocales(ctx); a NULL argument means the site language).
// It is false for a person entity whose attributes.public is not true, and
// for any entity of the built-in block or theme_part type whatever its status
// (they are used by reference, never served). Every public read adds it, so
// these are absent from pages, sitemaps, llms.txt, search, theme queries and
// MCP public search alike.
//
// It also hides every entity whose locale is not visible: without a locale
// scope that is every locale but the site language, so other locales are
// stored but not public.
func HiddenPersonFor(ph string) string {
	return `((s.slug <> 'person' OR COALESCE(e.attributes->>'public', 'false') = 'true')
	AND NOT (s.is_builtin AND s.slug IN ('block', 'theme_part'))
	AND ` + visibleLocaleSQL(ph) + `)`
}

// scopedLocaleFirstSQL orders the rows of the scoped locale (the first visible
// locale) before shared ones, so an unprefixed path that both the default
// locale and shared content serve answers with the default locale's row. Every
// row ties without a scope.
func scopedLocaleFirstSQL(ph string) string {
	return `(e.locale = COALESCE((` + ph + `::text[])[1], e.locale)) DESC`
}

// visibleLocaleSQL is the locale term of HiddenPersonFor for queries that do
// not join the schema.
func visibleLocaleSQL(ph string) string {
	return `e.locale = ANY(COALESCE(` + ph + `::text[], ARRAY[(SELECT public.hatamoto_site_language())]))`
}

// AttrValueCount is one distinct attribute value and how many published
// entities carry it.
type AttrValueCount struct {
	Value string
	Count int
}

// ListAttrValues returns the distinct non-empty string values of the
// attribute attrKey across the published base entities of the given schemas,
// with counts, sorted by value, at most limit (1..500). Entities where the
// attribute is not a string are ignored. One aggregate query; the key
// presence test uses the GIN index on attributes.
func (r *PostgresPublicRepository) ListAttrValues(ctx context.Context, schemaSlugs []string, attrKey string, limit int) ([]AttrValueCount, error) {
	if !ValidAttrKey(attrKey) || len(schemaSlugs) == 0 {
		return nil, nil
	}
	limit = min(max(limit, 1), 500)
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire connection: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, contentsource.Shadow(ctx, `
		SELECT e.attributes->>$2::text AS v, COUNT(*)
		FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON e.schema_id = s.id
		WHERE s.slug = ANY($1) AND e.status = 'published' AND e.variant_key IS NULL
		  AND `+HiddenPersonFor("$4")+`
		  AND e.attributes ? $2::text
		  AND jsonb_typeof(e.attributes->$2::text) = 'string'
		  AND e.attributes->>$2::text <> ''
		GROUP BY v ORDER BY v LIMIT $3`), schemaSlugs, attrKey, limit, VisibleLocales(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list attribute values: %w", err)
	}
	defer rows.Close()
	var out []AttrValueCount
	for rows.Next() {
		var c AttrValueCount
		if err := rows.Scan(&c.Value, &c.Count); err != nil {
			return nil, fmt.Errorf("failed to scan attribute value: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GroupBucket is one numeric bucket of an attribute: N = floor(value/divisor),
// the number of published entities in it and the newest update among them.
type GroupBucket struct {
	N      int64
	Count  int
	Newest time.Time
}

// ArchiveGroupBuckets returns the non-empty buckets of the numeric attribute
// attr (non-negative plain numbers only) across the published base entities of
// the given schemas, bucket = floor(value/divisor), newest bucket first. It
// applies the same visibility rules as ListPublishedFiltered. An invalid key,
// a divisor below 1 or no schemas gives none.
func (r *PostgresPublicRepository) ArchiveGroupBuckets(ctx context.Context, schemaSlugs []string, attr string, divisor int64) ([]GroupBucket, error) {
	if !ValidAttrKey(attr) || divisor < 1 || len(schemaSlugs) == 0 {
		return nil, nil
	}
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire connection: %w", err)
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, contentsource.Shadow(ctx, `
		SELECT n, COUNT(*), MAX(updated_at) FROM (
			SELECT floor(`+numericAttrSQL("$2")+` / $3::numeric)::bigint AS n, e.updated_at
			FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON e.schema_id = s.id
			WHERE s.slug = ANY($1) AND e.status = 'published' AND e.variant_key IS NULL
			  AND `+HiddenPersonFor("$4")+`
		) b WHERE n >= 0 GROUP BY n ORDER BY n DESC`), schemaSlugs, attr, divisor, VisibleLocales(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list archive groups: %w", err)
	}
	defer rows.Close()
	var out []GroupBucket
	for rows.Next() {
		var b GroupBucket
		if err := rows.Scan(&b.N, &b.Count, &b.Newest); err != nil {
			return nil, fmt.Errorf("failed to scan archive group: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
