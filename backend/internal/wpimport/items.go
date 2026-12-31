package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

func (r *Runner) keyPrefix() string { return KeyPrefix(r.dump.Site.Key()) }

func (r *Runner) key(id string) string { return r.keyPrefix() + id }

// selectItems returns the items to import, each parent before its children.
func (r *Runner) selectItems() []*Item {
	pp := ""
	if r.dump.Site.PostsPageID != 0 {
		pp = fmt.Sprint(r.dump.Site.PostsPageID) // the posts page is the blog archive, not a page
	}
	byID := map[string]*Item{}
	var all []*Item
	for i := range r.dump.Items {
		it := &r.dump.Items[i]
		if it.Status == wpTrash || it.Status == "auto-draft" || it.Status == "inherit" || it.ID == pp {
			continue
		}
		if _, ok := r.schemaOf[it.Type]; !ok {
			continue
		}
		byID[it.ID] = it
		all = append(all, it)
	}
	depth := func(it *Item) int {
		d := 0
		for cur := it; cur.ParentID != "" && d < 10; d++ {
			p, ok := byID[cur.ParentID]
			if !ok {
				break
			}
			cur = p
		}
		return d
	}
	sort.SliceStable(all, func(i, j int) bool { return depth(all[i]) < depth(all[j]) })
	return all
}

// itemStatus maps a WordPress status; members-only content becomes a draft.
func itemStatus(it *Item) entity.EntityStatus {
	if it.Protected || it.ShopRole != "" {
		return entity.StatusDraft // a WooCommerce page does nothing without the shop
	}
	switch it.Status {
	case wpPublish:
		return entity.StatusPublished
	case wpFuture:
		if it.Date.After(time.Now()) {
			return entity.StatusScheduled
		}
		return entity.StatusPublished
	}
	return entity.StatusDraft // draft, pending, private
}

// body converts an item's HTML and rewrites its links. withEntities resolves
// internal links to imported entities (the second pass).
func (r *Runner) body(ctx context.Context, it *Item, withEntities bool) (string, Converted, RewriteStats) {
	out, conv, st := r.bodyOf(ctx, it.Content, withEntities, WithPanels(it.Meta[siteOriginPanelsKey]), WithPost(it.ID), WithFootnotes(it.Meta[footnotesKey]))
	if !withEntities {
		r.countFormRefs(conv)
		r.recordDeviceRows(it, conv)
	}
	return out, conv, st
}

// bodyHTML converts and rewrites an HTML value that is not an item body,
// such as an ACF rich text field.
func (r *Runner) bodyHTML(ctx context.Context, in string, withEntities bool) (string, RewriteStats) {
	out, _, st := r.bodyOf(ctx, in, withEntities)
	return out, st
}

func (r *Runner) bodyOf(ctx context.Context, in string, withEntities bool, extra ...ConvertOption) (string, Converted, RewriteStats) {
	opts := append([]ConvertOption{WithMedia(r.mediaByID)}, extra...)
	if len(r.formSlugs) > 0 {
		opts = append(opts, WithForms(r.formSlugs))
	}
	if lang := r.dump.Site.Language; lang != "" {
		opts = append(opts, WithSiteLanguage(lang))
	}
	conv := Convert(in, r.dump.RawBodies, opts...)
	rw := r.newRewriter(ctx, withEntities)
	out, st := rw.Rewrite(conv.HTML)
	return entity.SanitizeRichText(out), conv, st
}

// newRewriter is the link and media rewrite of item bodies. withEntities
// resolves internal links to imported entities (the second pass).
func (r *Runner) newRewriter(ctx context.Context, withEntities bool) *Rewriter {
	rw := &Rewriter{Hosts: r.hosts, Media: r.resolveMedia(ctx), Path: func(p string) (string, bool) {
		np, ok := r.termPaths[normPath(p)]
		return np, ok
	}}
	if withEntities {
		// Only entities in the site language are served at their path; on a
		// lookup error nothing resolves, which leaves the links as they were.
		site, _ := r.siteLanguage(ctx)
		rw.Entity = func(p string, q url.Values) (EntityRef, bool) { return r.entityFor(site, p, q) }
		rw.Attachment = r.attachmentFile(ctx)
	}
	return rw
}

