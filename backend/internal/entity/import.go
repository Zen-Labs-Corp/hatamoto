package entity

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

// MaxImportBatch bounds the items of one Import call; bigger sources are sent
// in several batches (each emits its own import.completed).
const MaxImportBatch = 1000

// Import errors.
var (
	ErrImportUnsupported = errors.New("the entity repository does not support import")
	ErrImportEmpty       = errors.New("import batch is empty")
	ErrImportTooLarge    = fmt.Errorf("import batch has more than %d items", MaxImportBatch)
)

// ImportItem is one entity to import.
type ImportItem struct {
	// Key is the idempotency key, unique per source entity (for example
	// "wp:post:123"). An item whose key was imported before updates that
	// entity in place instead of creating another.
	Key string
	// TargetID names the existing entity of SchemaSlug to update, instead of
	// finding it by Key. It never creates: an unknown id, or one of another
	// type, fails the item. The update is partial (see Partial) and the stored
	// metadata, including its own import key, is kept. Key must still be set
	// and unique in the batch.
	TargetID   *uuid.UUID
	SchemaSlug string
	Name       string
	Slug       string // generated from Name when empty
	Locale     string // BCP 47 tag; empty is the site language (und for a locale-neutral type) on insert and unchanged on update
	Status     EntityStatus
	Attributes jsontext.Value
	Metadata   jsontext.Value

	// ParentKey names the parent by import key (a row of this batch or of an
	// earlier one); ParentID by id. At most one is set.
	ParentKey string
	ParentID  *uuid.UUID

	// AuthorID is a legacy hatamoto_authors id; AuthorName resolves a person by name.
	// Without either, a plain-text attributes.author is resolved like a save.
	AuthorID   *uuid.UUID
	AuthorName string

	// BylinePersonID credits a person entity; BylineOrg the site organisation.
	BylinePersonID *uuid.UUID
	BylineOrg      bool

	// Partial makes an update of an existing entity touch only what the item
	// carries: attributes are merged into the stored ones (an object member
	// the item has replaces the stored one, the rest stays), and an empty
	// Name, Slug, Status, PublishedAt, CreatedAt, Metadata, parent or byline
	// keeps the stored value. NewStatus is the status of a created item whose
	// Status is empty (draft when unset). A new item is unaffected.
	Partial   bool
	NewStatus EntityStatus
	// ReplacePaths are dotted attribute paths whose object the item sets as a
	// whole: a partial update replaces the stored object there (a member the
	// item lacks is removed) instead of merging into it.
	ReplacePaths []string

	// Dates; zero values default to now (created/updated) and, for a
	// published item, to its creation date (published).
	PublishedAt, CreatedAt, UpdatedAt time.Time
}

// ImportBatch is what one Import call stores.
type ImportBatch struct {
	// Source labels the origin ("wordpress", "archive"); it is stored in the
	// entity metadata and sent in import.completed.
	Source string
	Items  []ImportItem
	// DryRun runs every check and the database write of each item, then rolls
	// the write back: nothing is stored, no event fires, no link is reindexed.
	// The results are those a real run would give, with one gap: a parent that
	// is created earlier in the same dry run does not exist, so it is not
	// checked as a parent and the dry record keeps no parent.
	DryRun bool
}

// ImportItemResult is the outcome of one item.
type ImportItemResult struct {
	Key     string
	ID      uuid.UUID
	Created bool
	// Unchanged marks a partial update that changed nothing: it wrote no
	// version and no update time. It is not counted in ImportResult.Updated.
	Unchanged bool
	Err       error
}

// ImportResult summarises a batch. Items are in the order of the input.
type ImportResult struct {
	Created, Updated, Unchanged, Failed int
	Items                               []ImportItemResult
}

// ImportSummary is the payload of the import.completed event.
type ImportSummary struct {
	Source                   string
	Created, Updated, Failed int
	// IDs are the stored entities (created or updated). Internal: plugin
	// import events do not carry them.
	IDs []uuid.UUID
}

