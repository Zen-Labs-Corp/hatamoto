package platformimport

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// importBatchSize is how many items one Service.Import call carries.
const importBatchSize = 500

// postKey is the id of a post in the id map and the runner's tables.
func postKey(p *Post) string { return p.Kind + ":" + p.ID }

// schemaSlug is the content type a post is imported into.
func (r *Runner) schemaSlug(p *Post) string {
	switch {
	case p.Kind == KindPage:
		return "page"
	case r.exp.Source == SourceFeed && r.opts.SchemaSlug != "":
		return r.opts.SchemaSlug
	}
	return "post"
}

// prepareMapping resolves the content type and the field mapping a feed run
// chose, drops mappings that cannot apply, and lists the fields left unmapped.
func (r *Runner) prepareMapping(ctx context.Context) error {
	if r.exp.Source != SourceFeed || (r.opts.SchemaSlug == "" && len(r.opts.FieldMap) == 0) {
		return nil
	}
	slug := r.schemaSlug(&Post{Kind: KindPost})
	sc, err := r.schema(ctx, slug)
	if err != nil {
		return fmt.Errorf("the content type %q no longer exists: choose another and start again", slug)
	}
	r.res.Schema = slug
	r.props = map[string]string{}
	for _, sp := range SchemaProps(sc.Schema) {
		r.props[sp.Name] = sp.Type
	}
	r.fieldMap = map[string]string{}
	for _, f := range FeedFields {
		attr, ok := r.opts.FieldMap[f.Key]
		if !ok || attr == "" {
			continue
		}
		if _, has := r.props[attr]; !has {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s: %q is not an attribute of %s, not imported", f.Label, attr, slug))
			continue
		}
		r.fieldMap[f.Key] = attr
	}
	for key := range r.opts.FieldMap {
		if !IsFeedField(key) {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%q is not a feed field, not imported", key))
		}
	}
	var labels []string
	for _, f := range FeedFields {
		if _, ok := r.fieldMap[f.Key]; ok {
			continue
		}
		for i := range r.exp.Posts {
			if r.exp.Posts[i].Fields[f.Key] != "" {
				labels = append(labels, f.Label)
				break
			}
		}
	}
	if len(labels) > 0 {
		r.res.Unmapped = labels
		r.res.Warnings = append(r.res.Warnings, "Not imported (no attribute chosen): "+strings.Join(labels, ", "))
	}
	return nil
}

// builtinLabels names the item fields every type is offered without a mapping.
var builtinLabels = map[string]string{"content": "Body", "excerpt": "Summary", "featured_image": "Feature image", "tags": "Tags"}

// reportUnmapped lists a field the chosen type has no attribute for, once per run.
func (r *Runner) reportUnmapped(label, attr string) {
	if slices.Contains(r.res.Unmapped, label) {
		return
	}
	r.res.Unmapped = append(r.res.Unmapped, label)
	r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s: the content type has no %q attribute, not imported", label, attr))
}

func entityStatus(p *Post) entity.EntityStatus {
	switch p.Status {
	case StatusPublished:
		return entity.StatusPublished
	case StatusScheduled:
		if p.PublishedAt.After(time.Now()) {
			return entity.StatusScheduled
		}
		if !p.PublishedAt.IsZero() {
			return entity.StatusPublished
		}
	}
	return entity.StatusDraft
}

// importContent imports posts and pages in batches. A post that fails fails
// alone; the run goes on.
func (r *Runner) importContent(ctx context.Context) error {
	var batch []entity.ImportItem
	var src []*Post
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		defer func() { batch, src = nil, nil }()
		return r.runBatch(ctx, batch, src)
	}
	total := 0
	for i := range r.exp.Posts {
		p := &r.exp.Posts[i]
		if p.Status == StatusDraft && !r.opts.Drafts {
			r.res.Skipped++
			continue
		}
		total++
		stored, edited, err := r.storedEntry(ctx, p)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.fail(p, err)
			continue
		}
		if stored != nil {
			if sc, err := r.schema(ctx, r.schemaSlug(p)); err == nil && sc.ID != stored.SchemaID {
				r.fail(p, errors.New("already imported as another content type; delete it or import into that type"))
				continue
			}
		}
		if stored != nil && edited && !r.opts.OverwriteEdited {
			r.keepEdited(ctx, p, stored)
			continue
		}
		ii, err := r.buildItem(p)
		if err == nil && stored != nil {
			var warn string
			if warn, err = keepStoredAccess(&ii, stored); warn != "" {
				r.res.Warnings = append(r.res.Warnings, p.Title+": "+warn)
			}
		}
		if err != nil {
			r.fail(p, err)
			continue
		}
		batch, src = append(batch, ii), append(src, p)
		if len(batch) >= importBatchSize {
			if err := flush(); err != nil {
				return err
			}
			r.say("content", "%d/%d", r.res.Created+r.res.Updated+r.res.Failed, total)
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if n := len(r.res.KeptEdits); n > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d items edited in Hatamoto since the last import were left as they are (see kept_edits)", n))
	}
	return nil
}