// entityFor resolves an old-site path or ?p=ID link to an imported entity in
// the site language. An entity in another locale is not public and shares its
// path with its site-language twin, so a link to it stays unresolved.
func (r *Runner) entityFor(site, p string, q url.Values) (EntityRef, bool) {
	for _, k := range []string{"p", "page_id"} {
		if id := q.Get(k); id != "" {
			if info, ok := r.infos[id]; ok && info.ent != nil && info.ent.Locale == site {
				return EntityRef{ID: info.ent.ID, Path: info.newPath}, true
			}
			return EntityRef{}, false
		}
	}
	if info, ok := r.oldPaths[normPath(p)]; ok && info.ent != nil && info.ent.Locale == site && normPath(p) != "/" {
		return EntityRef{ID: info.ent.ID, Path: info.newPath}, true
	}
	return EntityRef{}, false
}

// itemSlug is the slug an item asks for: its WordPress slug, or one made from
// its title when it has none. WordPress gives a draft no slug until it is
// published, and then a free one, so an item that is not published gives way
// to a slug a published item of the same schema holds in WordPress: it takes
// slug-2, slug-3, ... instead. Otherwise a draft that comes first in the source
// would take the live page's slug and push the live page, and its old URL, to
// slug-2 (runBatch renames whichever item asks second). An item an earlier run
// imported keeps the old rule, so a re-sync renames nothing.
func (r *Runner) itemSlug(it *Item, name string) string {
	slug := decodeSlug(it.Slug)
	if slug == "" {
		slug = author.Slugify(name)
		if strings.HasPrefix(slug, "author-") && !hasASCIISlugChar(name) {
			slug = "" // the hash form author.Slugify gives a name in another script
		}
	}
	if !hasASCIISlugChar(slug) {
		// A slug in another script (自行车维修指南, привет-мир) has nothing a
		// Hatamoto slug can keep, so the item would fail with "slug is empty".
		// The type and WordPress id make a slug that is stable across re-syncs;
		// the old address gets a 301 to it like any other moved one.
		slug = fallbackSlug(it)
	}
	if st := itemStatus(it); st == entity.StatusPublished || st == entity.StatusScheduled || slug == "" {
		return slug
	}
	if _, again := r.prior[it.ID]; again {
		return slug // imported by an earlier run: a re-sync does not rename it
	}
	held := r.publishedSlugs()[r.schemaOf[it.Type]]
	if owner, ok := held[slug]; !ok || owner == it.ID {
		return slug
	}
	for n := 2; n <= maxSlugTries; n++ {
		if _, ok := held[fmt.Sprintf("%s-%d", slug, n)]; !ok {
			return fmt.Sprintf("%s-%d", slug, n)
		}
	}
	return slug // runBatch renames it if it is still taken
}

// publishedSlugs maps each schema to the slugs its published (or scheduled)
// items hold in WordPress, and the id of the item holding each.
func (r *Runner) publishedSlugs() map[string]map[string]string {
	if r.pubSlugs != nil {
		return r.pubSlugs
	}
	r.pubSlugs = map[string]map[string]string{}
	for i := range r.dump.Items {
		it := &r.dump.Items[i]
		schema, ok := r.schemaOf[it.Type]
		if !ok || it.Slug == "" {
			continue
		}
		if st := itemStatus(it); st != entity.StatusPublished && st != entity.StatusScheduled {
			continue
		}
		if r.pubSlugs[schema] == nil {
			r.pubSlugs[schema] = map[string]string{}
		}
		if _, taken := r.pubSlugs[schema][decodeSlug(it.Slug)]; !taken {
			r.pubSlugs[schema][decodeSlug(it.Slug)] = it.ID
		}
	}
	return r.pubSlugs
}

