package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/person"
)

const entitiesPerPage = 20

// usesVisualEditor reports whether e has an editor beyond the generic form: the
// Go page editor (page_editor.go) for pages and every entity with Page Builder
// sections, and the Go blog editor (blog_editor.go) for post types.
func usesVisualEditor(sc *entity.EntitySchema, e *entity.Entity) bool {
	return pageEditorFor(sc, e) || postEditorFor(sc)
}

// reuseSchemaIDs are the built-in block and theme part types. They are managed
// under Theme (Blocks, Layout parts), so Entities leaves them out of its list,
// counts, type tabs, New menu and pickers; a site's own type named "block" is
// not one of them.
func reuseSchemaIDs(schemas []*entity.EntitySchema) []uuid.UUID {
	var ids []uuid.UUID
	for _, sc := range schemas {
		if entity.IsReuseSchema(sc) {
			ids = append(ids, sc.ID)
		}
	}
	return ids
}

func (a *Admin) mountEntities(authed *httpx.Group) {
	authed.HandleFunc("GET /entities", a.handleEntities)
	authed.HandleFunc("POST /entities/bulk", a.handleEntitiesBulk)
	authed.HandleFunc("GET /entities/new", a.handleEntityNew)
	authed.Group("", a.RequireCan(authz.ActionEntityCreate)).HandleFunc("POST /entities/drafts", a.handleEntityDraft)
	ord := authed.Group("", a.RequireCan(authz.ActionEntityReorder))
	ord.HandleFunc("GET /entities/order", a.handleEntityOrder)
	ord.HandleFunc("GET /entities/export", a.handleEntityExportForm)
	ord.HandleFunc("GET /entities/export.csv", a.handleEntityExport)
	ord.HandleFunc("POST /entities/{id}/move", a.handleEntityMove)
	authed.HandleFunc("GET /entities/parent-options", a.handleParentOptions)
	authed.HandleFunc("POST /entities", a.handleEntityCreate)
	authed.HandleFunc("GET /entities/{id}", a.handleEntityEdit)
	authed.HandleFunc("POST /entities/{id}", a.handleEntitySave)
	authed.Group("", a.RequireCan(authz.ActionEntityHandback)).HandleFunc("POST /entities/{id}/origin", a.handleEntityHandBack)
	authed.HandleFunc("POST /entities/{id}/analyze", a.handleEntityAnalyze)
	authed.HandleFunc("POST /entities/{id}/seo", a.handleEntitySEOInline)
	authed.HandleFunc("POST /entities/{id}/status", a.handleEntityStatus)
	authed.Group("", a.RequireCan(authz.ActionEntityDuplicate)).HandleFunc("POST /entities/{id}/duplicate", a.handleEntityDuplicate)
	authed.HandleFunc("GET /entities/{id}/delete", a.handleEntityDeleteConfirm)
	authed.HandleFunc("POST /entities/{id}/delete", a.handleEntityDelete)
	authed.HandleFunc("GET /entities/{id}/translations", a.handleTranslations)
	authed.HandleFunc("GET /entities/{id}/versions", a.handleVersions)
	authed.HandleFunc("GET /entities/{id}/versions/compare", a.handleVersionCompare)
	authed.HandleFunc("GET /entities/{id}/versions/{version}", a.handleVersionView)
	authed.HandleFunc("GET /entities/{id}/versions/{version}/restore", a.handleVersionRestoreConfirm)
	authed.HandleFunc("POST /entities/{id}/versions/{version}/restore", a.handleVersionRestore)
	sh := authed.Group("", a.RequireCan(authz.ActionEntityShare))
	sh.HandleFunc("GET /entities/{id}/share", a.handleShare)
	sh.HandleFunc("POST /entities/{id}/share", a.handleShareCreate)
	sh.HandleFunc("POST /entities/{id}/builder/preview-link", a.handlePreviewLink)
	sh.HandleFunc("POST /entities/{id}/share/{link}/revoke", a.handleShareRevoke)
	tr := authed.Group("", a.RequireCan(authz.ActionEntityTranslate))
	tr.HandleFunc("GET /entities/{id}/translations/candidates", a.handleTranslationCandidates)
	tr.HandleFunc("POST /entities/{id}/translations/link", a.handleTranslationLink)
	tr.HandleFunc("GET /entities/{id}/translations/unlink", a.handleTranslationUnlinkConfirm)
	tr.HandleFunc("POST /entities/{id}/translations/unlink", a.handleTranslationUnlink)
	tr.HandleFunc("POST /entities/{id}/translations/original", a.handleTranslationOriginal)
	tr.HandleFunc("GET /entities/{id}/translations/new", a.handleTranslationCopyNew)
	tr.HandleFunc("POST /entities/{id}/translations/copy", a.handleTranslationCopy)
	authed.Group("", a.RequireCan(authz.ActionEntityVersionRestore)).HandleFunc("POST /entities/{id}/versions/{version}/nodes/{node}/restore", a.handleVersionRestoreNode)
	authed.Group("", a.RequireCan(authz.ActionEntityRead)).HandleFunc("GET /entities/{id}/builder/node-versions", a.handleBuilderNodeVersions)
}

// entitiesData feeds entities/list. The unfiltered list has the Create menu and
// a description; a type's list has Primary (its one "New <type>" button) instead
// and no description.
type entitiesData struct {
	Title       string
	Description string
	Menu        *ui.ButtonMenu
	Primary     *ui.Action
	Actions     []ui.Button
	Table       ui.Table
	// Results is Table without its filter bar: the page renders the bar itself (outside the
	// swapped results) so a live update keeps an open popover.
	Results ui.Table
	Status  string // the live-region text, e.g. "12 entities"
}

// maxParentOptions caps the Parent filter (the parents with the most children).
const maxParentOptions = 50