// keepEdited leaves an entity the owner edited after the last import as it is.
func (r *Runner) keepEdited(ctx context.Context, p *Post, ent *entity.Entity) {
	if sc, err := r.schema(ctx, r.schemaSlug(p)); err == nil {
		ent.Schema = sc
	}
	r.ents[postKey(p)] = ent
	r.res.KeptEdits = append(r.res.KeptEdits, fmt.Sprintf("%s %q (%s)", p.Kind, p.Title, p.ID))
}

// accessRank orders access for keepStoredAccess: public < members < paid. Tiers
// and an unrecognised value count as paid.
func accessRank(a entity.Access) int {
	switch a.Level {
	case entity.LevelPublic:
		return 0
	case entity.LevelMembers:
		return 1
	}
	return 2
}

// keepStoredAccess makes an update keep the stricter of the access the entity
// has and the access the export brings, so a re-run never widens it. At the
// same rank the stored value wins (the owner may have picked other tiers). warn
// is not empty when the two differ.
func keepStoredAccess(ii *entity.ImportItem, stored *entity.Entity) (warn string, err error) {
	var have map[string]any
	if err := jsonx.Unmarshal(stored.Attributes, &have, jsonx.StoredLoose); err != nil {
		return "", nil
	}
	access, ok := have["access"]
	if !ok {
		return "", nil
	}
	was, now := entity.AccessOf(stored.Attributes), entity.AccessOf(ii.Attributes)
	if accessRank(now) > accessRank(was) {
		return "access made stricter in the export: the stricter level is used", nil
	}
	if reflect.DeepEqual(was, now) {
		return "", nil
	}
	var attrs map[string]any
	if err := jsonx.Unmarshal(ii.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		return "", err
	}
	attrs["access"] = access
	raw, err := jsonx.Marshal(attrs)
	if err != nil {
		return "", err
	}
	ii.Attributes = raw
	return "the export has a different access: the stored one is kept", nil
}

// buildItem maps a post to an import item.
func (r *Runner) buildItem(p *Post) (entity.ImportItem, error) {
	body := rewriteImages(p.HTML, r.mediaURL)
	attrs := map[string]any{"content": entity.SanitizeRichText(body)}
	if strings.TrimSpace(p.Excerpt) != "" {
		if p.Kind == KindPage {
			attrs["description"] = p.Excerpt // the page schema has no excerpt
		} else {
			attrs["excerpt"] = p.Excerpt
		}
	}
	if p.FeatureImage != "" {
		if u, ok := r.mediaURL(p.FeatureImage); ok {
			attrs["featured_image"] = u
		} else if isHTTPURL(p.FeatureImage) {
			attrs["featured_image"] = p.FeatureImage
		}
	}
	if p.Kind != KindPage {
		if names := r.tagNames(p); len(names) > 0 {
			attrs["tags"] = names
		}
	}
	if r.props != nil && p.Kind != KindPage {
		for _, k := range []string{"content", "excerpt", "description", "featured_image", "tags"} {
			if _, ok := r.props[k]; !ok {
				if label, named := builtinLabels[k]; named && attrs[k] != nil && attrs[k] != "" {
					r.reportUnmapped(label, k)
				}
				delete(attrs, k)
			}
		}
	}
	if v, set, warn := AccessAttr(p.Access); set {
		attrs["access"] = v
		if warn != "" {
			r.res.Warnings = append(r.res.Warnings, p.Title+": "+warn)
		}
	}
	r.mapFields(p, attrs)
	rawAttrs, err := jsonx.Marshal(attrs)
	if err != nil {
		return entity.ImportItem{}, err
	}
	src := map[string]any{"id": p.ID}
	if len(p.OldPaths) > 0 {
		src["old_paths"] = p.OldPaths
	}
	meta, err := jsonx.Marshal(map[string]any{r.exp.Source: src})
	if err != nil {
		return entity.ImportItem{}, err
	}
	slug := p.Slug
	name := strings.TrimSpace(p.Title)
	if name == "" {
		name = firstNonEmpty(slug, "Untitled "+p.ID)
	}
	if slug == "" {
		slug = author.Slugify(name)
	}
	ii := entity.ImportItem{
		Key: keyOf(r.exp.Source, p.Kind, p.ID), SchemaSlug: r.schemaSlug(p), Name: name, Slug: slug,
		Status: entityStatus(p), Attributes: rawAttrs, Metadata: meta,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if ii.CreatedAt.IsZero() {
		ii.CreatedAt = p.PublishedAt
	}
	if ii.Status != entity.StatusDraft {
		ii.PublishedAt = p.PublishedAt
	}
	if id := r.byline(p); id != nil {
		ii.BylinePersonID = id
	} else if r.opts.AuthorName != "" {
		ii.AuthorName = r.opts.AuthorName
	}
	return ii, nil
}

// mapFields writes the feed fields the owner mapped into attrs, coerced to the
// type of the target attribute. A value that does not fit is skipped.
func (r *Runner) mapFields(p *Post, attrs map[string]any) {
	for _, f := range FeedFields {
		attr, ok := r.fieldMap[f.Key]
		value := p.Fields[f.Key]
		if !ok || value == "" {
			continue
		}
		if f.Key == FieldAudioURL && r.opts.CopyAudio {
			if u, ok := r.mediaURL(value); ok {
				value = u
			}
		}
		v, err := coerce(f.Key, value, r.props[attr])
		if err != nil {
			r.res.Warnings = append(r.res.Warnings, p.Title+": "+f.Label+" "+err.Error())
			continue
		}
		attrs[attr] = v
	}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// tagNames lists the names of the post's tags, in the export's order.
func (r *Runner) tagNames(p *Post) []string {
	byID := make(map[string]string, len(r.exp.Tags))
	for _, t := range r.exp.Tags {
		byID[t.ID] = t.Name
	}
	var out []string
	for _, id := range p.TagIDs {
		if n, ok := byID[id]; ok {
			out = append(out, n)
		}
	}
	return out
}

func (r *Runner) fail(p *Post, err error) {
	r.res.Failed++
	r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: p.Kind, ID: p.ID, Title: p.Title, Err: err.Error()})
}