// Import stores a batch of entities without any per-entity event: it sets
// dates, status, parent and author, validates attributes against the schema,
// sanitises them like a normal save, and emits ONE import.completed event for
// the whole batch (never entity.created / entity.published). Items fail
// individually (see ImportResult); the call itself fails only for an empty or
// oversized batch, or a repository without import support.
func (s *Service) Import(ctx context.Context, actor *uuid.UUID, batch ImportBatch) (*ImportResult, error) {
	store, ok := s.entityRepo.(ImportStore)
	if !ok {
		return nil, ErrImportUnsupported
	}
	if len(batch.Items) == 0 {
		return nil, ErrImportEmpty
	}
	if len(batch.Items) > MaxImportBatch {
		return nil, ErrImportTooLarge
	}

	res := &ImportResult{Items: make([]ImportItemResult, len(batch.Items))}
	for i, it := range batch.Items {
		res.Items[i].Key = it.Key
	}
	run := &importRun{s: s, store: store, actor: actor, source: batch.Source, ids: map[string]uuid.UUID{}, schemas: map[string]*EntitySchema{},
		dry: batch.DryRun, dryIDs: map[uuid.UUID]bool{}, seen: map[string]bool{}, sides: map[string]bool{}}
	var stored []uuid.UUID
	for _, i := range orderByParent(batch.Items, res.Items) {
		r := &res.Items[i]
		if r.Err != nil {
			continue
		}
		e, created, unchanged, err := run.item(ctx, &batch.Items[i])
		if err != nil {
			r.Err = err
			continue
		}
		r.ID, r.Created, r.Unchanged = e.ID, created, unchanged
		if run.dry && created {
			run.dryIDs[e.ID] = true
		}
		run.ids[batch.Items[i].Key] = e.ID
		stored = append(stored, e.ID)
	}
	for _, r := range res.Items {
		switch {
		case r.Err != nil:
			res.Failed++
		case r.Created:
			res.Created++
		case r.Unchanged:
			res.Unchanged++
		default:
			res.Updated++
		}
	}

	if batch.DryRun {
		s.logger.Info("dry run of an entity import",
			slog.String("source", batch.Source), slog.Int("created", res.Created),
			slog.Int("updated", res.Updated), slog.Int("failed", res.Failed))
		return res, nil
	}
	s.logger.Info("imported entities",
		slog.String("source", batch.Source), slog.Int("created", res.Created),
		slog.Int("updated", res.Updated), slog.Int("failed", res.Failed))
	s.reindexLinks(stored)
	s.fireLive(ctx, stored...)
	if s.events != nil {
		s.events.Emit(ctx, Event{Kind: EventImportCompleted, Import: &ImportSummary{
			Source: batch.Source, Created: res.Created, Updated: res.Updated, Failed: res.Failed, IDs: stored,
		}})
	}
	return res, nil
}

// reindexLinks refreshes the link index of imported rows in the background.
func (s *Service) reindexLinks(ids []uuid.UUID) {
	if len(ids) == 0 || s.linkSync == nil {
		return
	}
	go func() {
		for _, id := range ids {
			if err := s.linkSync.Reindex(context.Background(), id); err != nil {
				s.logger.Warn("link sync reindex failed", slog.String("entity_id", id.String()), slog.String("error", err.Error()))
			}
		}
	}()
}

// orderByParent returns item indexes with every parent (by key, inside the
// batch) before its children. Items in a parent cycle, or with an empty key,
// get an error in results and are left out of the order.
func orderByParent(items []ImportItem, results []ImportItemResult) []int {
	index := map[string]int{}
	for i, it := range items {
		switch {
		case it.Key == "":
			results[i].Err = errors.New("import key is required")
		default:
			if _, dup := index[it.Key]; dup {
				results[i].Err = fmt.Errorf("import key %q appears twice in the batch", it.Key)
				continue
			}
			index[it.Key] = i
		}
	}
	const (
		visiting = 1
		done     = 2
	)
	state := make([]int, len(items))
	var order []int
	var visit func(i int) bool
	visit = func(i int) bool {
		switch state[i] {
		case done:
			return results[i].Err == nil
		case visiting:
			return false // cycle
		}
		state[i] = visiting
		ok := results[i].Err == nil
		if p, in := index[items[i].ParentKey]; ok && items[i].ParentKey != "" && in {
			if !visit(p) {
				if results[i].Err == nil {
					results[i].Err = fmt.Errorf("parent %q: %w", items[i].ParentKey, ErrParentCycle)
				}
				ok = false
			}
		}
		state[i] = done
		if ok {
			order = append(order, i)
		}
		return ok
	}
	for i := range items {
		visit(i)
	}
	return order
}

