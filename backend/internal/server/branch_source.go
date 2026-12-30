package server

import (
	"sort"
	"strconv"
	"sync"
	"time"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
)

// Keys of a staged menu item payload. menu.ReplaceItem has no json tags, so the keys are
// its Go field names; they sit here so a mismatch is fixed in one place.
const (
	menuKeyLabel    = "Label"
	menuKeyLinkType = "LinkType"
	menuKeyEntityID = "EntityID"
	menuKeyURL      = "URL"
	menuKeySchema   = "SchemaSlug"
	menuKeyNewTab   = "OpenInNewTab"
	menuKeyClasses  = "CSSClasses"
	menuKeyAttrs    = "Attrs"
	menuKeyParent   = "Parent"
)

// Live tables a branch can change, one relation each (the menu has two).
const (
	branchEntities  = "hatamoto_entities"
	branchTerms     = "hatamoto_terms"
	branchMenus     = "hatamoto_menus"
	branchMenuItems = "hatamoto_menu_items"
	branchRedirects = "hatamoto_redirects"
	branchMedia     = "hatamoto_media"
)

// uuidRe matches the text form of a uuid, so a cast of payload text never fails a page.
const uuidRe = `'^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'`

// branchKeyRe matches the source key of an object that is new on a branch.
const branchKeyRe = `'^branch:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'`

// branchSource is the content state of a branch: the live site with the branch's items
// applied. It is built per request and never kept.
type branchSource struct {
	rels map[string]string // table -> relation SQL; only tables of kinds the branch has items for

	mu   sync.Mutex
	memo map[string]any
}

// newBranchSource builds the source for the relations of in.
func newBranchSource(in branchRelIn) *branchSource {
	return &branchSource{rels: branchRelations(in)}
}

// At reports that a branch is not a point in time.
func (b *branchSource) At() (time.Time, bool) { return time.Time{}, false }

// ReadOnly reports that writes are refused while rendering from a branch.
func (b *branchSource) ReadOnly() bool { return true }