func decodeSlug(s string) string {
	if un, err := url.PathUnescape(s); err == nil {
		return un
	}
	return s
}

// hasASCIISlugChar reports whether s keeps anything once a Hatamoto slug drops
// every character outside a-z, 0-9 and the hyphen (entity.normalizeSlug).
func hasASCIISlugChar(s string) bool {
	for _, c := range strings.ToLower(s) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			return true
		}
	}
	return false
}

// fallbackSlug is the slug of an item whose WordPress slug and title have no
// letter or digit a Hatamoto slug can hold: its type and WordPress id, such as
// "post-54" or "group-ride-7".
func fallbackSlug(it *Item) string {
	typ := strings.Trim(cptSlugRe.ReplaceAllString(strings.ToLower(it.Type), "-"), "-")
	if typ == "" {
		typ = "item"
	}
	return typ + "-" + strings.Trim(cptSlugRe.ReplaceAllString(it.ID, "-"), "-")
}

// maxNameLen is the longest entity name the database stores (varchar 255).
const maxNameLen = 255

// itemName is the entity name of an item: its title, or its slug or "Untitled
// <id>" when it has none. WordPress allows titles of any length; a longer one is
// cut to maxNameLen characters and cut is true, so the item is stored instead of
// failing on the column.
func itemName(it *Item) (name string, cut bool) {
	name = strings.TrimSpace(it.Title)
	if name == "" {
		name = firstNonEmpty(decodeSlug(it.Slug), "Untitled "+it.ID)
	}
	if r := []rune(name); len(r) > maxNameLen {
		return strings.TrimSpace(string(r[:maxNameLen])), true
	}
	return name, false
}

// siteLanguage is the language of the target site (the settings step has run;
// the site store caches the row).
func (r *Runner) siteLanguage(ctx context.Context) (string, error) {
	c, err := r.d.Site.Get(ctx)
	if err != nil {
		return "", err
	}
	return c.Language, nil
}