type importRun struct {
	s       *Service
	store   ImportStore
	actor   *uuid.UUID
	source  string
	ids     map[string]uuid.UUID // key -> entity id, for parents inside the batch
	schemas map[string]*EntitySchema

	dry    bool
	dryIDs map[uuid.UUID]bool // rows a dry run "created"; they are rolled back, so they are no real parents
	seen   map[string]bool    // schema|locale|slug of the rows a dry run created, to catch duplicates inside the batch
	sides  map[string]bool    // schema|slug|und? of the same rows, to catch an und row beside a language-specific one
}

func (r *importRun) schema(ctx context.Context, slug string) (*EntitySchema, error) {
	if sc, ok := r.schemas[slug]; ok {
		return sc, nil
	}
	sc, err := r.s.schemaRepo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	r.schemas[slug] = sc
	return sc, nil
}

// item validates, sanitises and stores one item.
func (r *importRun) item(ctx context.Context, it *ImportItem) (*Entity, bool, bool, error) {
	s := r.s
	schema, err := r.schema(ctx, it.SchemaSlug)
	if err != nil {
		return nil, false, false, fmt.Errorf("schema %q: %w", it.SchemaSlug, err)
	}
	var existing *Entity
	if it.TargetID != nil {
		existing, err = r.store.GetByID(ctx, *it.TargetID)
		switch {
		case errors.Is(err, ErrEntityNotFound) || (err == nil && existing.SchemaID != schema.ID):
			return nil, false, false, fmt.Errorf("no %s with the id %s", schema.Slug, it.TargetID)
		case err != nil:
			return nil, false, false, err
		}
	} else {
		existing, err = r.store.GetByImportKey(ctx, it.Key)
		switch {
		case errors.Is(err, ErrEntityNotFound):
			existing = nil
		case err != nil:
			return nil, false, false, err
		}
	}
	partial := (it.Partial || it.TargetID != nil) && existing != nil
	it = withStored(it, existing, partial)
	if strings.TrimSpace(it.Name) == "" {
		return nil, false, false, errors.New("name is required")
	}
	status := it.Status
	if status == "" {
		status = StatusDraft
		if existing == nil && it.NewStatus != "" {
			status = it.NewStatus
		}
	}
	if !ValidStatus(status) {
		return nil, false, false, ErrInvalidStatus
	}
	if status == StatusScheduled && it.PublishedAt.IsZero() {
		return nil, false, false, errors.New("a scheduled item needs published_at")
	}
	locale := it.Locale
	if locale != "" {
		if locale, err = NormalizeLocale(locale); err != nil {
			return nil, false, false, err
		}
	}
	attrs := it.Attributes
	if len(attrs) == 0 {
		attrs = jsontext.Value(`{}`)
	}
	if err := s.validator.ValidateAttributes(schema.Schema, attrs); err != nil {
		return nil, false, false, err
	}
	if err := CheckAccessAttrs(attrs); err != nil {
		return nil, false, false, err
	}
	if attrs, err = sanitizeAttributes(attrs); err != nil {
		return nil, false, false, err
	}

	slug := normalizeSlug(it.Slug)
	if slug == "" {
		slug = generateSlug(it.Name)
	}
	if slug == "" {
		return nil, false, false, errors.New("slug is empty")
	}
	name := it.Name

	var stored jsontext.Value
	if existing != nil {
		stored = existing.Attributes
	} else {
		// Only a new item gets the schema default; an update keeps its stored locale.
		locale = schema.DefaultLocale(locale, func() bool { return r.s.siteIsMulti(ctx) })
	}
	if attrs, err = normalizeDocRaw(docWrite, stored, attrs, EligibleForPageDoc(schema)); err != nil {
		return nil, false, false, err
	}

	if s.beforeSave != nil {
		op := "create"
		var id *uuid.UUID
		if existing != nil {
			op, id = "update", &existing.ID
		}
		draftLocale := locale
		if draftLocale == "" && existing != nil {
			draftLocale = existing.Locale
		}
		draft := &BeforeSaveInput{Operation: op, ID: id, SchemaSlug: schema.Slug, Name: name, Slug: slug, Locale: draftLocale, Attributes: attrs}
		if attrs, err = s.runBeforeSave(ctx, draft, schema); err != nil {
			return nil, false, false, err
		}
		name = draft.Name
		if draft.Slug != "" {
			slug = normalizeSlug(draft.Slug)
		}
	}

	parent, err := r.parent(ctx, it, existingID(existing))
	if err != nil {
		return nil, false, false, err
	}
	byline, authorID, authorName, err := r.credit(ctx, it, attrs)
	if err != nil {
		return nil, false, false, err
	}
	// The byline text is only written where the schema accepts it: one that
	// forbids extra properties and has no "author" would reject the very next
	// normal save of this entity. The author row (author_id) is set either way.
	if authorName != "" && bylineOf(attrs) == "" && schemaAllowsProperty(schema.Schema, "author") {
		if attrs, err = setAttribute(attrs, "author", authorName); err != nil {
			return nil, false, false, err
		}
	}

	// A person's status follows their Public setting, a block or theme part is
	// always a draft, whatever the source says.
	if st := lockedStatus(schema, attrs); st != nil {
		status = *st
	}

	meta := existing.metadataOrNil()
	if it.TargetID == nil {
		if meta, err = importMetadata(it.Metadata, it.Key, r.source); err != nil {
			return nil, false, false, err
		}
	}
	if r.dry && existing == nil {
		k := schema.Slug + "|" + locale + "|" + slug
		if r.seen[k] {
			return nil, false, false, fmt.Errorf("%w: another row of this file has this slug", ErrSlugAlreadyExists)
		}
		// A row in all languages and one in a specific language may not share a slug.
		side := schema.Slug + "|" + slug + "|" + strconv.FormatBool(locale == LocaleShared)
		if r.sides[schema.Slug+"|"+slug+"|"+strconv.FormatBool(locale != LocaleShared)] {
			return nil, false, false, fmt.Errorf("%w: another row of this file has this slug", ErrSlugAlreadyExists)
		}
		r.seen[k] = true
		r.sides[side] = true
	}
	rec := &ImportRecord{
		DryRun: r.dry, SkipUnchanged: partial, SchemaID: schema.ID, Name: name, Slug: slug, Locale: locale, Status: status, Attributes: attrs, Metadata: meta,
		ParentID: parent, AuthorID: authorID, ActorID: r.actor,
		BylinePersonID: byline.PersonID, BylineOrg: byline.Org,
	}
	if existing != nil {
		rec.ID = &existing.ID
	}
	if partial && byline.PersonID == nil && !byline.Org && authorID == nil {
		// The item names no byline: the stored credit stays.
		rec.BylinePersonID, rec.BylineOrg, rec.AuthorID = existing.BylinePersonID, existing.BylineOrg, existing.AuthorID
	}
	rec.CreatedAt, rec.UpdatedAt, rec.PublishedAt = importDates(it, status, time.Now())

	e, created, err := r.store.ImportUpsert(ctx, rec)
	if err != nil {
		return nil, false, false, err
	}
	e.Schema = schema
	return e, created, rec.Unchanged, nil
}

