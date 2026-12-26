package history

import (
	"sort"
	"strings"
	"time"
)

// tableKinds maps a content table to the history kind that records it.
var tableKinds = map[string]Kind{
	"hatamoto_entities":       KindEntityPublished,
	"hatamoto_entity_schemas": KindEntitySchema,
	"hatamoto_terms":          KindTerm,
	"hatamoto_menus":          KindMenu,
	"hatamoto_menu_items":     KindMenuItem,
	"hatamoto_redirects":      KindRedirect,
	"hatamoto_site_config":    KindSiteConfig,
	"hatamoto_media":          KindMediaMeta,
}

var relationTables = []string{
	"hatamoto_entities", "hatamoto_entity_schemas", "hatamoto_terms", "hatamoto_menus",
	"hatamoto_menu_items", "hatamoto_redirects", "hatamoto_site_config", "hatamoto_media",
}

// Tables lists the content tables Relation answers for, in a fixed order.
func Tables() []string { return append([]string(nil), relationTables...) }

// Relation is RelationWith without column defaults.
func Relation(table string, at time.Time) (string, bool) { return RelationWith(table, at, nil) }

// RelationWith is the SQL relation of table as it stood at at: the rows valid at that
// instant, typed as the table (jsonb_populate_record), with the columns history
// leaves out filled in. Keys a snapshot lacks (a column added after it was written)
// take the column's literal default from defs, else NULL. ok is false for a table
// history does not record.
func RelationWith(table string, at time.Time, defs Defaults) (string, bool) {
	kind, ok := tableKinds[table]
	if !ok {
		return "", false
	}
	lit := timeLiteral(at)
	if table == "hatamoto_site_config" {
		// The live row is the base, so the columns history never records (secrets,
		// admin path) are present and never read from history.
		return `SELECT r.* FROM public.hatamoto_site_config c` +
			` JOIN public.hatamoto_history h ON h.kind = 'site_config' AND h.object_id = 'site'` +
			` AND h.valid_from <= ` + lit + ` AND (h.valid_to IS NULL OR h.valid_to > ` + lit + `)` +
			` CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(c, h.snapshot) r`, true
	}
	defaults := `pg_catalog.jsonb_build_object('updated_at', h.valid_from`
	fixed := map[string]bool{"updated_at": true}
	switch table {
	case "hatamoto_entities":
		defaults += `, 'version', 1`
		fixed["version"] = true
	case "hatamoto_redirects":
		defaults += `, 'hit_count', 0`
		fixed["hit_count"] = true
	}
	var cols []string
	for c, expr := range defs[table] {
		// Re-checked here so a hand-built Defaults cannot inject SQL.
		if !fixed[c] && columnName.MatchString(c) && literalDefault.MatchString(expr) {
			cols = append(cols, c)
		}
	}
	sort.Strings(cols)
	for _, c := range cols {
		defaults += `, '` + c + `', pg_catalog.to_jsonb(` + defs[table][c] + `)`
	}
	defaults += `)`
	var b strings.Builder
	b.WriteString(`SELECT r.* FROM public.hatamoto_history h CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(NULL::public.`)
	b.WriteString(table)
	b.WriteString(`, `)
	b.WriteString(defaults)
	b.WriteString(` || h.snapshot) r WHERE h.kind = '`)
	b.WriteString(string(kind))
	b.WriteString(`' AND h.valid_from <= `)
	b.WriteString(lit)
	b.WriteString(` AND (h.valid_to IS NULL OR h.valid_to > `)
	b.WriteString(lit)
	b.WriteString(`)`)
	if table == "hatamoto_entities" {
		// Always true for an entity row; they let a lookup by slug or id reach the
		// history indexes (Postgres carries e.slug = $1 over to the history row).
		b.WriteString(` AND r.slug::text = (h.snapshot ->> 'slug') AND r.id = CASE WHEN h.kind = 'entity_published' THEN h.object_id::uuid END`)
	}
	return b.String(), true
}

// timeLiteral renders at as a UTC timestamptz literal. It is built from a time.Time
// only, never from text, so it is safe to splice into SQL.
func timeLiteral(at time.Time) string {
	return `'` + at.UTC().Truncate(time.Microsecond).Format("2006-01-02T15:04:05.999999Z07:00") + `'::pg_catalog.timestamptz`
}