// Admin text of the entity list page: filters, chips, columns, rows, header and
// the Create menu.
var (
	msgEntitiesFilterAll          = i18n.AM("admin.entities.filter_all", "All")
	msgEntitiesAllAuthors         = i18n.AM("admin.entities.all_authors", "All authors")
	msgEntitiesAllTypes           = i18n.AM("admin.entities.all_types", "All types")
	msgEntitiesType               = i18n.AM("admin.entities.type", "Type")
	msgEntitiesUpdated            = i18n.AM("admin.entities.updated", "Updated")
	msgEntitiesSortManual         = i18n.AM("admin.entities.sort_manual", "Manual order")
	msgEntitiesTitle              = i18n.AM("admin.entities.title", "Title")
	msgEntitiesSort               = i18n.AM("admin.entities.sort", "Sort")
	msgEntitiesUpdatedFrom        = i18n.AM("admin.entities.updated_from", "Updated from")
	msgEntitiesUpdatedTo          = i18n.AM("admin.entities.updated_to", "Updated to")
	msgEntitiesTerm               = i18n.AM("admin.entities.term", "Term")
	msgEntitiesAnyParent          = i18n.AM("admin.entities.any_parent", "Any parent")
	msgEntitiesAllTerms           = i18n.AM("admin.entities.all_terms", "All terms")
	msgEntitiesSearchLabel        = i18n.AM("admin.entities.search_label", "Search titles and URLs")
	msgEntitiesChipUpdatedFrom    = i18n.AM("admin.entities.chip_updated_from", "Updated from {date}")
	msgEntitiesChipUpdatedTo      = i18n.AM("admin.entities.chip_updated_to", "Updated to {date}")
	msgEntitiesChipAuthor         = i18n.AM("admin.entities.chip_author", "Author: {name}")
	msgEntitiesChipTerm           = i18n.AM("admin.entities.chip_term", "Term: {name}")
	msgEntitiesListError          = i18n.AM("admin.entities.list_error", "The entities could not be loaded.")
	msgEntitiesCaptionSEO         = i18n.AM("admin.entities.caption_seo", "{caption} SEO")
	msgEntitiesEmptyTitle         = i18n.AM("admin.entities.empty_title", "No entities match")
	msgEntitiesEmptyBody          = i18n.AM("admin.entities.empty_body", "Try other filters, or create the first one.")
	msgEntitiesChildren           = i18n.AM("admin.entities.children", "Children")
	msgEntitiesCreateEntity       = i18n.AM("admin.entities.create_entity", "Create entity")
	msgEntitiesUnknownTypeName    = i18n.AM("admin.entities.unknown_type_name", "Unknown")
	msgEntitiesPublishedEnds      = i18n.AM("admin.entities.published_ends", "Published, ends {date}")
	msgEntitiesPublish            = i18n.AM("admin.entities.publish", "Publish")
	msgEntitiesMoveToDraft        = i18n.AM("admin.entities.move_to_draft", "Move to draft")
	msgEntitiesArchive            = i18n.AM("admin.entities.archive", "Archive")
	msgEntitiesBulkDeleteConfirm  = i18n.AP("admin.entities.bulk_delete_confirm", "Delete {n} selected entities? This cannot be undone.", "one", "Delete {n} selected entity? This cannot be undone.")
	msgEntitiesRowSettings        = i18n.AM("admin.entities.row_settings", "Settings")
	msgEntitiesUnpublish          = i18n.AM("admin.entities.unpublish", "Unpublish")
	msgEntitiesUnpublishRemoves   = i18n.AM("admin.entities.unpublish_removes", "Unpublishing removes it from those pages.")
	msgEntitiesDeleteNamedConfirm = i18n.AM("admin.entities.delete_named_confirm", "“{name}” and its version history will be deleted. This cannot be undone.")
	msgEntitiesListDesc           = i18n.AM("admin.entities.list_desc", "Pages, posts and other content on your site.")
	msgEntitiesCountEntities      = i18n.AP("admin.entities.count_entities", "{n} entities", "one", "{n} entity")
	msgEntitiesCountTyped         = i18n.AM("admin.entities.count_typed", "{n} {noun}")
	msgEntitiesViewSEO            = i18n.AM("admin.entities.view_seo", "SEO")
	msgEntitiesReorder            = i18n.AM("admin.entities.reorder", "Reorder")
	msgEntitiesExportCSV          = i18n.AM("admin.entities.export_csv", "Export CSV")
	msgEntitiesCreate             = i18n.AM("admin.entities.create", "Create")
	msgEntitiesChooseType         = i18n.AM("admin.entities.choose_type", "Choose a type")
	msgEntitiesAllEntities        = i18n.AM("admin.entities.all_entities", "All entities")
)

var statusLabels = []struct{ Value, Label string }{
	{"", msgEntitiesFilterAll}, {"published", msgEntitiesStatusPublished}, {"draft", msgEntitiesStatusDraft}, {"scheduled", msgEntitiesStatusScheduled}, {"archived", msgEntitiesStatusArchived},
}