// errMultipleCuts is the error of a body with more than one cut marker.
var errMultipleCuts = errors.New("content has more than one cut marker")

// CheckAccessAttrs is the write-path check of the access attribute and of the
// cut: a present access must be the canonical object, and content holds at
// most one cut marker.
func CheckAccessAttrs(attrs jsontext.Value) error {
	var m map[string]jsontext.Value
	if len(bytes.TrimSpace(attrs)) == 0 || jsonx.Unmarshal(attrs, &m, jsonx.StoredLoose) != nil {
		return nil // not an object: the schema validation reports it
	}
	if raw, ok := m[accessAttr]; ok {
		if err := ValidateAccess(raw); err != nil {
			return err
		}
	}
	var content string
	if jsonx.Unmarshal(m["content"], &content, jsonx.StoredLoose) == nil && CountCuts(content) > 1 {
		return errMultipleCuts
	}
	return nil
}

// withStored returns the item with the stored values of an existing entity
// filled in for what a partial item leaves empty (see ImportItem.Partial).
func withStored(it *ImportItem, e *Entity, partial bool) *ImportItem {
	if !partial {
		return it
	}
	c := *it
	if c.Name == "" {
		c.Name = e.Name
	}
	if c.Slug == "" {
		c.Slug = e.Slug
	}
	if c.Status == "" {
		c.Status = e.Status
	}
	if c.PublishedAt.IsZero() && e.PublishedAt != nil {
		c.PublishedAt = *e.PublishedAt
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = e.CreatedAt
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = time.Now()
	}
	if len(c.Metadata) == 0 {
		c.Metadata = e.Metadata
	}
	if c.ParentKey == "" && c.ParentID == nil {
		c.ParentID = e.ParentID
	}
	// An item that carries access sets it whole: stored tier slugs never merge into new ones.
	c.Attributes = mergeAttributes(e.Attributes, it.Attributes, append(slices.Clone(it.ReplacePaths), accessAttr))
	return &c
}

