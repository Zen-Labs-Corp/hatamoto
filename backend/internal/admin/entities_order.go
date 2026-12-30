package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/urlpattern"
)

// Admin text of the Order page.
var (
	msgEntitiesOrderTitle       = i18n.AM("admin.entities.order_title", "Reorder {types}")
	msgEntitiesOrderDescFlat    = i18n.AM("admin.entities.order_desc_flat", "Use the buttons to move an entry up or down among its siblings.")
	msgEntitiesOrderDescNested  = i18n.AM("admin.entities.order_desc_nested", "Use the buttons to move an entry up, down, in under the one above or out to its parent's level.")
	msgEntitiesOrderDepthNote   = i18n.AP("admin.entities.order_depth_note", "Depth limit: {n} levels in the URL. Indent is disabled where it would pass the limit.", "one", "Depth limit: {n} levels in the URL. Indent is disabled where it would pass the limit.")
	msgEntitiesOrderRedirect    = i18n.AM("admin.entities.order_redirect_note", "Moving a published entry to another parent (Indent or Outdent) changes its URL; a redirect from the old address is added, as when an editor saves the change.")
	msgEntitiesBackToList       = i18n.AM("admin.entities.back_to_list", "Back to the list")
	msgEntitiesOrderCaption     = i18n.AM("admin.entities.order_caption", "Order of {types}")
	msgEntitiesOrderEmptyTitle  = i18n.AM("admin.entities.order_empty_title", "Nothing to order yet")
	msgEntitiesOrderEmptyBody   = i18n.AM("admin.entities.order_empty_body", "Create an entry first.")
	msgEntitiesOrderLoadFail    = i18n.AM("admin.entities.order_load_fail", "The entries could not be loaded.")
	msgEntitiesOrderDepthReason = i18n.AP("admin.entities.order_depth_reason", "Moving in would pass the depth limit of {n} levels in the URL.", "one", "Moving in would pass the depth limit of {n} levels in the URL.")
	msgEntitiesOrderMovedLevel  = i18n.AM("admin.entities.order_moved_level", "{name} moved to position {pos} of {total} at its new level.")
)

// entityTypeNotFound is the 404 of a page for an entity type that does not exist.
func (a *Admin) entityTypeNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
}

// orderData feeds entities/order.
type orderData struct {
	Title, Description string
	Type, Back, Action string
	Nested             bool
	Table              ui.Table
	Locale             string
	DepthNote          string
	RedirectNote       string
	Actions            []ui.Button
}

// orderLine is one row of the tree in display order.
type orderLine struct {
	ID, Name, Status string
	Depth            int
}

// orderTree loads the rows to order for a schema: the default language's
// (or the requested locale's) top level and nested rows in tree order.
func orderTree(rows []*entity.Entity) ([]orderNode, map[uuid.UUID]*entity.Entity, []orderLine, map[uuid.UUID]int) {
	by := map[uuid.UUID]*entity.Entity{}
	nodes := make([]orderNode, 0, len(rows))
	kids := map[uuid.UUID][]*entity.Entity{}
	var roots []*entity.Entity
	for _, e := range rows {
		by[e.ID] = e
	}
	for _, e := range rows {
		if e.ParentID != nil && by[*e.ParentID] != nil {
			kids[*e.ParentID] = append(kids[*e.ParentID], e)
		} else {
			roots = append(roots, e)
		}
	}
	depth := map[uuid.UUID]int{}
	var out []orderLine
	var walk func(e *entity.Entity, d int)
	walk = func(e *entity.Entity, d int) {
		if _, seen := depth[e.ID]; seen {
			return
		}
		depth[e.ID] = d
		var parent *uuid.UUID
		if d > 0 {
			parent = e.ParentID
		}
		nodes = append(nodes, orderNode{ID: e.ID, Parent: parent})
		out = append(out, orderLine{ID: e.ID.String(), Name: e.Name, Status: string(e.Status), Depth: d})
		for _, c := range kids[e.ID] {
			walk(c, d+1)
		}
	}
	for _, e := range roots {
		walk(e, 0)
	}
	return nodes, by, out, depth
}

func (a *Admin) orderLocale(r *http.Request, sc *entity.EntitySchema) string {
	if l := r.FormValue("locale"); l != "" {
		return l
	}
	if a.deps.Site != nil {
		if cfg, err := a.loadSite(r.Context()); err == nil && cfg.Language != "" {
			return cfg.Language
		}
	}
	return "en"
}

// schemaOf finds the orderable schema with this slug.
func (a *Admin) orderSchema(r *http.Request, slug string) *entity.EntitySchema {
	schemas, err := a.deps.Content.Entities.ListSchemas(r.Context())
	if err != nil {
		return nil
	}
	for _, s := range schemas {
		if s.Slug == slug && !entity.IsReuseSchema(s) {
			return s
		}
	}
	return nil
}