// statusBadge is the badge of a status in the admin language; a status the
// list does not know keeps its stored value, capitalised.
func statusBadge(l i18n.Localizer, s entity.EntityStatus) *ui.Badge {
	kind := "neutral"
	switch s {
	case entity.StatusPublished:
		kind = "success"
	case entity.StatusScheduled:
		kind = "info"
	case entity.StatusArchived:
		kind = "warning"
	}
	label := string(s)
	switch s {
	case entity.StatusDraft:
		label = l.T(msgEntitiesStatusDraft)
	case entity.StatusPublished:
		label = l.T(msgEntitiesStatusPublished)
	case entity.StatusScheduled:
		label = l.T(msgEntitiesStatusScheduled)
	case entity.StatusArchived:
		label = l.T(msgEntitiesStatusArchived)
	default:
		if label != "" {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
	}
	return &ui.Badge{Label: label, Kind: kind}
}

// listParams are the entity list's filters, read from the URL.
type listParams struct {
	q, status, typ, author, term, under, from, to, sortKey, dir string
	view                                                        string // "" (default columns) or seoView
	page                                                        int
}

func readListParams(r *http.Request) listParams {
	q := r.URL.Query()
	p := listParams{
		q: strings.TrimSpace(q.Get("q")), status: q.Get("status"), typ: q.Get("type"), author: q.Get("author"), term: q.Get("term"), under: q.Get("under"),
		from: q.Get("from"), to: q.Get("to"), sortKey: q.Get("sort"), dir: q.Get("dir"),
	}
	if q.Get("view") == seoView {
		p.view = seoView
	}
	p.page, _ = strconv.Atoi(q.Get("page"))
	if p.page < 1 {
		p.page = 1
	}
	switch p.sortKey {
	case "name", "status", "updated", "manual":
	default:
		p.sortKey = "updated"
		if p.dir == "" {
			p.dir = "desc"
		}
	}
	if p.dir != "asc" {
		p.dir = "desc"
	}
	if p.sortKey == "name" && q.Get("dir") == "" {
		p.dir = "asc"
	}
	return p
}

// query is the URL state that links keep (everything but the page).
func (p listParams) query() url.Values {
	v := url.Values{}
	for k, s := range map[string]string{"q": p.q, "status": p.status, "type": p.typ, "author": p.author, "term": p.term, "under": p.under, "from": p.from, "to": p.to} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if p.view != "" {
		v.Set("view", p.view)
	}
	if p.sortKey != "updated" || p.dir != "desc" {
		v.Set("sort", p.sortKey)
		v.Set("dir", p.dir)
	}
	return v
}

// manualSortable reports whether the list can show this type in its stored
// manual order: one type is chosen and its entries are not a tree. A tree's
// stored order is per parent, so a flat list of it would not match the Reorder page.
func manualSortable(sc *entity.EntitySchema) bool {
	return sc != nil && !entity.IsReuseSchema(sc) && !schemaIsNested(sc)
}

// hrefWithout is the list URL with the given params dropped (and paging reset).
func (p listParams) hrefWithout(prefix string, keys ...string) string {
	q := p.query()
	for _, k := range keys {
		q.Del(k)
	}
	if len(q) == 0 {
		return prefix + "/entities"
	}
	return prefix + "/entities?" + q.Encode()
}

// chips are the removable chips of the popover filters in use.
func (p listParams) chips(l i18n.Localizer, prefix string, loc *time.Location, authors map[uuid.UUID]string, termOpts []ui.Option) []ui.Chip {
	var out []ui.Chip
	day := func(s string) string {
		if t, ok := parseDay(s, loc); ok {
			return fmtDate(t)
		}
		return s
	}
	if _, ok := parseDay(p.from, loc); ok {
		out = append(out, ui.Chip{Label: l.T(msgEntitiesChipUpdatedFrom, i18n.A("date", day(p.from))), RemoveHref: p.hrefWithout(prefix, "from")})
	}
	if _, ok := parseDay(p.to, loc); ok {
		out = append(out, ui.Chip{Label: l.T(msgEntitiesChipUpdatedTo, i18n.A("date", day(p.to))), RemoveHref: p.hrefWithout(prefix, "to")})
	}
	if id, err := uuid.Parse(p.author); err == nil && authors[id] != "" {
		out = append(out, ui.Chip{Label: l.T(msgEntitiesChipAuthor, i18n.A("name", authors[id])), RemoveHref: p.hrefWithout(prefix, "author")})
	}
	for _, o := range termOpts {
		if o.Value != "" && o.Selected {
			out = append(out, ui.Chip{Label: l.T(msgEntitiesChipTerm, i18n.A("name", strings.TrimSpace(strings.ReplaceAll(o.Label, "— ", "")))), RemoveHref: p.hrefWithout(prefix, "term")})
		}
	}
	return out
}

func parseDay(s string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", s, loc)
	return t, err == nil
}

func (a *Admin) handleEntities(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	ctx := r.Context()
	l := a.requestLocalizer(r)
	p := readListParams(r)
	schemas, err := c.Entities.ListSchemas(ctx)
	if err != nil {
		a.serverErrorT(w, r, msgSchemasListLoad, err)
		return
	}
	bySlug := map[string]*entity.EntitySchema{}
	byID := map[uuid.UUID]*entity.EntitySchema{}
	for _, s := range schemas {
		byID[s.ID] = s
		if !entity.IsReuseSchema(s) {
			bySlug[s.Slug] = s
		}
	}

	f := &entity.ListEntitiesFilter{Search: p.q, Asc: p.dir == "asc", ExcludeSchemaIDs: reuseSchemaIDs(schemas)}
	switch p.sortKey {
	case "name", "status", "manual":
		f.Sort = p.sortKey
	default:
		f.Sort = "updated"
	}
	if st, err := entity.ParseStatus(p.status); err == nil {
		f.Status = &st
	}
	var resolved *entity.EntitySchema // the type the list is filtered to; nil for All and an unknown ?type=
	if p.typ == person.SchemaSlug && a.deps.People != nil {
		// People has its own list; this keeps the subnav's no-JS select working.
		Redirect(w, r, a.adminPath+"/people")
		return
	}
	if s, ok := bySlug[p.typ]; ok {
		f.SchemaID, resolved = &s.ID, s
	}
	if p.sortKey == "manual" && !manualSortable(resolved) {
		p.sortKey, p.dir, f.Sort, f.Asc = "updated", "desc", "updated", false
	}
	if id, err := uuid.Parse(p.author); err == nil {
		f.PersonID = &id
	}
	if id, err := uuid.Parse(p.term); err == nil {
		f.TermID = &id
	}
	if id, err := uuid.Parse(p.under); err == nil {
		f.Under = &id
	}
	loc := a.siteLocation(ctx)
	if t, ok := parseDay(p.from, loc); ok {
		f.UpdatedFrom = &t
	}
	if t, ok := parseDay(p.to, loc); ok {
		t = t.AddDate(0, 0, 1)
		f.UpdatedBefore = &t
	}

	authors := map[uuid.UUID]string{}
	var authorOpts []ui.Option
	if c.Authors != nil {
		if list, err := c.Authors.List(ctx); err == nil {
			authorOpts = append(authorOpts, ui.Option{Value: "", Label: l.T(msgEntitiesAllAuthors), Selected: p.author == ""})
			for _, au := range list {
				authors[au.ID] = au.Name
				authorOpts = append(authorOpts, ui.Option{Value: au.ID.String(), Label: au.Name, Selected: p.author == au.ID.String()})
			}
		}
	}
	counts := a.entityCounts(ctx, schemas, f.SchemaID)
	// The status filter is a segmented control in the toolbar; each label carries the count.
	// A live swap refreshes only the count spans, never the radios, so a choice made while a request is in flight is not undone.
	status := &ui.Segmented{Mode: "radio", Label: l.T(msgEntitiesStatus), Name: "status"}
	oob := "#entities-head"
	for _, sl := range statusLabels {
		n := counts.byStatus[sl.Value]
		if sl.Value == "" {
			n = counts.all
		}
		seg := "entities-seg-" + cmp.Or(sl.Value, "all")
		status.Items = append(status.Items, ui.SegmentedItem{Label: l.T(sl.Label), Count: strconv.Itoa(n), CountID: seg + "-n", Value: sl.Value, Pressed: p.status == sl.Value,
			Attrs: map[string]string{"id": seg}})
		oob += ",#" + seg + "-n"
	}
	// Phones have no sidebar subnav, so the type is picked here, at every width.
	typeOpts := []ui.Option{{Value: "", Label: l.T(msgEntitiesAllTypes), Selected: resolved == nil}}
	for _, ty := range counts.types {
		if ty.Slug == person.SchemaSlug {
			continue // People has its own list: a live swap cannot follow that redirect
		}
		typeOpts = append(typeOpts, ui.Option{Value: ty.Slug, Label: typePluralFor(ty.Slug, ty.Name), Selected: resolved != nil && resolved.Slug == ty.Slug})
	}
	// The filter form is one GET: what it has no field for rides along as hidden values.
	hidden := map[string]string{}
	if p.view != "" {
		hidden["view"] = p.view
	}
	var primary []ui.Filter
	if len(typeOpts) > 2 {
		primary = append(primary, ui.Filter{Name: "type", Label: l.T(msgEntitiesType), Options: typeOpts})
	} else if p.typ != "" {
		hidden["type"] = p.typ
	}
	if parentOpts := a.parentFilterOptions(ctx, l, byID, p.under); len(parentOpts) > 1 {
		primary = append(primary, ui.Filter{Name: "under", Label: l.T(msgEntitiesParent), Options: parentOpts})
	}
	if manualSortable(resolved) {
		// A flat type's entries can be listed in their stored manual order (the Reorder page sets it).
		sortOpts := []ui.Option{
			{Value: "updated", Label: l.T(msgEntitiesUpdated), Selected: p.sortKey == "updated"},
			{Value: "manual", Label: l.T(msgEntitiesSortManual), Selected: p.sortKey == "manual"},
		}
		switch p.sortKey {
		case "name":
			sortOpts = append(sortOpts, ui.Option{Value: "name", Label: l.T(msgEntitiesTitle), Selected: true})
		case "status":
			sortOpts = append(sortOpts, ui.Option{Value: "status", Label: l.T(msgEntitiesStatus), Selected: true})
		}
		primary = append(primary, ui.Filter{Name: "sort", Label: l.T(msgEntitiesSort), Options: sortOpts})
	}
	popover := []ui.Filter{
		{Name: "from", Label: l.T(msgEntitiesUpdatedFrom), Input: "date", Value: p.from},
		{Name: "to", Label: l.T(msgEntitiesUpdatedTo), Input: "date", Value: p.to},
	}
	if len(authorOpts) > 1 {
		popover = append(popover, ui.Filter{Name: "author", Label: l.T(msgEntitiesAuthor), Options: authorOpts})
	}
	termOpts := a.termFilterOptions(ctx, l, p.term)
	if len(termOpts) > 1 {
		popover = append(popover, ui.Filter{Name: "term", Label: l.T(msgEntitiesTerm), Options: termOpts})
	}
	chips := p.chips(l, a.adminPath, loc, authors, termOpts)

	types := counts.types
	caption := l.T(msgNavContent)
	if resolved != nil {
		caption = typePluralFor(resolved.Slug, resolved.Name)
	}
	res, err := c.Entities.ListEntitiesWithOffset(ctx, f, &entity.OffsetPage{Page: p.page, Limit: entitiesPerPage})
	if err != nil {
		a.logger().Error("list entities failed", "err", err)
		a.renderEntities(w, r, p, ui.Table{ID: "entities", Caption: caption, BaseURL: a.adminPath + "/entities", Error: l.T(msgEntitiesListError)}, -1, types, resolved)
		return
	}
	if res.TotalPages > 0 && p.page > res.TotalPages {
		p.page = res.TotalPages
	}

	if p.view == seoView {
		a.renderEntitiesSEO(w, r, p, res, byID, ui.Table{
			ID: "entities", Caption: l.T(msgEntitiesCaptionSEO, i18n.A("caption", caption)), BaseURL: a.adminPath + "/entities", CSRF: csrfToken(ctx), SortKey: p.sortKey, SortDir: p.dir, Query: p.q,
			SearchLabel: l.T(msgEntitiesSearchLabel), PrimaryFilters: primary, PopoverFilters: popover, Chips: chips, ClearHref: p.hrefWithout(a.adminPath, "from", "to", "author", "term"),
			Hidden: hidden, Segmented: status, ListBar: true, Live: true, Target: "entities-results", ChipsOutside: true, OOB: oob,
			Page:  ui.Pagination{Page: res.Page, PerPage: entitiesPerPage, Total: res.Total, BaseURL: a.adminPath + "/entities", Query: p.query()},
			Empty: ui.Empty{Icon: "file-text", Title: l.T(msgEntitiesEmptyTitle), Body: l.T(msgEntitiesEmptyBody)},
		}, types, resolved)
		return
	}

	// The Type column (and each row's Type cell) is dropped on a type's list.
	cols := []ui.Col{{Key: "name", Label: l.T(msgEntitiesTitle), Sortable: true}}
	if resolved == nil {
		cols = append(cols, ui.Col{Key: "type", Label: l.T(msgEntitiesType), WideOnly: true})
	}
	// Children: shown when a row on this page has entities under it; the count links to the list filtered to them.
	children := a.childCounts(ctx, res.Items)
	if len(children) > 0 {
		cols = append(cols, ui.Col{Key: "children", Label: l.T(msgEntitiesChildren), Role: "num", WideOnly: true})
	}
	// Author: only when some row on this page has one.
	hasAuthor := false
	for _, e := range res.Items {
		if (e.BylinePersonID != nil && authors[*e.BylinePersonID] != "") || e.BylineOrg {
			hasAuthor = true
			break
		}
	}
	cols = append(cols, ui.Col{Key: "status", Label: l.T(msgEntitiesStatus), Sortable: true})
	if hasAuthor {
		cols = append(cols, ui.Col{Key: "author", Label: l.T(msgEntitiesAuthor), WideOnly: true})
	}
	cols = append(cols, ui.Col{Key: "updated", Label: l.T(msgEntitiesUpdated), Sortable: true})

	var ends map[uuid.UUID]entity.Unpublish
	if c.Unpublish != nil {
		ids := make([]uuid.UUID, 0, len(res.Items))
		for _, e := range res.Items {
			if e.Status == entity.StatusPublished {
				ids = append(ids, e.ID)
			}
		}
		if m, err := c.Unpublish.UnpublishMap(ctx, ids); err == nil {
			ends = m
		}
	}

	back := r.URL.RequestURI()
	t := ui.Table{
		ID: "entities", Caption: caption, BaseURL: a.adminPath + "/entities", CSRF: csrfToken(ctx),
		Columns: cols,
		SortKey: p.sortKey, SortDir: p.dir, Query: p.q, SearchLabel: l.T(msgEntitiesSearchLabel), PrimaryFilters: primary, PopoverFilters: popover, Chips: chips, ClearHref: p.hrefWithout(a.adminPath, "from", "to", "author", "term"),
		Hidden: hidden, Segmented: status, ListBar: true, Live: true, Target: "entities-results", ChipsOutside: true,
		OOB: oob,
		Bulk: []ui.BulkAction{
			{Label: l.T(msgEntitiesPublish), Action: a.adminPath + "/entities/bulk", Value: "publish"},
			{Label: l.T(msgEntitiesMoveToDraft), Action: a.adminPath + "/entities/bulk", Value: "draft"},
			{Label: l.T(msgEntitiesArchive), Action: a.adminPath + "/entities/bulk", Value: "archive"},
			{Label: l.T(msgCommonDelete), Action: a.adminPath + "/entities/bulk", Value: "delete", Danger: true, Confirm: l.T(msgEntitiesBulkDeleteConfirm), ConfirmT: scriptForms(l, msgEntitiesBulkDeleteConfirm)},
		},
		BulkURL: a.adminPath + "/entities/bulk",
		Page:    ui.Pagination{Page: res.Page, PerPage: entitiesPerPage, Total: res.Total, BaseURL: a.adminPath + "/entities", Query: p.query()},
		Empty:   ui.Empty{Icon: "file-text", Title: l.T(msgEntitiesEmptyTitle), Body: l.T(msgEntitiesEmptyBody), Actions: []ui.Button{{Label: l.T(msgEntitiesCreateEntity), Variant: "primary", Href: a.adminPath + "/entities/new"}}},
	}
	t.Bulk = append(t.Bulk[:3:3], append(a.bulkCopyActions(r), t.Bulk[3:]...)...)
	if !a.can(ctx, authz.ActionEntityPublish) {
		t.Bulk = t.Bulk[1:] // "Publish" is the first item
	}

	listed := make([]uuid.UUID, 0, len(res.Items))
	for _, e := range res.Items {
		listed = append(listed, e.ID)
	}
	uses := a.entryRefCounts(ctx, listed) // one query for the page

	for _, e := range res.Items {
		sc := byID[e.SchemaID]
		typeName := l.T(msgEntitiesUnknownTypeName)
		if sc != nil {
			typeName = sc.Name
		}
		authorName := "-"
		switch {
		case e.BylinePersonID != nil && authors[*e.BylinePersonID] != "":
			authorName = authors[*e.BylinePersonID]
		case e.BylineOrg:
			authorName = l.T(msgEntitiesAuthorOrg)
		}
		id := e.ID.String()
		visual := usesVisualEditor(sc, e)
		edit := a.entityEditHref(visual, id)
		canDup := c.Duplicator != nil && entity.CanDuplicate(sc)
		var path string
		if c.PublicPath != nil {
			e.Schema = sc
			path = c.PublicPath(ctx, e)
		}
		cells := []ui.Cell{{Text: e.Name, Link: edit, Sub: path}}
		if resolved == nil {
			cells = append(cells, ui.Cell{Text: typeName})
		}
		if len(children) > 0 {
			cell := ui.Cell{Text: "-"}
			if n := children[e.ID]; n > 0 {
				cell = ui.Cell{Text: strconv.Itoa(n), Link: a.adminPath + "/entities?under=" + id}
			}
			cells = append(cells, cell)
		}
		if e.Status == entity.StatusPublished {
			text := l.T(msgEntitiesStatusPublished)
			if u, ok := ends[e.ID]; ok {
				text = unpublishCell(l, u, loc)
			}
			cells = append(cells, ui.Cell{Text: text, Dot: true})
		} else {
			cells = append(cells, ui.Cell{Badge: statusBadge(l, e.Status)})
		}
		if hasAuthor {
			cells = append(cells, ui.Cell{Text: authorName})
		}
		cells = append(cells, ui.Cell{Text: fmtDate(e.UpdatedAt.In(loc)), Nowrap: true})
		row := ui.Row{ID: id, Label: e.Name, Cells: cells, Actions: []ui.Action{{Label: l.T(msgCommonEdit), Href: edit}}}
		if visual {
			row.Actions = append(row.Actions, ui.Action{Label: l.T(msgEntitiesRowSettings), Href: a.adminPath + "/entities/" + id})
		}
		if e.Status == entity.StatusPublished && path != "" {
			row.Actions = append(row.Actions, ui.Action{Label: l.T(msgEntitiesViewOnSite), Href: path})
		}
		if canDup {
			row.Actions = append(row.Actions, ui.Action{Label: l.T(msgEntitiesDuplicate), Post: a.adminPath + "/entities/" + id + "/duplicate", Fields: map[string]string{"back": back}})
		}
		if e.Status == entity.StatusPublished {
			if a.canEntity(ctx, authz.ActionEntityUnpublish, e) {
				unpublish := ui.Action{Label: l.T(msgEntitiesUnpublish), Post: a.adminPath + "/entities/" + id + "/status", Fields: map[string]string{"status": "draft", "back": back}}
				if n := uses[e.ID]; n > 0 {
					// Without script the link opens the Details form, where Status can be changed.
					unpublish.Href = a.adminPath + "/entities/" + id
					unpublish.ConfirmLabel = l.T(msgEntitiesUnpublish)
					unpublish.Confirm = a.usedInList(ctx, l, e.ID, e.Name, n) + " " + l.T(msgEntitiesUnpublishRemoves)
				}
				row.Actions = append(row.Actions, unpublish)
			}
		} else if e.Status != entity.StatusScheduled && a.canEntity(ctx, authz.ActionEntityPublish, e) {
			row.Actions = append(row.Actions, ui.Action{Label: l.T(msgEntitiesPublish), Post: a.adminPath + "/entities/" + id + "/status", Fields: map[string]string{"status": "published", "back": back}})
		}
		deleteConfirm := l.T(msgEntitiesDeleteNamedConfirm, i18n.A("name", e.Name))
		if n := uses[e.ID]; n > 0 {
			deleteConfirm = usedIn(l, e.Name, n) + " " + deleteConfirm
		}
		row.Actions = append(row.Actions, ui.Action{Label: l.T(msgCommonDelete), Href: a.adminPath + "/entities/" + id + "/delete?back=" + url.QueryEscape(back), Post: a.adminPath + "/entities/" + id + "/delete", Danger: true,
			ConfirmLabel: l.T(msgEntitiesDeleteEntity), Confirm: deleteConfirm})
		t.Rows = append(t.Rows, row)
	}
	marks := a.branchMarks(ctx, changeset.KindEntity)
	if resolved != nil && res.Page == 1 && p.q == "" && hasNewMark(marks) {
		t.Rows = append(a.branchNewRows(r, p.status, resolved.Slug, len(children) > 0, hasAuthor), t.Rows...)
	}
	a.markTable(r, &t, marks)
	if resolved != nil {
		t.Empty.Actions = nil // the header's "New <type>" is the call to action; a generic one would create the wrong thing
	}
	a.renderEntities(w, r, p, t, res.Total, types, resolved)
}

func (a *Admin) entityEditHref(visual bool, id string) string {
	if visual {
		return a.adminPath + "/entities/" + id + "/edit"
	}
	return a.adminPath + "/entities/" + id
}

// newTypeAction is the "create one of this type" action: a draft POST for the
// types that have a visual editor (creating a draft is a write, never a link),
// else a link to the new-entity form.
func (a *Admin) newTypeAction(label, slug string, draft bool) ui.Action {
	act := ui.Action{Label: label, Href: a.adminPath + "/entities/new?type=" + url.QueryEscape(slug)}
	if draft {
		act.Href, act.Post, act.Fields = "", a.adminPath+"/entities/drafts", map[string]string{"type": slug}
	}
	return act
}

// renderEntities renders the list page: the unfiltered list (resolved nil) with
// the Create menu, or one type's list with a single "New <type>" button. Both
// carry the Entities subnav built from types.
func (a *Admin) renderEntities(w http.ResponseWriter, r *http.Request, p listParams, t ui.Table, total int, types []typeTab, resolved *entity.EntitySchema) {
	l := a.requestLocalizer(r)
	d := entitiesData{Table: t, Title: a.branchHeading(r, l.T(msgNavContent)), Description: l.T(msgEntitiesListDesc)}
	if total >= 0 {
		d.Status = l.Plural(msgEntitiesCountEntities, total)
	}
	owner := a.can(r.Context(), authz.ActionSchemaManage)
	active := ""
	if resolved != nil {
		active = resolved.Slug
		d.Title, d.Description = a.branchHeading(r, typePluralFor(resolved.Slug, resolved.Name)), ""
		if total >= 0 {
			// The noun is the type's own name or its derived plural (data, not pack text).
			d.Description = l.T(msgEntitiesCountTyped, i18n.N(total),
				i18n.A("noun", strings.ToLower(plural(total, resolved.Name, typePluralFor(resolved.Slug, resolved.Name)))))
		}
		act := a.newTypeAction(l.T(msgEntitiesNewNamed, i18n.A("type", strings.ToLower(resolved.Name))), resolved.Slug, draftType(resolved))
		act.Icon = "plus"
		if a.can(r.Context(), authz.ActionEntityCreate) {
			d.Primary = &act
		}
		if !entity.IsReuseSchema(resolved) {
			d.Actions = []ui.Button{{Label: l.T(msgEntitiesReorder), Href: a.adminPath + "/entities/order?type=" + url.QueryEscape(resolved.Slug), Icon: "arrow-up"}}
			if a.can(r.Context(), authz.ActionEntityExport) {
				d.Actions = append(d.Actions, ui.Button{Label: l.T(msgEntitiesExportCSV), Href: a.adminPath + "/entities/export?type=" + url.QueryEscape(resolved.Slug), Icon: "copy"})
			}
		}
	} else {
		create := ui.ButtonMenu{ID: "create-menu", Label: l.T(msgEntitiesCreate), Icon: "plus"}
		for _, ty := range types {
			item := a.newTypeAction(ty.Name, ty.Slug, ty.Draft)
			item.Icon = "file-text"
			create.Items = append(create.Items, item)
		}
		if len(create.Items) == 0 {
			create.Items = []ui.Action{{Label: l.T(msgEntitiesChooseType), Href: a.adminPath + "/entities/new"}}
		}
		if a.can(r.Context(), authz.ActionEntityCreate) {
			d.Menu = &create
		}
	}
	d.Results = d.Table
	d.Results.ViewTabs = p.viewTabs(l, a.adminPath) // the Columns toggle sits in the table header
	d.Results.SearchLabel, d.Results.PrimaryFilters, d.Results.PopoverFilters, d.Results.Segmented = "", nil, nil, nil
	v := a.NewView(w, r, d.Title)
	v.entityNav, v.entityManage = entitiesNavIn(l, a.adminPath, types, active), owner
	v.Data = d
	a.Render(w, r, http.StatusOK, "entities/list", v)
}

// childCounts is the direct child count of each listed entity (absent = none).
// A failed count drops the Children column.
func (a *Admin) childCounts(ctx context.Context, items []*entity.Entity) map[uuid.UUID]int {
	ids := make([]uuid.UUID, 0, len(items))
	for _, e := range items {
		ids = append(ids, e.ID)
	}
	n, err := a.deps.Content.Entities.CountEntityChildren(ctx, ids)
	if err != nil {
		a.logger().Error("count child entities failed", "err", err)
		return nil
	}
	return n
}

// parentFilterOptions lists the entities that have children (the biggest
// maxParentOptions), labelled by their public path, else their name. Choosing one
// keeps everything under it. A failed count shows no filter.
func (a *Admin) parentFilterOptions(ctx context.Context, l i18n.Localizer, byID map[uuid.UUID]*entity.EntitySchema, selected string) []ui.Option {
	c := a.deps.Content
	rows, err := c.Entities.CountEntitiesByParent(ctx, maxParentOptions)
	if err != nil {
		a.logger().Error("count entities per parent failed", "err", err)
		return nil
	}
	type opt struct{ label, id string }
	var opts []opt
	for _, r := range rows {
		e := r.Parent
		if e == nil {
			continue
		}
		label := e.Name
		if c.PublicPath != nil {
			e.Schema = byID[e.SchemaID]
			if pth := c.PublicPath(ctx, e); pth != "" && pth != "/" {
				label = pth
			}
		}
		opts = append(opts, opt{fmt.Sprintf("%s (%d)", label, r.Count), e.ID.String()})
	}
	// A parent reached through a Children link may be outside the biggest maxParentOptions: keep it selectable.
	if id, err := uuid.Parse(selected); err == nil && !slices.ContainsFunc(opts, func(o opt) bool { return o.id == selected }) {
		if e, err := c.Entities.GetEntity(ctx, id); err == nil && e != nil {
			label := e.Name
			if c.PublicPath != nil {
				e.Schema = byID[e.SchemaID]
				if pth := c.PublicPath(ctx, e); pth != "" && pth != "/" {
					label = pth
				}
			}
			opts = append(opts, opt{label, selected})
		}
	}
	slices.SortStableFunc(opts, func(x, y opt) int { return strings.Compare(x.label, y.label) })
	out := []ui.Option{{Value: "", Label: l.T(msgEntitiesAnyParent), Selected: selected == ""}}
	for _, o := range opts {
		out = append(out, ui.Option{Value: o.id, Label: o.label, Selected: selected == o.id})
	}
	return out
}

// typeTab is one entity type tab with its entity count.
type typeTab struct {
	Slug, Name string
	Count      int
	Draft      bool // New creates a draft and opens the visual editor
}

// entityCounts are the list's tab and select counts, from one grouped query.
type entityCounts struct {
	types    []typeTab      // every type, for the tabs and the Create menu
	byStatus map[string]int // status counts, for the selected type (or all)
	all      int            // total for the selected type (or all)
}

// entityCounts runs one count query for the type tabs and the status select.
// A failed query shows zeros: the list itself still renders.
func (a *Admin) entityCounts(ctx context.Context, schemas []*entity.EntitySchema, selected *uuid.UUID) entityCounts {
	out := entityCounts{byStatus: map[string]int{}}
	perType := map[uuid.UUID]int{}
	hidden := map[uuid.UUID]bool{}
	for _, id := range reuseSchemaIDs(schemas) {
		hidden[id] = true
	}
	if rows, err := a.deps.Content.Entities.CountEntitiesBySchemaStatus(ctx); err == nil {
		for _, r := range rows {
			if hidden[r.SchemaID] {
				continue
			}
			perType[r.SchemaID] += r.Count
			if selected == nil || *selected == r.SchemaID {
				out.byStatus[string(r.Status)] += r.Count
				out.all += r.Count
			}
		}
	} else {
		a.logger().Error("count entities failed", "err", err)
	}
	for _, sc := range schemas {
		if hidden[sc.ID] {
			continue
		}
		out.types = append(out.types, typeTab{Slug: sc.Slug, Name: sc.Name, Count: perType[sc.ID], Draft: draftType(sc)})
	}
	return out
}

// Admin text of the bulk actions: confirm pages and result flashes.
var (
	msgEntitiesBulkNone         = i18n.AM("admin.entities.bulk_none", "Select at least one entity first.")
	msgEntitiesBulkMax          = i18n.AM("admin.entities.bulk_max", "Select at most 100 entities at a time.")
	msgEntitiesBulkChoose       = i18n.AM("admin.entities.bulk_choose", "Choose an action for the selected entities.")
	msgEntitiesBulkDeleteTitle  = i18n.AP("admin.entities.bulk_delete_title", "Delete {n} entities?", "one", "Delete {n} entity?")
	msgEntitiesBulkDeleteMsg    = i18n.AP("admin.entities.bulk_delete_msg", "{n} entities and their version history will be deleted. This cannot be undone.", "one", "{n} entity and its version history will be deleted. This cannot be undone.")
	msgEntitiesBulkDeleteLabel  = i18n.AP("admin.entities.bulk_delete_label", "Delete {n} entities", "one", "Delete {n} entity")
	msgEntitiesBulkDraftTitle   = i18n.AP("admin.entities.bulk_draft_title", "Move to draft {n} entities?", "one", "Move to draft {n} entity?")
	msgEntitiesBulkArchiveTitle = i18n.AP("admin.entities.bulk_archive_title", "Archive {n} entities?", "one", "Archive {n} entity?")
	msgEntitiesBulkRemoves      = i18n.AM("admin.entities.bulk_removes", "This removes them from those pages.")
	msgEntitiesBulkDonePublish  = i18n.AP("admin.entities.bulk_done_publish", "{n} entities published.", "one", "{n} entity published.")
	msgEntitiesBulkDoneDraft    = i18n.AP("admin.entities.bulk_done_draft", "{n} entities moved to draft.", "one", "{n} entity moved to draft.")
	msgEntitiesBulkDoneArchive  = i18n.AP("admin.entities.bulk_done_archive", "{n} entities archived.", "one", "{n} entity archived.")
	msgEntitiesBulkDoneDelete   = i18n.AP("admin.entities.bulk_done_delete", "{n} entities deleted.", "one", "{n} entity deleted.")
	msgEntitiesBulkSent         = i18n.AP("admin.entities.bulk_sent", "{n} entries were sent for review.", "one", "{n} entry was sent for review.")
	msgEntitiesBulkSkipped      = i18n.AP("admin.entities.bulk_skipped", "{n} entries were skipped: you cannot change them.", "one", "{n} entry was skipped: you cannot change them.")
	msgEntitiesBulkFailed       = i18n.AP("admin.entities.bulk_failed", "{n} could not be changed: {reason}", "one", "{n} could not be changed: {reason}")
	msgEntitiesGeneratedSlug    = i18n.AM("admin.entities.generated_slug", "Change the generated address (untitled-...) under Details before publishing.")
)

// handleEntitiesBulk applies one action to the checked entities.
func (a *Admin) handleEntitiesBulk(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	_ = r.ParseForm()
	back := backTo(r, a.adminPath+"/entities", a.adminPath+"/entities")
	ids := r.PostForm["id"]
	if len(ids) == 0 {
		a.flashT(w, r, "error", msgEntitiesBulkNone)
		Redirect(w, r, back)
		return
	}
	if len(ids) > 100 {
		a.flashT(w, r, "error", msgEntitiesBulkMax)
		Redirect(w, r, back)
		return
	}
	action := r.PostFormValue("action")
	statuses := map[string]entity.EntityStatus{"publish": entity.StatusPublished, "draft": entity.StatusDraft, "archive": entity.StatusArchived}
	if action == "delete" && r.PostFormValue("confirmed") != "1" {
		hidden := []hiddenField{{"action", "delete"}, {"confirmed", "1"}, {"back", back}}
		for _, id := range ids {
			hidden = append(hidden, hiddenField{"id", id})
		}
		msg := l.Plural(msgEntitiesBulkDeleteMsg, len(ids))
		if line := bulkUsageLine(l, a.entryRefCounts(r.Context(), parseUUIDs(ids))); line != "" {
			msg = line + " " + msg
		}
		a.renderConfirm(w, r, confirmData{
			Title: l.Plural(msgEntitiesBulkDeleteTitle, len(ids)), Message: msg,
			Post: a.adminPath + "/entities/bulk", Label: l.Plural(msgEntitiesBulkDeleteLabel, len(ids)), Back: back, Danger: true, Hidden: hidden,
		})
		return
	}
	if (action == "draft" || action == "archive") && r.PostFormValue("confirmed") != "1" {
		if line := bulkUsageLine(l, a.entryRefCounts(r.Context(), parseUUIDs(ids))); line != "" {
			hidden := []hiddenField{{"action", action}, {"confirmed", "1"}, {"back", back}}
			for _, id := range ids {
				hidden = append(hidden, hiddenField{"id", id})
			}
			label, title := msgEntitiesMoveToDraft, msgEntitiesBulkDraftTitle
			if action == "archive" {
				label, title = msgEntitiesArchive, msgEntitiesBulkArchiveTitle
			}
			a.renderConfirm(w, r, confirmData{
				Title: l.Plural(title, len(ids)), Message: line + " " + l.T(msgEntitiesBulkRemoves),
				Post: a.adminPath + "/entities/bulk", Label: l.T(label), Back: back, Hidden: hidden,
			})
			return
		}
	}
	if action == bulkCopyAction {
		action = bulkCopyPrefix + strings.TrimSpace(r.PostFormValue(bulkCopyLocale))
	}
	if strings.HasPrefix(action, bulkCopyPrefix) {
		a.bulkCopy(w, r, action, ids, back)
		return
	}
	st, isStatus := statuses[action]
	if !isStatus && action != "delete" {
		a.flashT(w, r, "error", msgEntitiesBulkChoose)
		Redirect(w, r, back)
		return
	}
	done, failed, skipped, sent := 0, 0, 0, 0
	var firstErr string
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			failed++
			continue
		}
		if isStatus {
			if err = a.refuseGeneratedSlug(r, id, st); err == nil {
				_, err = c.Entities.UpdateEntityStatus(a.entityAuditCtx(r, map[string]any{"bulk": true}), id, actorID(r), st)
			}
		} else {
			err = c.Entities.DeleteEntity(a.entityAuditCtx(r, a.entityDeleteDetail(r, id, map[string]any{"bulk": true})), id)
		}
		if errors.Is(err, entity.ErrNotAllowed) {
			skipped++
			continue
		}
		if errors.Is(err, entity.ErrSentForReview) {
			sent++
			continue
		}
		if err != nil {
			failed++
			if firstErr == "" {
				firstErr = entityErrorText(l, err)
				if errors.Is(err, errGeneratedSlug) {
					firstErr = l.T(msgEntitiesGeneratedSlug)
				}
			}
			continue
		}
		done++
	}
	msg := ""
	if done > 0 || sent == 0 {
		msg = bulkDoneMsg(l, action, done)
	}
	if sent > 0 {
		msg = strings.TrimSpace(msg + " " + l.Plural(msgEntitiesBulkSent, sent))
	}
	if skipped > 0 {
		msg += " " + l.Plural(msgEntitiesBulkSkipped, skipped)
	}
	if failed > 0 {
		msg += " " + l.Plural(msgEntitiesBulkFailed, failed, i18n.A("reason", firstErr))
		a.SetFlash(w, r, "error", msg)
	} else if skipped > 0 && done == 0 && sent == 0 {
		a.SetFlash(w, r, "error", msg)
	} else {
		a.SetFlash(w, r, "success", msg)
	}
	Redirect(w, r, back)
}