// buildItem makes the ImportItem of one WordPress item.
func (r *Runner) buildItem(ctx context.Context, it *Item, withEntities bool) (entity.ImportItem, RewriteStats, error) {
	content, _, st := r.body(ctx, it, withEntities)
	attrs := map[string]any{"content": content}
	if it.Excerpt != "" {
		attrs["excerpt"] = it.Excerpt
	}
	if it.FeaturedMedia != "" {
		if m, ok := r.media.byID[it.FeaturedMedia]; ok && m.PublicURL != nil {
			attrs["featured_image"] = *m.PublicURL
		}
	}
	if s := it.SEO; s.Title != "" || s.Description != "" || s.NoIndex || s.NoFollow || s.OGImage != "" || s.Canonical != "" {
		defaults, sep, renamed := r.titleDefaults(ctx, it)
		title, exact := ownTitle(s, it.Title, r.dump.Site.Title, sep, renamed, defaults)
		putSEOTitle(attrs, SEO{Title: title, TitleExact: exact})
		if s.Description != "" {
			attrs["meta_description"] = s.Description
		}
		if s.NoIndex {
			attrs["no_index"] = true
		}
		if s.NoFollow {
			// The SEO panel's "Do not follow links" switch.
			attrs["seo"] = map[string]any{"robots": "nofollow"}
		}
		if c := canonicalAttr(s.Canonical, it.Link, func(h string) bool { return r.hosts[h] }); c != "" {
			attrs["canonical_url"] = c
		}
		if s.OGImage != "" {
			if IsWPContent(s.OGImage) {
				if u := r.mediaURL(ctx, s.OGImage); u != "" {
					attrs["og_image"] = u
				}
			} else {
				attrs["og_image"] = s.OGImage
			}
		}
	}
	if t := socialTitle(it.SEO, it.Title); t != "" {
		attrs["og_title"] = t
	}
	if d := strings.TrimSpace(it.SEO.OGDescription); d != "" && d != strings.TrimSpace(it.SEO.Description) {
		attrs["og_description"] = d
	}
	if it.Type == "post" {
		var tags []string
		for _, t := range it.Terms {
			if t.Taxonomy != "post_tag" {
				continue
			}
			for _, term := range r.dump.Terms {
				if term.Taxonomy == t.Taxonomy && term.Slug == t.Slug {
					tags = append(tags, term.Name)
				}
			}
		}
		if len(tags) > 0 {
			attrs["tags"] = tags
		}
	}
	for k, v := range r.acfAttrs(ctx, it, withEntities) {
		attrs[k] = v
	}
	for k, v := range r.diviAttrs(ctx, it, withEntities) {
		attrs[k] = v
	}
	layout := false
	if _, ok := attrs["page_doc"]; !ok {
		layout = r.layoutAttrs(ctx, it, attrs, withEntities)
	}
	if _, ok := attrs["page_doc"]; !ok {
		if doc := r.diviStaleDoc(ctx, it, content); doc != nil {
			attrs["page_doc"] = doc
		}
	}
	rawAttrs, err := jsonx.Marshal(attrs)
	if err != nil {
		return entity.ImportItem{}, st, err
	}
	wp := map[string]any{"id": it.ID, "type": it.Type, "link": it.Link, "status": it.Status, "protected": it.Protected}
	if it.Lang != "" {
		wp["lang"] = it.Lang
	}
	if it.Sticky {
		wp["sticky"] = true // kept with the post: Hatamoto has no pinned posts to map it to
	}
	meta, _ := jsonx.Marshal(map[string]any{"wordpress": wp})
	site, err := r.siteLanguage(ctx)
	if err != nil {
		return entity.ImportItem{}, st, err
	}
	locale, warn := localeFor(it.Lang, site)
	if warn != "" && !withEntities {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s %s: %s", it.Type, it.ID, warn))
	}

	name, cut := itemName(it)
	if cut && !withEntities {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s %s %q...: the title is longer than %d characters, the most a title can have here, so it was shortened", it.Type, it.ID, truncateRunes(name, 60), maxNameLen))
	}
	slug := r.itemSlug(it, name)
	ii := entity.ImportItem{
		Key: r.key(it.ID), SchemaSlug: r.schemaOf[it.Type], Name: name, Slug: slug, Locale: locale, Status: itemStatus(it),
		Attributes: rawAttrs, Metadata: meta,
		CreatedAt: it.Date, UpdatedAt: it.Modified,
	}
	if layout {
		ii.ReplacePaths = append(ii.ReplacePaths, "page_doc")
	}
	r.holdForRule(it, &ii)
	if ii.Status == entity.StatusPublished || ii.Status == entity.StatusScheduled {
		ii.PublishedAt = it.Date
	}
	if it.ParentID != "" {
		if r.deleted[it.ParentID] {
			// Its parent stays deleted: import it at the top level. Only a new
			// child counts, and only once (not again in the links pass).
			if _, old := r.prior[it.ID]; !old && !withEntities {
				r.orphans++
			}
		} else if _, ok := r.infos[it.ParentID]; ok || r.inSet(it.ParentID) {
			ii.ParentKey = r.key(it.ParentID)
		}
	}
	ii.Slug = r.slugOffServerPaths(ctx, it, ii, site)
	if id, ok := r.authorIDs[it.AuthorKey]; ok {
		ii.BylinePersonID = &id
	}
	return ii, st, nil
}

func (r *Runner) inSet(id string) bool {
	for i := range r.dump.Items {
		if r.dump.Items[i].ID == id && r.dump.Items[i].Status != wpTrash {
			if _, ok := r.schemaOf[r.dump.Items[i].Type]; ok {
				return true
			}
		}
	}
	return false
}