// Status words of the Order page cells; lower case, as the page has always
// shown them.
var (
	msgEntitiesOrderStatusDraft     = i18n.AM("admin.entities.order_status_draft", "draft")
	msgEntitiesOrderStatusPublished = i18n.AM("admin.entities.order_status_published", "published")
	msgEntitiesOrderStatusScheduled = i18n.AM("admin.entities.order_status_scheduled", "scheduled")
	msgEntitiesOrderStatusArchived  = i18n.AM("admin.entities.order_status_archived", "archived")
)

// orderStatusText is a stored status in l's language; an unknown one passes through.
func orderStatusText(l i18n.Localizer, s string) string {
	switch entity.EntityStatus(s) {
	case entity.StatusDraft:
		return l.T(msgEntitiesOrderStatusDraft)
	case entity.StatusPublished:
		return l.T(msgEntitiesOrderStatusPublished)
	case entity.StatusScheduled:
		return l.T(msgEntitiesOrderStatusScheduled)
	case entity.StatusArchived:
		return l.T(msgEntitiesOrderStatusArchived)
	}
	return s
}

func (a *Admin) handleEntityOrder(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	slug := r.URL.Query().Get("type")
	sc := a.orderSchema(r, slug)
	if sc == nil {
		a.entityTypeNotFound(w, r)
		return
	}
	locale := a.orderLocale(r, sc)
	rows, err := a.deps.Content.Entities.OrderRows(r.Context(), sc.ID, locale)
	if err != nil {
		a.serverErrorT(w, r, msgEntitiesOrderLoadFail, err)
		return
	}
	nested := schemaIsNested(sc)
	if !nested {
		for _, e := range rows {
			e.ParentID = nil
		}
	}
	nodes, _, list, depth := orderTree(rows)
	plural := typePluralFor(sc.Slug, sc.Name)
	d := orderData{
		Title: l.T(msgEntitiesOrderTitle, i18n.A("types", plural)), Type: sc.Slug, Nested: nested, Locale: locale,
		Back:   a.adminPath + "/entities?type=" + url.QueryEscape(sc.Slug),
		Action: a.adminPath + "/entities/",
	}
	d.Actions = []ui.Button{{Label: l.T(msgEntitiesBackToList), Href: d.Back}}
	d.Description = l.T(msgEntitiesOrderDescFlat)
	if nested {
		d.Description = l.T(msgEntitiesOrderDescNested)
		d.DepthNote = l.Plural(msgEntitiesOrderDepthNote, urlpattern.MaxPathDepth)
		d.RedirectNote = l.T(msgEntitiesOrderRedirect)
	}
	t := ui.Table{ID: "order", Caption: l.T(msgEntitiesOrderCaption, i18n.A("types", plural)), BaseURL: d.Back, CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgCommonName)}, {Key: "status", Label: l.T(msgEntitiesStatus)}},
		Empty:   ui.Empty{Icon: "file-text", Title: l.T(msgEntitiesOrderEmptyTitle), Body: l.T(msgEntitiesOrderEmptyBody)}}
	self := a.adminPath + "/entities/order?type=" + url.QueryEscape(sc.Slug)
	for i, row := range list {
		id := nodes[i].ID
		act := ui.Row{ID: row.ID, Label: row.Name, Handle: !nested, Cells: []ui.Cell{{Text: row.Name, Depth: min(row.Depth, 7)}, {Text: orderStatusText(l, row.Status)}}}
		for _, op := range moveOps {
			if !nested && (op.Op == "indent" || op.Op == "outdent") {
				continue
			}
			btn := moveButton(l, op, false, row.Name)
			btn.Post, btn.Fields = d.Action+row.ID+"/move", map[string]string{"op": op.Op, "back": self}
			if _, can := planMove(op.Op, nodes, id); !can {
				btn.Disabled = true
			} else if op.Op == "indent" && depth[id]+1+a.subtreeHeight(nodes, id) >= urlpattern.MaxPathDepth {
				btn.Disabled, btn.Reason = true, l.Plural(msgEntitiesOrderDepthReason, urlpattern.MaxPathDepth)
			} else {
				btn.Reason = ""
			}
			act.Actions = append(act.Actions, btn)
		}
		t.Rows = append(t.Rows, act)
	}
	d.Table = t
	v := a.NewView(w, r, d.Title)
	v.Data = d
	a.Render(w, r, http.StatusOK, "entities/order", v)
}

// subtreeHeight is how many levels hang below id in nodes (display order).
func (a *Admin) subtreeHeight(nodes []orderNode, id uuid.UUID) int {
	kids := map[uuid.UUID][]uuid.UUID{}
	for _, n := range nodes {
		if n.Parent != nil {
			kids[*n.Parent] = append(kids[*n.Parent], n.ID)
		}
	}
	var h func(x uuid.UUID, guard int) int
	h = func(x uuid.UUID, guard int) int {
		best := 0
		if guard > urlpattern.MaxPathDepth+1 {
			return 0
		}
		for _, c := range kids[x] {
			best = max(best, 1+h(c, guard+1))
		}
		return best
	}
	return h(id, 0)
}