// Tables lists the tables the branch changes, sorted.
func (b *branchSource) Tables() []string {
	out := make([]string, 0, len(b.rels))
	for t := range b.rels {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// Relation is the SQL standing in for table, "" for a table the branch leaves live.
func (b *branchSource) Relation(table string) string { return b.rels[table] }

// Memo returns the value built for key; a failed build is not kept. Two racing first
// calls may both build; the first stored value wins.
func (b *branchSource) Memo(key string, build func() (any, error)) (any, error) {
	b.mu.Lock()
	v, ok := b.memo[key]
	b.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if old, ok := b.memo[key]; ok {
		return old, nil
	}
	if b.memo == nil {
		b.memo = map[string]any{}
	}
	b.memo[key] = v
	return v, nil
}

// branchRelIn is what the relation builders need. Every value is trusted: an int, column
// names read from pg_attribute, and defaults that history.DefaultsObject has re-checked.
// No payload text ever enters the SQL; the relations read the items in the database.
type branchRelIn struct {
	// CSID is the branch's changeset.
	CSID int64
	// Kinds are the kinds with at least one item; only their tables get a relation.
	Kinds map[changeset.Kind]bool
	// EntityCols are the hatamoto_entities columns in table order.
	EntityCols []string
	// LiveDrafts reads live draft and scheduled entries as published (a link that includes drafts).
	LiveDrafts bool
	// Defs are the literal column defaults new rows start from.
	Defs history.Defaults
}

// branchRelations builds the relation SQL of every table the branch changes. Every live
// table is schema-qualified: contentsource.Shadow names the WITH clause like the table.
func branchRelations(in branchRelIn) map[string]string {
	c := branchRel{id: strconv.FormatInt(in.CSID, 10), defs: in.Defs}
	out := map[string]string{}
	if in.Kinds[changeset.KindEntity] {
		out[branchEntities] = c.entities(in.EntityCols, in.LiveDrafts)
	}
	if in.Kinds[changeset.KindTerm] {
		out[branchTerms] = c.terms()
	}
	if in.Kinds[changeset.KindMenu] {
		out[branchMenus] = c.menus()
		out[branchMenuItems] = c.menuItems()
	}
	if in.Kinds[changeset.KindRedirect] {
		out[branchRedirects] = c.redirects()
	}
	if in.Kinds[changeset.KindMedia] {
		out[branchMedia] = c.media()
	}
	return out
}

// branchRel holds what every relation shares.
type branchRel struct {
	id   string // the changeset id, formatted from an int64
	defs history.Defaults
}

// where selects the branch's items of one kind.
func (c branchRel) where(kind changeset.Kind) string {
	return `ci.changeset_id = ` + c.id + ` AND ci.kind = '` + string(kind) + `'`
}

// hidden is the condition that a live row of table alias a has no item of kind: an edited
// or deleted object is replaced by the branch's row or removed.
func (c branchRel) hidden(kind changeset.Kind, a string) string {
	return `NOT EXISTS (SELECT 1 FROM public.hatamoto_changeset_items ci WHERE ` + c.where(kind) +
		` AND ci.target_id = ` + a + `.id::text)`
}

// newGuard admits an upsert item for an object new on the branch, with a well formed key.
const newGuard = `(ci.target_id IS NULL AND ci.source_key ~ ` + branchKeyRe + `)`

// newID is the id of an object new on the branch, from its source key.
const newID = `pg_catalog.substr(ci.source_key, 8)`

// uuidOf is expr as a uuid, NULL when it is not one.
func uuidOf(expr string) string {
	return `(CASE WHEN ` + expr + ` ~ ` + uuidRe + ` THEN (` + expr + `)::pg_catalog.uuid END)`
}

// branchRows is the SELECT of the branch's upserts of kind into table: the live row l (NULL
// for an object new on the branch) patched with patch, a jsonb_build_object expression. A
// row new on the branch starts from the literal column defaults plus fresh. join and
// newWhere add a join and a condition only a new row needs (empty for none).
func (c branchRel) branchRows(table string, kind changeset.Kind, fresh, patch, join, newWhere string) string {
	base := `pg_catalog.jsonb_build_object()`
	if fresh != "" {
		base = `CASE WHEN l.id IS NULL THEN ` + history.DefaultsObject(table, c.defs) + ` || ` + fresh + ` ELSE '{}'::pg_catalog.jsonb END`
	}
	return `SELECT r.* FROM public.hatamoto_changeset_items ci` +
		` LEFT JOIN public.` + table + ` l ON ci.target_id IS NOT NULL AND l.id::text = ci.target_id` + join +
		` CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(l, ` + base + ` || ` + patch + `) r` +
		` WHERE ` + c.where(kind) + ` AND ci.op = 'upsert' AND (l.id IS NOT NULL OR (` + newGuard + newWhere + `))`
}

// freshObject is the keys every row new on the branch gets, with the extra ones.
func freshObject(extra string) string {
	return `pg_catalog.jsonb_build_object('id', ` + newID + `, 'created_at', coalesce(ci.saved_at, pg_catalog.now())` + extra + `)`
}

// entities is hatamoto_entities with the branch's entries applied. The branch's rows read
// as published, so its own drafts show (a deliberate choice). Payload seo and
// translation_of are not projected: the admin never sets them on a branch item.
func (c branchRel) entities(cols []string, liveDrafts bool) string {
	live := `SELECT e.* FROM public.hatamoto_entities e`
	if liveDrafts {
		live = entitiesDraftsSQL(cols)
	}
	parent := `coalesce(` + uuidOf(`ci.payload->>'parent_id'`) + `, ` +
		`(CASE WHEN ci.payload->>'parent_key' ~ ` + branchKeyRe + ` THEN pg_catalog.substr(ci.payload->>'parent_key', 8)::pg_catalog.uuid END))`
	// The branch row's id for the URL clash test: the live target, else the new key.
	branchID := `coalesce(` + uuidOf(`ci.target_id`) + `, ` +
		`(CASE WHEN ` + newGuard + ` THEN ` + newID + `::pg_catalog.uuid END))`
	clash := `NOT EXISTS (SELECT 1 FROM public.hatamoto_changeset_items ci` +
		` JOIN public.hatamoto_entity_schemas s ON s.slug = ci.payload->>'schema'` +
		` WHERE ` + c.where(changeset.KindEntity) + ` AND ci.op = 'upsert'` +
		` AND s.id = e.schema_id AND ci.payload->>'slug' = e.slug` +
		` AND coalesce(nullif(ci.payload->>'locale', ''), public.hatamoto_site_language()) = e.locale` +
		` AND ` + parent + ` IS NOT DISTINCT FROM e.parent_id` +
		` AND ` + branchID + ` IS DISTINCT FROM e.id)`

	status := `coalesce(nullif(ci.payload->>'status', ''), 'draft')`
	patch := `pg_catalog.jsonb_build_object(` +
		`'name', ci.payload->>'name', 'slug', ci.payload->>'slug',` +
		` 'locale', coalesce(nullif(ci.payload->>'locale', ''), l.locale, public.hatamoto_site_language()),` +
		` 'attributes', coalesce(ci.payload->'attributes', '{}'::pg_catalog.jsonb),` +
		` 'parent_id', ` + parent + `,` +
		` 'status', CASE WHEN ` + status + ` IN ('draft', 'scheduled') THEN 'published' ELSE ` + status + ` END,` +
		` 'published_at', coalesce(l.published_at, ci.saved_at),` +
		` 'updated_at', coalesce(ci.saved_at, l.updated_at), 'updated_by', ci.saved_by,` +
		` 'version', coalesce(l.version, 1) + coalesce(ci.branch_rev, 0))`
	fresh := freshObject(`, 'schema_id', s.id, 'created_by', ci.saved_by`)

	// The schema is looked up for every row; a new object needs it, an edit keeps the live one.
	branch := c.branchRows(branchEntities, changeset.KindEntity, fresh, patch,
		` LEFT JOIN public.hatamoto_entity_schemas s ON s.slug = ci.payload->>'schema'`, ` AND s.id IS NOT NULL`)
	return live + ` WHERE ` + c.hidden(changeset.KindEntity, "e") + ` AND ` + clash +
		` UNION ALL ` + branch
}

// terms is hatamoto_terms with the branch's terms applied. The payload seo is not
// projected: the admin never sets it on a branch item.
func (c branchRel) terms() string {
	patch := `pg_catalog.jsonb_build_object(` +
		`'kind', ci.payload->>'kind', 'slug', ci.payload->>'slug', 'name', ci.payload->>'name',` +
		` 'description', coalesce(ci.payload->>'description', ''),` +
		` 'parent_id', ` + uuidOf(`ci.payload->>'parent_id'`) + `,` +
		` 'locale', coalesce(ci.payload->>'locale', l.locale, ''),` +
		` 'updated_at', coalesce(ci.saved_at, l.updated_at, pg_catalog.now()))`
	return `SELECT t.* FROM public.hatamoto_terms t WHERE ` + c.hidden(changeset.KindTerm, "t") +
		` UNION ALL ` + c.branchRows(branchTerms, changeset.KindTerm, freshObject(``), patch, ``, ``)
}

// redirects is hatamoto_redirects with the branch's redirects applied.
func (c branchRel) redirects() string {
	patch := `pg_catalog.jsonb_build_object(` +
		`'source_path', ci.payload->>'source_path', 'target_url', ci.payload->>'target',` +
		` 'status_code', coalesce((CASE WHEN pg_catalog.jsonb_typeof(ci.payload->'status') = 'number' THEN (ci.payload->>'status')::pg_catalog.int4 END), 301),` +
		` 'is_active', true,` +
		` 'updated_at', coalesce(ci.saved_at, l.updated_at, pg_catalog.now()))`
	return `SELECT x.* FROM public.hatamoto_redirects x WHERE ` + c.hidden(changeset.KindRedirect, "x") +
		` UNION ALL ` + c.branchRows(branchRedirects, changeset.KindRedirect, freshObject(``), patch, ``, ``)
}

// menus is hatamoto_menus with the branch's menus applied.
func (c branchRel) menus() string {
	patch := `pg_catalog.jsonb_build_object(` +
		`'name', ci.payload->>'name', 'slug', ci.payload->>'slug',` +
		` 'updated_at', coalesce(ci.saved_at, l.updated_at, pg_catalog.now()))`
	return `SELECT m.* FROM public.hatamoto_menus m WHERE ` + c.hidden(changeset.KindMenu, "m") +
		` UNION ALL ` + c.branchRows(branchMenus, changeset.KindMenu, freshObject(``), patch, ``, ``)
}

// menuItems is hatamoto_menu_items: every live item of a menu the branch has an item for is
// hidden, and the items of the branch's menu (a whole list in the payload) take their place.
// Item ids are stable hashes of the menu id and the position, so a link survives requests.
func (c branchRel) menuItems() string {
	live := `SELECT i.* FROM public.hatamoto_menu_items i WHERE NOT EXISTS (SELECT 1 FROM public.hatamoto_changeset_items ci WHERE ` +
		c.where(changeset.KindMenu) + ` AND ci.target_id = i.menu_id::text)`
	key := func(n string) string { return `it.v->>'` + n + `'` }
	itemID := func(ord string) string {
		return `pg_catalog.md5('hm-branch-menu:' || m.mid::text || ':' || (` + ord + `)::text)::pg_catalog.uuid`
	}
	parentIdx := `(CASE WHEN pg_catalog.jsonb_typeof(it.v->'` + menuKeyParent + `') = 'number' THEN (` + key(menuKeyParent) + `)::pg_catalog.int4 END)`
	entity := uuidOf(`coalesce(nullif(pg_catalog.regexp_replace(m.payload->'entity_keys'->>((it.ord - 1)::text), '^branch:', ''), ''), ` + key(menuKeyEntityID) + `)`)
	patch := `pg_catalog.jsonb_build_object(` +
		`'id', ` + itemID(`it.ord`) + `, 'menu_id', m.mid,` +
		` 'parent_id', (CASE WHEN ` + parentIdx + ` >= 0 THEN ` + itemID(parentIdx+` + 1`) + ` END),` +
		` 'label', coalesce(` + key(menuKeyLabel) + `, ''), 'link_type', coalesce(` + key(menuKeyLinkType) + `, ''),` +
		` 'entity_id', ` + entity + `,` +
		` 'url', ` + key(menuKeyURL) + `, 'schema_slug', ` + key(menuKeySchema) + `,` +
		` 'position', it.ord - 1,` +
		` 'open_in_new_tab', coalesce((CASE WHEN pg_catalog.jsonb_typeof(it.v->'` + menuKeyNewTab + `') = 'boolean' THEN (` + key(menuKeyNewTab) + `)::pg_catalog.bool END), false),` +
		` 'css_classes', ` + key(menuKeyClasses) + `,` +
		` 'attrs', coalesce(it.v->'` + menuKeyAttrs + `', '{}'::pg_catalog.jsonb),` +
		` 'created_at', coalesce(m.saved_at, pg_catalog.now()), 'updated_at', coalesce(m.saved_at, pg_catalog.now()))`
	branch := `SELECT r.* FROM (SELECT ci.payload, ci.saved_at, coalesce(` + uuidOf(`ci.target_id`) + `, ` +
		`(CASE WHEN ` + newGuard + ` THEN ` + newID + `::pg_catalog.uuid END)) AS mid` +
		` FROM public.hatamoto_changeset_items ci WHERE ` + c.where(changeset.KindMenu) + ` AND ci.op = 'upsert') m` +
		` CROSS JOIN LATERAL pg_catalog.jsonb_array_elements(` +
		`CASE WHEN pg_catalog.jsonb_typeof(m.payload->'items') = 'array' THEN m.payload->'items' ELSE '[]'::pg_catalog.jsonb END) WITH ORDINALITY AS it(v, ord)` +
		` CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(NULL::public.hatamoto_menu_items, ` +
		history.DefaultsObject(branchMenuItems, c.defs) + ` || ` + patch + `) r WHERE m.mid IS NOT NULL`
	return live + ` UNION ALL ` + branch
}

// media is hatamoto_media with the alt text the branch sets. A branch never adds or
// removes a media row.
func (c branchRel) media() string {
	return `SELECT r.* FROM public.hatamoto_media x` +
		` LEFT JOIN public.hatamoto_changeset_items ci ON ` + c.where(changeset.KindMedia) +
		` AND ci.op = 'upsert' AND ci.target_id = x.id::text` +
		` AND pg_catalog.jsonb_typeof(ci.payload->'alt_text') = 'string'` +
		` CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(x, CASE WHEN ci.id IS NULL THEN '{}'::pg_catalog.jsonb` +
		` ELSE pg_catalog.jsonb_build_object('alt_text', ci.payload->>'alt_text') END) r`
}