// runBatch imports one batch. An item whose slug is taken (Hatamoto allows one
// per schema, and the site may have a page of that name already) is renamed
// slug-2, slug-3, ...: the imported item gives way, never the page that is there.
func (r *Runner) runBatch(ctx context.Context, batch []entity.ImportItem, src []*Post) error {
	pending, pendingSrc := batch, src
	base := make([]string, len(batch))
	for i := range batch {
		base[i] = batch[i].Slug
	}
	for try := 1; len(pending) > 0; try++ {
		res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: r.exp.Source, Items: pending})
		if err != nil {
			return err
		}
		var next []entity.ImportItem
		var nextSrc []*Post
		var nextBase []string
		for i, ir := range res.Items {
			p := pendingSrc[i]
			switch {
			case ir.Err != nil && errors.Is(ir.Err, entity.ErrSlugAlreadyExists) && try < maxSlugTries:
				b := pending[i]
				b.Slug = fmt.Sprintf("%s-%d", base[i], try+1)
				next, nextSrc, nextBase = append(next, b), append(nextSrc, p), append(nextBase, base[i])
			case ir.Err != nil:
				r.fail(p, ir.Err)
			default:
				r.record(ctx, p, ir, pending[i])
			}
		}
		pending, pendingSrc, base = next, nextSrc, nextBase
	}
	return nil
}

func (r *Runner) record(ctx context.Context, p *Post, ir entity.ImportItemResult, ii entity.ImportItem) {
	if ir.Created {
		r.res.Created++
	} else {
		r.res.Updated++
	}
	ent, err := r.d.Entities.GetEntity(ctx, ir.ID)
	if err != nil {
		r.fail(p, err)
		return
	}
	if sc, err := r.schema(ctx, ii.SchemaSlug); err == nil {
		ent.Schema = sc
	}
	r.ents[postKey(p)] = ent
	// The stamp tells a later run whether the owner edited the entity since.
	if err := r.st.Put(ctx, r.run.ID, wpimport.KindEntity, postKey(p), ent.ID, ent.UpdatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
	}
	r.assignTerms(ctx, p, ent)
}

// assignTerms replaces the entity's terms with the post's tags.
func (r *Runner) assignTerms(ctx context.Context, p *Post, ent *entity.Entity) {
	var ids []uuid.UUID
	for _, t := range p.TagIDs {
		if id, ok := r.termIDs[t]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) > 64 {
		ids = ids[:64]
	}
	if err := r.d.Taxonomy.ReplaceEntityTerms(ctx, ent.ID, ids); err != nil {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("terms of %q: %v", p.Title, err))
	}
}