func (a *Admin) handleEntityMove(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	l := a.requestLocalizer(r)
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.entityNotFound(w, r)
		return
	}
	e, err := c.Entities.GetEntity(r.Context(), id)
	if err != nil || e.Schema == nil {
		a.entityNotFound(w, r)
		return
	}
	fallback := a.adminPath + "/entities/order?type=" + url.QueryEscape(e.Schema.Slug)
	back := backTo(r, a.adminPath+"/entities", fallback)
	// The drag enhancement asks for a plain answer: it must not follow a redirect
	// that would hide whether the move worked.
	scripted := strings.Contains(r.Header.Get("Accept"), "application/json")
	fail := func(msg string) {
		if scripted {
			http.Error(w, msg, http.StatusUnprocessableEntity)
			return
		}
		a.SetFlash(w, r, "error", msg)
		Redirect(w, r, back)
	}
	var in entity.MoveInput
	if op := r.PostFormValue("op"); op != "" {
		rows, err := c.Entities.OrderRows(r.Context(), e.SchemaID, e.Locale)
		if err != nil {
			a.serverErrorT(w, r, msgEntitiesOrderLoadFail, err)
			return
		}
		if !schemaIsNested(e.Schema) {
			for _, x := range rows {
				x.ParentID = nil
			}
		}
		nodes, _, _, _ := orderTree(rows)
		plan, can := planMove(op, nodes, id)
		if !can {
			fail(l.T(msgOrderCannotMove, i18n.A("name", e.Name)))
			return
		}
		in = entity.MoveInput{ParentID: plan.Parent, ClearParent: plan.Clear, Position: plan.Position}
	} else {
		// The drag enhancement posts a position and optionally a parent.
		in.Position, _ = strconv.Atoi(r.PostFormValue("position"))
		if p := r.PostFormValue("parent"); p == "none" {
			in.ClearParent = true
		} else if pid, err := uuid.Parse(p); err == nil {
			in.ParentID = &pid
		}
	}
	res, err := c.Entities.MoveEntity(r.Context(), id, actorID(r), in)
	if err != nil {
		fail(l.T(msgOrderNotMoved, i18n.A("name", e.Name), i18n.A("reason", entityErrorText(l, err))))
		return
	}
	detail := map[string]any{"position": res.Position, "of": res.Total}
	if res.Entity.ParentID != nil {
		detail["parent"] = res.Entity.ParentID.String()
	}
	if res.Entity.TookOwnership {
		detail["took_ownership"] = true
	}
	a.auditEntity(r, auditEntityReorder, id, res.Entity, detail)
	a.invalidate(r.Context())
	if scripted {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	op := r.PostFormValue("op")
	moved := msgOrderMoved
	if op == "indent" || op == "outdent" {
		moved = msgEntitiesOrderMovedLevel
	}
	msg := l.T(moved, i18n.A("name", e.Name), i18n.A("pos", strconv.Itoa(res.Position)), i18n.A("total", strconv.Itoa(res.Total)))
	if res.Entity.TookOwnership {
		msg += " " + a.tookOverNote(r, id)
	}
	a.SetFlash(w, r, "success", msg)
	if op != "" {
		back = movedBack(back, op, id) // the page puts focus back on the moved row's button
	}
	Redirect(w, r, back)
}

// movedBack is back with the moved row as fragment and the pressed op as ?moved=, so the
// page can focus the same button again.
func movedBack(back, op string, id uuid.UUID) string {
	u, err := url.Parse(back)
	if err != nil {
		return back + "#row-" + id.String()
	}
	q := u.Query()
	q.Set("moved", op)
	u.RawQuery, u.Fragment = q.Encode(), "row-"+id.String()
	return u.String()
}

// termMoveAction is a visible Up/Down/Indent/Outdent button of the term table; it is
// shown disabled, with the reason, when the move does nothing.
func (a *Admin) termMoveAction(l i18n.Localizer, op, id, name, kind string, order []orderNode) ui.Action {
	var mo moveOp
	for _, m := range moveOps {
		if m.Op == op {
			mo = m
		}
	}
	act := moveButton(l, mo, true, name)
	act.Post = a.adminPath + "/settings/taxonomies/terms/" + id + "/move"
	act.Fields = map[string]string{"op": op, "back": a.adminPath + "/settings/taxonomies?kind=" + url.QueryEscape(kind)}
	if tid, err := uuid.Parse(id); err == nil {
		if _, can := planMove(op, order, tid); !can {
			act.Disabled = true
		} else {
			act.Reason = ""
		}
	} else {
		act.Reason = ""
	}
	return act
}