// mergeAttributes lays item over stored: object members recurse, every other
// value of item replaces the stored one, and so does the object at a path in
// replace. Numbers keep their exact digits.
func mergeAttributes(stored, item jsontext.Value, replace []string) jsontext.Value {
	var base, over map[string]any
	if jsonx.Unmarshal(stored, &base, jsonx.ExactNumbers) != nil || base == nil {
		return item
	}
	if len(item) > 0 && jsonx.Unmarshal(item, &over, jsonx.ExactNumbers) != nil {
		return item
	}
	out, err := jsonx.Marshal(mergeMaps(base, over, replace, ""))
	if err != nil {
		return item
	}
	return out
}

func mergeMaps(base, over map[string]any, replace []string, prefix string) map[string]any {
	for k, v := range over {
		bm, bok := base[k].(map[string]any)
		om, ook := v.(map[string]any)
		if path := prefix + k; bok && ook && !slices.Contains(replace, path) {
			v = mergeMaps(bm, om, replace, path+".")
		}
		base[k] = v
	}
	return base
}

// metadataOrNil is the stored metadata of e, nil when e is nil.
func (e *Entity) metadataOrNil() jsontext.Value {
	if e == nil {
		return nil
	}
	return e.Metadata
}

func existingID(e *Entity) *uuid.UUID {
	if e == nil {
		return nil
	}
	return &e.ID
}

// parent resolves the item's parent and checks it.
func (r *importRun) parent(ctx context.Context, it *ImportItem, self *uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	switch {
	case it.ParentKey != "" && it.ParentID != nil:
		return nil, errors.New("set parent_key or parent_id, not both")
	case it.ParentID != nil:
		id = *it.ParentID
	case it.ParentKey != "":
		if pid, ok := r.ids[it.ParentKey]; ok {
			id = pid
			break
		}
		p, err := r.store.GetByImportKey(ctx, it.ParentKey)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				return nil, fmt.Errorf("parent %q: %w", it.ParentKey, ErrParentNotFound)
			}
			return nil, err
		}
		id = p.ID
	default:
		return nil, nil
	}
	if r.dryIDs[id] {
		return nil, nil
	}
	if err := r.s.checkParent(ctx, self, id); err != nil {
		return nil, err
	}
	return &id, nil
}