// importContent imports pages, posts and custom post types.
func (r *Runner) importContent(ctx context.Context) error {
	items := r.selectItems()
	r.say("content", "%d items", len(items))
	edited, err := r.st.EditedEntities(ctx)
	if err != nil {
		return err
	}
	r.edited = edited
	if !r.opts.RestoreDeleted {
		if r.deleted, err = r.st.DeletedEntities(ctx); err != nil {
			return err
		}
	}
	if r.prior, err = r.st.All(ctx, KindEntity); err != nil {
		return err
	}
	r.adoptStarterHome(ctx)
	var batch []entity.ImportItem
	var batchSrc []*Item
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		defer func() { batch, batchSrc = nil, nil }()
		return r.runBatch(ctx, batch, batchSrc)
	}
	for _, it := range items {
		if r.deleted[it.ID] {
			r.res.KeptDeleted = append(r.res.KeptDeleted, fmt.Sprintf("%s %q (%s)", it.Type, it.Title, it.ID))
			if it.Status == wpPublish && it.Link != "" {
				if r.deletedPaths == nil {
					r.deletedPaths = map[string]bool{}
				}
				r.deletedPaths[normPath(pathOf(it.Link))] = true
			}
			continue // the id map row stays: the next run still knows
		}
		if edited[it.ID] {
			label := fmt.Sprintf("%s %q (%s)", it.Type, it.Title, it.ID)
			if r.opts.KeepEdited || r.diviKeep(ctx, it) || r.layoutKeep(ctx, it) {
				if err := r.keepEdited(ctx, it); err != nil {
					r.fail(it, err)
				} else {
					r.res.KeptEdits = append(r.res.KeptEdits, label)
				}
				continue
			}
			r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, label)
		}
		ii, st, err := r.buildItem(ctx, it, false)
		if err != nil {
			r.fail(it, err)
			continue
		}
		r.res.MediaRewritten += st.MediaRewritten
		r.res.Unresolved = append(r.res.Unresolved, st.Unresolved...)
		r.infos[it.ID] = &entInfo{item: it, body: ii}
		batch, batchSrc = append(batch, ii), append(batchSrc, it)
		if len(batch) >= 500 {
			if err := flush(); err != nil {
				return err
			}
			r.say("content", "%d/%d", r.res.Created+r.res.Updated+r.res.Failed, len(items))
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if err := r.listGoneAtSource(ctx); err != nil {
		return err
	}
	if w := renamedWarning(r.renamed); w != "" {
		r.res.Warnings = append(r.res.Warnings, w)
	}
	if w := editsWarning(len(r.res.OverwrittenEdits), len(r.res.KeptEdits)); w != "" {
		r.res.Warnings = append(r.res.Warnings, w)
	}
	if r.orphans > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d items were imported without their parent page, which you deleted here after an earlier import", r.orphans))
	}
	return nil
}

// listGoneAtSource notes the published items of an earlier run that the source
// no longer has. The import never deletes, so without this list a post deleted
// in WordPress stays public with nobody told. Only content types this source
// brought items of are compared: an export of posts alone says nothing about
// pages.
func (r *Runner) listGoneAtSource(ctx context.Context) error {
	seen, schemas := map[string]bool{}, map[string]bool{}
	for i := range r.dump.Items {
		it := &r.dump.Items[i]
		if it.Status == wpTrash {
			continue
		}
		seen[it.ID] = true
		if slug, ok := r.schemaOf[it.Type]; ok {
			schemas[slug] = true
		}
	}
	live, err := r.st.PublishedEntities(ctx)
	if err != nil {
		return err
	}
	for _, e := range live {
		if !seen[e.SourceID] && schemas[e.Schema] {
			r.res.GoneAtSource = append(r.res.GoneAtSource, fmt.Sprintf("%s %q (%s)", e.Schema, e.Name, e.SourceID))
		}
	}
	if n := len(r.res.GoneAtSource); n > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d items of an earlier import are not in WordPress any more but still public here. The report lists them under Not in WordPress any more; the import never deletes", n))
	}
	return nil
}