// bulkDoneMsg is the result sentence of a bulk action that changed n entities.
func bulkDoneMsg(l i18n.Localizer, action string, n int) string {
	id := msgEntitiesBulkDoneDelete
	switch action {
	case "publish":
		id = msgEntitiesBulkDonePublish
	case "draft":
		id = msgEntitiesBulkDoneDraft
	case "archive":
		id = msgEntitiesBulkDoneArchive
	}
	return l.Plural(id, n)
}

// Reason clauses: they follow "...: " in another sentence, so they are lower
// case in English and end with a full stop (the first one stands alone).
var (
	msgEntitiesReasonReviewPending     = i18n.AM("admin.entities.reason_review_pending", "Another change to this entry is waiting for review.")
	msgEntitiesReasonReviewUnsupported = i18n.AM("admin.entities.reason_review_unsupported", "this change cannot be sent for review.")
	msgEntitiesReasonReviewHold        = i18n.AM("admin.entities.reason_review_hold", "the review policy refused the change.")
	msgEntitiesReasonHasChildren       = i18n.AM("admin.entities.reason_has_children", "it has child entities: move or delete them first.")
	msgEntitiesReasonGone              = i18n.AM("admin.entities.reason_gone", "it no longer exists.")
	msgEntitiesReasonSlugTaken         = i18n.AM("admin.entities.reason_slug_taken", "that slug is already used.")
	msgEntitiesReasonParentCycle       = i18n.AM("admin.entities.reason_parent_cycle", "the parent would make the entity its own ancestor.")
	msgEntitiesReasonParentDeep        = i18n.AM("admin.entities.reason_parent_deep", "nesting would be too deep.")
	msgEntitiesReasonParentGone        = i18n.AM("admin.entities.reason_parent_gone", "the parent no longer exists.")
	msgEntitiesReasonAuthorGone        = i18n.AM("admin.entities.reason_author_gone", "the author no longer exists.")
	msgEntitiesReasonSchedulePast      = i18n.AM("admin.entities.reason_schedule_past", "the scheduled time must be in the future.")
	msgEntitiesReasonUnknown           = i18n.AM("admin.entities.reason_unknown", "something went wrong.")
)