// credit resolves the item's byline: an explicit person or organisation, else
// the byline text (an AuthorName, else attributes.author). name is the display
// name to write into attributes.author when the item has none.
func (r *importRun) credit(ctx context.Context, it *ImportItem, attrs jsontext.Value) (b Byline, authorID *uuid.UUID, name string, err error) {
	s := r.s
	if s.bylines == nil {
		return b, it.AuthorID, "", nil
	}
	switch {
	case it.BylinePersonID != nil:
		if err = s.checkPerson(ctx, *it.BylinePersonID); err != nil {
			return
		}
		b.PersonID = it.BylinePersonID
	case it.BylineOrg:
		b.Org = true
	case it.AuthorID != nil:
		// A legacy author id is stored as given; the foreign key verifies it.
		return b, it.AuthorID, "", nil
	case strings.TrimSpace(it.AuthorName) != "":
		if b, err = r.resolve(ctx, it.AuthorName); err != nil {
			return
		}
		name = strings.TrimSpace(it.AuthorName)
	default:
		var ok bool
		if r.dry {
			// Read-only: a person the byline would create is not made.
			text := bylineOf(attrs)
			if text == "" || utf8.RuneCountInString(text) > maxBylineLen {
				return b, nil, "", nil
			}
			if b, err = r.resolve(ctx, text); err != nil {
				return b, nil, "", fmt.Errorf("failed to resolve byline %q: %w", text, err)
			}
		} else if b, ok, err = s.bylineFromText(ctx, attrs, false); err != nil || !ok {
			return b, nil, "", err
		}
	}
	if b.PersonID != nil && !r.dry {
		authorID, err = s.mirrorOf(ctx, *b.PersonID)
	}
	return b, authorID, name, err
}

// resolve maps byline text to a credit. A dry run only looks: it never makes
// the person or the mirror row, which would commit outside the rolled-back write.
func (r *importRun) resolve(ctx context.Context, name string) (Byline, error) {
	if !r.dry {
		return r.s.bylines.Resolve(ctx, name)
	}
	b, _, err := r.s.bylines.Lookup(ctx, name)
	return b, err
}

// importDates fills the dates of an item: created defaults to now, updated to
// created, published (for a published or scheduled item) to created.
func importDates(it *ImportItem, status EntityStatus, now time.Time) (created, updated, published time.Time) {
	created = it.CreatedAt
	if created.IsZero() {
		created = now
	}
	updated = it.UpdatedAt
	if updated.IsZero() || updated.Before(created) {
		updated = created
	}
	published = it.PublishedAt
	if published.IsZero() && (status == StatusPublished || status == StatusArchived) {
		published = created
	}
	return created.UTC(), updated.UTC(), published.UTC()
}

// importMetadata returns metadata carrying the import key and source.
func importMetadata(raw jsontext.Value, key, source string) (jsontext.Value, error) {
	m := map[string]any{}
	if len(raw) > 0 {
		if err := jsonx.Unmarshal(raw, &m, jsonx.StoredLoose); err != nil {
			return nil, fmt.Errorf("metadata must be a JSON object: %w", err)
		}
	}
	m["import_key"] = key
	if source != "" {
		m["import_source"] = source
	}
	return jsonx.Marshal(m)
}

// setAttribute sets one top-level attribute.
func setAttribute(attrs jsontext.Value, key string, value any) (jsontext.Value, error) {
	m := map[string]any{}
	if err := jsonx.Unmarshal(attrs, &m, jsonx.StoredLoose); err != nil {
		return nil, err
	}
	m[key] = value
	return jsonx.Marshal(m)
}

// schemaAllowsProperty reports whether a JSON Schema document lets objects
// carry the property: it is declared, or additionalProperties is not false.
func schemaAllowsProperty(schema jsontext.Value, name string) bool {
	var doc struct {
		Properties           map[string]jsontext.Value `json:"properties"`
		AdditionalProperties jsontext.Value            `json:"additionalProperties"`
	}
	if jsonx.Unmarshal(schema, &doc, jsonx.StoredLoose) != nil {
		return true
	}
	if _, ok := doc.Properties[name]; ok {
		return true
	}
	return strings.TrimSpace(string(doc.AdditionalProperties)) != "false"
}