// layoutKeep reports whether an item edited in Hatamoto is left alone because
// its page has a builder layout: the page shows that layout in place of its
// body, so writing the WordPress body under it changes nothing anyone sees,
// and replacing the layout would throw away the owner's builder work. Like a
// Divi page, it is kept whole and listed as kept, never as overwritten.
func (r *Runner) layoutKeep(ctx context.Context, it *Item) bool {
	id, ok, err := r.st.Lookup(ctx, KindEntity, it.ID)
	if err != nil || !ok {
		return false
	}
	ent, err := r.d.Entities.GetEntity(ctx, id)
	if err != nil {
		return false
	}
	var attrs map[string]jsontext.Value
	if jsonx.Unmarshal(ent.Attributes, &attrs, jsonx.StoredLoose) != nil {
		return false
	}
	if doc := attrs["page_doc"]; len(doc) == 0 || string(doc) == "null" {
		return false
	}
	if _, hasData := it.Meta[elementorDataKey]; hasData && builtWithElementor(it.Meta) || slices.Contains(DetectBuilders(it.Content), "Elementor") {
		r.recordBuilderPage(it, layoutResult{Builder: "Elementor", Route: RouteJSON, Note: "edited in Hatamoto since the import: layout left alone"})
	}
	return true
}

// keepEdited adopts the entity an earlier run created for it, untouched.
func (r *Runner) keepEdited(ctx context.Context, it *Item) error {
	id, ok, err := r.st.Lookup(ctx, KindEntity, it.ID)
	if err != nil || !ok {
		return fmt.Errorf("edited item has no entity: %v", err)
	}
	ent, err := r.d.Entities.GetEntity(ctx, id)
	if err != nil {
		return err
	}
	if sc, err := r.d.Entities.GetSchema(ctx, ent.SchemaID); err == nil {
		ent.Schema = sc
	}
	r.byID[ent.ID] = ent
	r.infos[it.ID] = &entInfo{item: it, ent: ent} // no body: the link pass leaves it alone
	return nil
}

func (r *Runner) fail(it *Item, err error) {
	r.res.Failed++
	r.res.Errors = append(r.res.Errors, ItemError{Kind: it.Type, ID: it.ID, Title: it.Title, Err: err.Error()})
	delete(r.infos, it.ID)
}

// maxSlugTries is how many numbered slugs (slug-2, slug-3, ...) an imported
// item tries before it fails.
const maxSlugTries = 25

// runBatch imports one batch. An item whose slug is taken (WordPress allows
// one per date or parent, Hatamoto one per schema, and the site may have a page
// of that name already) is renamed slug-2, slug-3, ...: the imported item
// gives way, never the page that is there.
func (r *Runner) runBatch(ctx context.Context, batch []entity.ImportItem, src []*Item) error {
	pending, pendingSrc := batch, src
	base := make([]string, len(batch))
	for i := range batch {
		base[i] = batch[i].Slug
	}
	for try := 1; len(pending) > 0; try++ {
		keys := make([]string, len(pending))
		for i := range pending {
			keys[i] = pending[i].Key
		}
		r.noteEntityVersions(ctx, keys)
		res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: SourceName, Items: pending})
		if err != nil {
			return err
		}
		var next []entity.ImportItem
		var nextSrc []*Item
		var nextBase []string
		for i, ir := range res.Items {
			it := pendingSrc[i]
			switch {
			case ir.Err != nil && errors.Is(ir.Err, entity.ErrSlugAlreadyExists) && try < maxSlugTries:
				b := pending[i]
				b.Slug = fmt.Sprintf("%s-%d", base[i], try+1)
				next, nextSrc, nextBase = append(next, b), append(nextSrc, it), append(nextBase, base[i])
			case ir.Err != nil:
				r.fail(it, ir.Err)
			default:
				if pending[i].Slug != base[i] {
					r.renamed = append(r.renamed, fmt.Sprintf("%s %q %s -> %s", it.Type, it.Title, base[i], pending[i].Slug))
				}
				r.record(ctx, it, ir, pending[i])
			}
		}
		pending, pendingSrc, base = next, nextSrc, nextBase
	}
	return nil
}

// renamedListMax is how many renamed items the warning names.
const renamedListMax = 5