// entityErrorText turns a service error into a clause for "...: {reason}" in
// l's language: lower case (in English) with a closing full stop. sentence()
// makes a sentence of it. Plugin, doc and page-section errors pass their own
// text through.
func entityErrorText(l i18n.Localizer, err error) string {
	var na *entity.NotAllowedError
	switch {
	case errors.Is(err, entity.ErrSentForReview):
		return l.T(msgEntitiesReviewSent)
	case errors.Is(err, entity.ErrReviewPending):
		return l.T(msgEntitiesReasonReviewPending)
	case errors.Is(err, entity.ErrReviewUnsupported):
		return l.T(msgEntitiesReasonReviewUnsupported)
	case errors.Is(err, entity.ErrReviewHold):
		return l.T(msgEntitiesReasonReviewHold)
	case errors.As(err, &na):
		return fullStop(notAllowedText(l, na))
	case errors.Is(err, entity.ErrHasChildren):
		return l.T(msgEntitiesReasonHasChildren)
	case errors.Is(err, entity.ErrEntityNotFound):
		return l.T(msgEntitiesReasonGone)
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		return l.T(msgEntitiesReasonSlugTaken)
	case errors.Is(err, entity.ErrParentCycle):
		return l.T(msgEntitiesReasonParentCycle)
	case errors.Is(err, entity.ErrParentTooDeep):
		return l.T(msgEntitiesReasonParentDeep)
	case errors.Is(err, entity.ErrParentNotFound):
		return l.T(msgEntitiesReasonParentGone)
	case errors.Is(err, entity.ErrAuthorNotFound):
		return l.T(msgEntitiesReasonAuthorGone)
	case errors.Is(err, entity.ErrScheduleInPast):
		return l.T(msgEntitiesReasonSchedulePast)
	case errors.Is(err, entity.ErrRejectedByPlugin), errors.Is(err, entity.ErrInvalidDoc), errors.Is(err, entity.ErrPageSectionsRemoved):
		return sentence(err.Error())
	}
	return l.T(msgEntitiesReasonUnknown)
}

// Admin text of the row lifecycle: status change, duplicate and delete.
var (
	msgEntitiesInvalidStatus          = i18n.AM("admin.entities.invalid_status", "Invalid status")
	msgEntitiesInvalidStatusBody      = i18n.AM("admin.entities.invalid_status_body", "Choose published, draft or archived.")
	msgEntitiesStatusChangeFail       = i18n.AM("admin.entities.status_change_fail", "The status could not be changed.")
	msgEntitiesStatusChangedPublished = i18n.AM("admin.entities.status_changed_published", "Status changed to published.")
	msgEntitiesStatusChangedDraft     = i18n.AM("admin.entities.status_changed_draft", "Status changed to draft.")
	msgEntitiesStatusChangedArchived  = i18n.AM("admin.entities.status_changed_archived", "Status changed to archived.")
	msgEntitiesEntryLoadFail          = i18n.AM("admin.entities.entry_load_fail", "The entry could not be loaded.")
	msgEntitiesDupUnsupported         = i18n.AM("admin.entities.dup_unsupported", "This kind of entry cannot be duplicated.")
	msgEntitiesDupNoName              = i18n.AM("admin.entities.dup_no_name", "A copy could not be named: every copy address is already used. Rename or delete an older copy.")
	msgEntitiesDupFailReason          = i18n.AM("admin.entities.dup_fail_reason", "The copy could not be created: {reason}")
	msgEntitiesDupFail                = i18n.AM("admin.entities.dup_fail", "The copy could not be created.")
	msgEntitiesCopied                 = i18n.AM("admin.entities.copied", "Copied. This is a draft copy of “{name}”.")
	msgEntitiesDeleteTitleNamed       = i18n.AM("admin.entities.delete_title_named", "Delete “{name}”?")
	msgEntitiesDeleteConfirmEntity    = i18n.AM("admin.entities.delete_confirm_entity", "The entity and its version history will be deleted. This cannot be undone.")
	msgEntitiesHasChildren            = i18n.AM("admin.entities.has_children", "That entity has child entities: move or delete them first.")
	msgEntitiesDeleteFail             = i18n.AM("admin.entities.delete_fail", "The entity could not be deleted.")
	msgEntitiesDeleted                = i18n.AM("admin.entities.deleted", "Entity deleted.")
)