// renamedWarning is the warning that lists the items saved under a numbered
// slug, or "" when there are none. Without it a WordPress page lands at
// /home-2/ (the site has a page at /home/) and nothing says so.
func renamedWarning(renamed []string) string {
	if len(renamed) == 0 {
		return ""
	}
	shown := renamed[:min(len(renamed), renamedListMax)]
	head := fmt.Sprintf("%d items were saved under a numbered slug because their slug is taken on this site", len(renamed))
	if len(renamed) == 1 {
		head = "1 item was saved under a numbered slug because its slug is taken on this site"
	}
	w := head + ": " + strings.Join(shown, ", ")
	if more := len(renamed) - len(shown); more > 0 {
		w += fmt.Sprintf(" and %d more", more)
	}
	return w
}

func (r *Runner) record(ctx context.Context, it *Item, ir entity.ImportItemResult, ii entity.ImportItem) {
	adopted := it.ID == r.adoptedHome && r.adoptedHome != ""
	unchanged := ir.Unchanged
	if adopted {
		ir.Created = true // it took over the starter home page: new to the owner
	}
	if ir.Created {
		r.res.Created++
	} else {
		r.res.Updated++
	}
	ent, err := r.d.Entities.GetEntity(ctx, ir.ID)
	if err != nil {
		r.fail(it, err)
		return
	}
	if sc, err := r.schema(ctx, ii.SchemaSlug); err == nil {
		ent.Schema = sc
	}
	r.byID[ent.ID] = ent
	if info, ok := r.infos[it.ID]; ok {
		info.ent, info.body, info.created = ent, ii, ir.Created
	}
	switch {
	case adopted:
		// The raw takeover UPDATE changed an existing row: undo restores it, never deletes it.
		r.ledger(ctx, LedgerEntry{Kind: LedgerEntity, Target: ent.ID.String(), Action: ActionChanged, Label: ent.Name,
			BeforeVersion: &r.adoptedHomeVersion, AfterVersion: &ent.Version})
	case !unchanged:
		r.ledgerEntity(ctx, ent, ii.Key, ir.Created)
	}
	if err := r.st.Put(ctx, r.run.ID, KindEntity, it.ID, ent.ID, stamp(ent.UpdatedAt)); err != nil {
		r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
	}
	r.assignTerms(ctx, it, ent)
}

// assignTerms replaces the entity's terms with the item's categories and custom
// terms, unless the owner chose others and they are to be kept.
func (r *Runner) assignTerms(ctx context.Context, it *Item, ent *entity.Entity) {
	var ids []uuid.UUID
	for _, t := range it.Terms {
		if id, ok := r.termIDs[t.Taxonomy+":"+t.Slug]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) > 64 {
		ids = ids[:64]
	}
	if r.keepTerms(it, ids) {
		return
	}
	if err := r.d.Taxonomy.ReplaceEntityTerms(ctx, ent.ID, ids); err != nil {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("terms of %q: %v", it.Title, err))
		return
	}
	if err := r.st.Put(ctx, r.run.ID, KindEntityTerms, it.ID, ent.ID, termsHash(ids)); err != nil {
		r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
	}
}

// pathOfEntity is the public path of an imported entity.
func (r *Runner) pathOfEntity(ctx context.Context, snap *entity.URLSnapshot, ent *entity.Entity) string {
	var ancestors []string
	cur := ent
	for i := 0; i < 10 && cur.ParentID != nil; i++ {
		p, ok := r.byID[*cur.ParentID]
		if !ok {
			var err error
			if p, err = r.d.Entities.GetEntity(ctx, *cur.ParentID); err != nil {
				break
			}
			r.byID[p.ID] = p
		}
		ancestors = append([]string{p.Slug}, ancestors...)
		cur = p
	}
	return snap.EntityPath(ent, ancestors)
}

// maxProbeURLs caps how many unresolved links the old site is asked about.
const maxProbeURLs = 500