// handleEntityStatus is the one-click status change of a list row.
func (a *Admin) handleEntityStatus(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.entityNotFound(w, r)
		return
	}
	st, err := entity.ParseStatus(r.PostFormValue("status"))
	if err != nil || st == entity.StatusScheduled {
		a.errorT(w, r, http.StatusBadRequest, msgEntitiesInvalidStatus, msgEntitiesInvalidStatusBody)
		return
	}
	back := backTo(r, a.adminPath+"/entities", a.adminPath+"/entities/"+id.String())
	if err := a.refuseGeneratedSlug(r, id, st); err != nil {
		if errors.Is(err, errGeneratedSlug) {
			a.flashT(w, r, "error", msgEntitiesGeneratedSlug)
		} else {
			a.SetFlash(w, r, "error", err.Error())
		}
		Redirect(w, r, back)
		return
	}
	_, err = c.Entities.UpdateEntityStatus(a.entityAuditCtx(r, nil), id, actorID(r), st)
	if errors.Is(err, entity.ErrSentForReview) {
		a.flashT(w, r, "success", msgEntitiesReviewSent)
		Redirect(w, r, back)
		return
	}
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.entityNotFound(w, r)
			return
		}
		if isReviewRefusal(err) {
			a.SetFlash(w, r, "error", sentence(entityErrorText(a.requestLocalizer(r), err)))
			Redirect(w, r, back)
			return
		}
		a.serverErrorT(w, r, msgEntitiesStatusChangeFail, err)
		return
	}
	switch st {
	case entity.StatusPublished:
		a.flashT(w, r, "success", msgEntitiesStatusChangedPublished)
	case entity.StatusDraft:
		a.flashT(w, r, "success", msgEntitiesStatusChangedDraft)
	default:
		a.flashT(w, r, "success", msgEntitiesStatusChangedArchived)
	}
	Redirect(w, r, back)
}

// handleEntityDuplicate copies an entry into a new draft and opens the copy.
func (a *Admin) handleEntityDuplicate(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil || c.Duplicator == nil {
		a.entityNotFound(w, r)
		return
	}
	src, err := c.Entities.GetEntity(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.entityNotFound(w, r)
			return
		}
		a.serverErrorT(w, r, msgEntitiesEntryLoadFail, err)
		return
	}
	back := a.adminPath + "/entities/" + id.String()
	uid := uuid.Nil
	if p := actorID(r); p != nil {
		uid = *p
	}
	cp, err := c.Duplicator.Duplicate(r.Context(), uid, id)
	switch {
	case errors.Is(err, entity.ErrDuplicateUnsupported):
		a.flashT(w, r, "error", msgEntitiesDupUnsupported)
		Redirect(w, r, backTo(r, a.adminPath+"/entities", back))
		return
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		a.flashT(w, r, "error", msgEntitiesDupNoName)
		Redirect(w, r, backTo(r, a.adminPath+"/entities", back))
		return
	case errors.Is(err, entity.ErrValidationFailed), errors.Is(err, entity.ErrRejectedByPlugin), errors.Is(err, entity.ErrInvalidDoc):
		a.flashT(w, r, "error", msgEntitiesDupFailReason, i18n.A("reason", fullStop(err.Error())))
		Redirect(w, r, backTo(r, a.adminPath+"/entities", back))
		return
	case errors.Is(err, entity.ErrParentNotFound), errors.Is(err, entity.ErrParentTooDeep), errors.Is(err, entity.ErrAuthorNotFound):
		a.flashT(w, r, "error", msgEntitiesDupFailReason, i18n.A("reason", entityErrorText(a.requestLocalizer(r), err)))
		Redirect(w, r, backTo(r, a.adminPath+"/entities", back))
		return
	case err != nil:
		a.serverErrorT(w, r, msgEntitiesDupFail, err)
		return
	}
	a.auditEntity(r, auditEntityDuplicate, cp.ID, cp, map[string]any{"source": id.String(), "source_name": src.Name})
	a.invalidate(r.Context())
	a.flashT(w, r, "success", msgEntitiesCopied, i18n.A("name", src.Name))
	visual := false
	if full, err := c.Entities.GetEntity(r.Context(), cp.ID); err == nil {
		visual = usesVisualEditor(full.Schema, full)
	}
	Redirect(w, r, a.entityEditHref(visual, cp.ID.String()))
}

// entityBack is where a delete returns to: the entity list or, for a block
// deleted from the Blocks page, that page.
func (a *Admin) entityBack(r *http.Request, fallback string) string {
	if b := r.FormValue("back"); b == a.adminPath+blocksPath {
		return b
	}
	return backTo(r, a.adminPath+"/entities", fallback)
}

func (a *Admin) handleEntityDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.entityNotFound(w, r)
		return
	}
	e, err := c.Entities.GetEntity(r.Context(), id)
	if err != nil {
		a.entityNotFound(w, r)
		return
	}
	back := a.entityBack(r, a.adminPath+"/entities/"+id.String())
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgEntitiesDeleteTitleNamed, i18n.A("name", e.Name)), Message: withUsage(l, a.usagePanel(r, e, ""), l.T(msgEntitiesDeleteConfirmEntity)),
		Post: a.adminPath + "/entities/" + id.String() + "/delete", Label: l.T(msgEntitiesDeleteEntity), Back: back, Danger: true,
		Hidden: []hiddenField{{"back", back}},
	})
}

func (a *Admin) handleEntityDelete(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.entityNotFound(w, r)
		return
	}
	back := a.entityBack(r, a.adminPath+"/entities")
	if err := c.Entities.DeleteEntity(a.entityAuditCtx(r, a.entityDeleteDetail(r, id, nil)), id); err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.entityNotFound(w, r)
			return
		}
		if errors.Is(err, entity.ErrHasChildren) {
			a.flashT(w, r, "error", msgEntitiesHasChildren)
			Redirect(w, r, a.adminPath+"/entities/"+id.String())
			return
		}
		a.serverErrorT(w, r, msgEntitiesDeleteFail, err)
		return
	}
	a.flashT(w, r, "success", msgEntitiesDeleted)
	if strings.HasPrefix(back, a.adminPath+"/entities/"+id.String()) {
		back = a.adminPath + "/entities"
	}
	Redirect(w, r, back)
}

// termFilterOptions are the term filter's options, indented by depth.
func (a *Admin) termFilterOptions(ctx context.Context, l i18n.Localizer, selected string) []ui.Option {
	nodes, err := a.termNodes(ctx)
	if err != nil || len(nodes) == 0 {
		return nil
	}
	opts := []ui.Option{{Value: "", Label: l.T(msgEntitiesAllTerms), Selected: selected == ""}}
	for _, n := range nodes {
		opts = append(opts, ui.Option{Value: n.ID.String(), Label: n.Kind + ": " + strings.Repeat("— ", n.Depth) + n.Name, Selected: selected == n.ID.String()})
	}
	return opts
}

// errGeneratedSlug is why a draft with its generated address is not published.
//
//lint:ignore ST1005 shown to the editor verbatim as a sentence
var errGeneratedSlug = errors.New("Change the generated address (untitled-...) under Details before publishing.")

// generatedSlug reports whether slug is the placeholder a new draft is created with.
func generatedSlug(slug string) bool { return strings.HasPrefix(slug, "untitled-") }

// refuseGeneratedSlug stops a publish while the entity still has its generated
// address, so a placeholder never goes live. Any other status change passes.
func (a *Admin) refuseGeneratedSlug(r *http.Request, id uuid.UUID, st entity.EntityStatus) error {
	if st != entity.StatusPublished {
		return nil
	}
	if e, err := a.deps.Content.Entities.GetEntity(r.Context(), id); err == nil && generatedSlug(e.Slug) {
		return errGeneratedSlug
	}
	return nil
}

// parseUUIDs is the ids that parse; the rest are left out.
func parseUUIDs(raw []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}