// noteUnresolved remembers unresolved link paths, deduplicated by normalised
// path, in discovery order, up to maxProbeURLs. The first path as written is
// kept: the old site is asked for that one (a trailing slash matters to it).
func (r *Runner) noteUnresolved(paths []string) {
	for _, p := range paths {
		n := normPath(p)
		if _, seen := r.unresolvedLinks[n]; seen || len(r.unresolvedOrder) >= maxProbeURLs {
			continue
		}
		if r.unresolvedLinks == nil {
			r.unresolvedLinks = map[string]string{}
		}
		r.unresolvedLinks[n] = p
		r.unresolvedOrder = append(r.unresolvedOrder, n)
	}
}

// rewriteLinks computes each entity's new path, then redoes the bodies that
// link to other pages so those links point at entities (data-entity-id).
func (r *Runner) rewriteLinks(ctx context.Context) error {
	snap, err := r.d.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return err
	}
	for _, info := range r.infos {
		if info.ent == nil {
			continue
		}
		info.newPath = r.pathOfEntity(ctx, snap, info.ent)
		if p := normPath(pathOf(info.item.Link)); info.item.Link != "" && p != "" {
			if !strings.Contains(info.item.Link, "?p=") && !strings.Contains(info.item.Link, "?page_id=") {
				r.oldPaths[p] = info
			}
		}
	}
	var batch []entity.ImportItem
	var src []*Item
	for _, info := range r.infos {
		if info.ent == nil || !strings.Contains(attrOf(info.body, "content"), "href=") {
			continue
		}
		ii, st, err := r.buildItem(ctx, info.item, true)
		if err != nil {
			continue
		}
		r.res.LinksRewritten += st.LinksRewritten
		r.noteUnresolved(st.UnresolvedLinks)
		ii.Slug = info.ent.Slug // a slug retry must keep its suffix
		batch, src = append(batch, ii), append(src, info.item)
	}
	r.say("links", "%d bodies with links", len(batch))
	for len(batch) > 0 {
		n := min(len(batch), 500)
		res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: SourceName, Items: batch[:n]})
		if err != nil {
			return err
		}
		for i, ir := range res.Items {
			if ir.Err != nil {
				r.res.Errors = append(r.res.Errors, ItemError{Kind: "links", ID: src[i].ID, Title: src[i].Title, Err: ir.Err.Error()})
				continue
			}
			// The rewrite is an import write too: stamp it, so it does not look like an owner edit.
			if ent, err := r.d.Entities.GetEntity(ctx, ir.ID); err == nil {
				if !ir.Unchanged {
					r.ledgerRewrite(ctx, ent, r.key(src[i].ID))
				}
				if err := r.st.Put(ctx, r.run.ID, KindEntity, src[i].ID, ent.ID, stamp(ent.UpdatedAt)); err != nil {
					r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
				}
			}
		}
		batch, src = batch[n:], src[n:]
	}
	return nil
}

// attrOf reads a string attribute of an import item.
func attrOf(ii entity.ImportItem, key string) string {
	var m map[string]any
	if jsonx.Unmarshal(ii.Attributes, &m, jsonx.StoredLoose) != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

// editsWarning is the report line about the items edited here since the last
// import: how many this run overwrote and how many it left alone. It names
// the wizard's option and the command's flag, since both front doors show it.
func editsWarning(overwritten, kept int) string {
	var parts []string
	if overwritten == 1 {
		parts = append(parts, "1 item you edited here since the last import was overwritten with the WordPress version. To leave edited items alone, turn on Keep my edits on re-import when you re-sync (--keep-edited on the command line).")
	} else if overwritten > 1 {
		parts = append(parts, fmt.Sprintf("%d items you edited here since the last import were overwritten with the WordPress version. To leave edited items alone, turn on Keep my edits on re-import when you re-sync (--keep-edited on the command line).", overwritten))
	}
	if kept == 1 {
		parts = append(parts, "1 item you edited here since the last import was left as it is, so its changes in WordPress are not here.")
	} else if kept > 1 {
		parts = append(parts, fmt.Sprintf("%d items you edited here since the last import were left as they are, so their changes in WordPress are not here.", kept))
	}
	return strings.Join(parts, " ")
}
