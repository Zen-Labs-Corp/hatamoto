package admin

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Layout rows of the compare screen: where a node is and what changed inside it.
var (
	msgVersionsLayoutNote   = i18n.AM("admin.versions.layout_note", "The layout of one version cannot be read as a layout diff.")
	msgVersionsRestoreNode  = i18n.AM("admin.versions.restore_node", "Restore this node from v{version}")
	msgVersionsWhereInTop   = i18n.AM("admin.versions.where_in_top", "in the top level, position {pos}")
	msgVersionsWhereIn      = i18n.AM("admin.versions.where_in", "in “{parent}”, position {pos}")
	msgVersionsWhereFromTop = i18n.AM("admin.versions.where_from_top", "from the top level, position {pos}")
	msgVersionsWhereFrom    = i18n.AM("admin.versions.where_from", "from “{parent}”, position {pos}")
	msgVersionsWhereToTop   = i18n.AM("admin.versions.where_to_top", "to the top level, position {pos}")
	msgVersionsWhereTo      = i18n.AM("admin.versions.where_to", "to “{parent}”, position {pos}")
	msgVersionsDetailType   = i18n.AM("admin.versions.detail_type", "Type: {from} → {to}")
	msgVersionsDetailSet    = i18n.AM("admin.versions.detail_set", "{name}: set to “{value}”")
	msgVersionsDetailClear  = i18n.AM("admin.versions.detail_cleared", "{name}: cleared (was “{value}”)")
	msgVersionsDetailChange = i18n.AM("admin.versions.detail_changed", "{name}: “{old}” → “{new}”")
	msgVersionsDetailStyle  = i18n.AM("admin.versions.detail_style", "style {key}")
	msgVersionsDetailData   = i18n.AM("admin.versions.detail_data", "data {key}")
)

// Node restore flow.
var (
	msgVersionsNodeChanged      = i18n.AM("admin.versions.node_changed", "This page changed since you opened the comparison")
	msgVersionsNodeChangedBody  = i18n.AM("admin.versions.node_changed_body", "Nothing was restored. Open the comparison again to see the current page.")
	msgVersionsNodePending      = i18n.AM("admin.versions.node_pending", "You have a change waiting")
	msgVersionsNodePendingBody  = i18n.AM("admin.versions.node_pending_body", "Nothing was restored. {reason}")
	msgVersionsNotRestorable    = i18n.AM("admin.versions.not_restorable", "That version cannot be restored from.")
	msgVersionsLoadOne          = i18n.AM("admin.versions.load_one_fail", "The version could not be loaded.")
	msgVersionsNodeNotFound     = i18n.AM("admin.versions.node_not_found", "Node not found")
	msgVersionsNoLayout         = i18n.AM("admin.versions.no_layout", "That version has no layout to restore from.")
	msgVersionsNodeNotIn        = i18n.AM("admin.versions.node_not_in", "That node is not in version {version}.")
	msgVersionsNodeCollide      = i18n.AM("admin.versions.node_collide", "That node cannot be restored: an id of the restored node is used by a different node ({id}). Nothing was changed.")
	msgVersionsNodeRestoreFail  = i18n.AM("admin.versions.node_restore_fail", "The node could not be restored.")
	msgVersionsNodeRestoreHead  = i18n.AM("admin.versions.node_restore_heading", "The node could not be restored")
	msgVersionsRestoredNode     = i18n.AM("admin.versions.restored_node", "Restored “{name}” from version {version}.")
	msgVersionsRestoredNodeMove = i18n.AM("admin.versions.restored_node_moved", "Restored “{name}” from version {version}. Its old parent is gone, so it was put at the end of the top level.")
)

// layoutView is the "Layout changes" card of the compare screen.
type layoutView struct {
	Diffed      bool // both sides parsed: page_doc/page_sections leave the field table
	Note        string
	Rows        []layoutRow
	More        int // changes beyond the listed ones
	BaseVersion int // the version the restore forms vouch for
}

// layoutRow is one changed node.
type layoutRow struct {
	Name, Op, OpLabel, BadgeKind string
	Where                        string
	Detail                       []string
	RestoreAction, RestoreLabel  string // "" when the row cannot be restored
}

// layoutView builds the node diff of two versions' attributes. It is nil for
// a comparison that is not between two builder layouts (the flat table stays
// as it was) and carries only a note when a layout cannot be read.
func (a *Admin) layoutView(r *http.Request, e *entity.Entity, la, ra jsontext.Value, from, to int) *layoutView {
	l := a.requestLocalizer(r)
	ld, ls := builderDoc(&entity.Entity{Attributes: la})
	rd, rs := builderDoc(&entity.Entity{Attributes: ra})
	if ls == docNone || rs == docNone || ls == docLegacy || rs == docLegacy {
		return nil
	}
	if ls == docBroken || rs == docBroken {
		return &layoutView{Note: l.T(msgVersionsLayoutNote)}
	}
	fromN, toN := resolveVersion(e, from), resolveVersion(e, to)
	canRestore := fromN < toN && fromN != e.Version && a.mayRestoreNodes(r, e)

	diff := builder.DiffDocs(ld, rd)
	v := &layoutView{Diffed: true, More: diff.Truncated, BaseVersion: e.Version}
	for _, c := range diff.Changes {
		row := layoutRow{Name: c.Label, Op: c.Op, OpLabel: l.T(opID(c.Op)), BadgeKind: opBadge(c.Op)}
		if c.Hint != "" {
			row.Name += " “" + c.Hint + "”"
		} else {
			row.Name += " (" + c.ID + ")"
		}
		switch c.Op {
		case builder.DiffAdded, builder.DiffRemoved:
			if c.Subtree > 0 {
				plural := msgVersionsOpAddedNodes
				if c.Op == builder.DiffRemoved {
					plural = msgVersionsOpRemovedNodes
				}
				row.OpLabel = l.Plural(plural, c.Subtree+1)
			}
			row.Where = whereText(l, c)
		case builder.DiffMoved:
			row.Where = whereText(l, c)
		}
		row.Detail = fieldDetails(l, c)
		if canRestore && c.Op != builder.DiffAdded {
			row.RestoreAction = a.adminPath + fmt.Sprintf("/entities/%s/versions/%d/nodes/%s/restore", e.ID, fromN, url.PathEscape(c.ID))
			row.RestoreLabel = l.T(msgVersionsRestoreNode, i18n.A("version", strconv.Itoa(fromN)))
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// mayRestoreNodes reports whether the restore forms should be offered: the
// person can edit and the current page is one the builder owns.
func (a *Admin) mayRestoreNodes(r *http.Request, e *entity.Entity) bool {
	if !a.can(r.Context(), authz.ActionEntityVersionRestore) {
		return false
	}
	sc := e.Schema
	if sc == nil {
		var err error
		if sc, err = a.deps.Content.Entities.GetSchema(r.Context(), e.SchemaID); err != nil {
			return false
		}
	}
	_, state := builderDoc(e)
	return pageEditorFor(sc, e) && state == docOK
}

// resolveVersion maps the compare screen's 0 ("current") to the version number.
func resolveVersion(e *entity.Entity, n int) int {
	if n == 0 {
		return e.Version
	}
	return n
}

// Change badge words, shared by the compare screen, the review change page and the Branch page.
var (
	msgVersionsOpAdded        = i18n.AM("admin.versions.op_added", "Added")
	msgVersionsOpRemoved      = i18n.AM("admin.versions.op_removed", "Removed")
	msgVersionsOpMoved        = i18n.AM("admin.versions.op_moved", "Moved")
	msgVersionsOpChanged      = i18n.AM("admin.versions.op_changed", "Changed")
	msgVersionsOpAddedNodes   = i18n.AP("admin.versions.op_added_nodes", "Added ({n} nodes)", "one", "Added ({n} node)")
	msgVersionsOpRemovedNodes = i18n.AP("admin.versions.op_removed_nodes", "Removed ({n} nodes)", "one", "Removed ({n} node)")
)

// opID is the catalog id of an op's badge word. The templates read it with a
// dynamic `tr $ .OpID`, the one non-literal id: the four words are declared
// above and TestOpIDCoversEveryOp proves each has English text.
func opID(op string) string {
	switch op {
	case builder.DiffAdded:
		return msgVersionsOpAdded
	case builder.DiffRemoved:
		return msgVersionsOpRemoved
	case builder.DiffMoved:
		return msgVersionsOpMoved
	}
	return msgVersionsOpChanged
}

func opBadge(op string) string {
	switch op {
	case builder.DiffAdded:
		return "success"
	case builder.DiffRemoved:
		return "danger"
	case builder.DiffMoved:
		return "info"
	}
	return "warning"
}

// whereText says where a node is: "in the top level, position 3". Added nodes
// are "in", removed ones "from" and moved ones "to" a place.
func whereText(l i18n.Localizer, c builder.NodeChange) string {
	top, parent := msgVersionsWhereToTop, msgVersionsWhereTo
	switch c.Op {
	case builder.DiffAdded:
		top, parent = msgVersionsWhereInTop, msgVersionsWhereIn
	case builder.DiffRemoved:
		top, parent = msgVersionsWhereFromTop, msgVersionsWhereFrom
	}
	pos := i18n.A("pos", strconv.Itoa(c.Index+1))
	if c.Parent == "" {
		return l.T(top, pos)
	}
	return l.T(parent, i18n.A("parent", c.Parent), pos)
}

// fieldDetails lists what changed inside a node as short sentences.
func fieldDetails(l i18n.Localizer, c builder.NodeChange) []string {
	var out []string
	if c.TypeFrom != "" {
		out = append(out, l.T(msgVersionsDetailType, i18n.A("from", c.TypeFrom), i18n.A("to", c.T)))
	}
	add := func(prefix string, fs []builder.FieldChange) {
		for _, f := range fs {
			name := f.Key
			switch prefix {
			case "style":
				name = l.T(msgVersionsDetailStyle, i18n.A("key", styleKeyTitle(f.Key)))
			case "data":
				name = l.T(msgVersionsDetailData, i18n.A("key", f.Key))
			}
			if f.BP != "" {
				bp := f.BP
				if prefix == "style" {
					bp = breakpointTitle(bp)
				}
				name = fmt.Sprintf("%s (%s)", name, bp)
			}
			var line string
			switch f.Kind {
			case builder.DiffAdded:
				line = l.T(msgVersionsDetailSet, i18n.A("name", name), i18n.A("value", f.New))
			case builder.DiffRemoved:
				line = l.T(msgVersionsDetailClear, i18n.A("name", name), i18n.A("value", f.Old))
			default:
				line = l.T(msgVersionsDetailChange, i18n.A("name", name), i18n.A("old", f.Old), i18n.A("new", f.New))
			}
			if f.Note != "" {
				line += " (" + f.Note + ")"
			}
			out = append(out, line)
		}
	}
	add("", c.Props)
	add("style", c.Styles)
	add("data", c.Binds)
	return out
}

// dropPrefixes removes the field rows whose path is one of names or below it.
func dropPrefixes(rows []diffRow, names ...string) []diffRow {
	out := rows[:0:0]
rows:
	for _, r := range rows {
		for _, n := range names {
			if r.Path == n || strings.HasPrefix(r.Path, n+".") {
				continue rows
			}
		}
		out = append(out, r)
	}
	return out
}

// Why a node cannot be put back.
var (
	errNodeGone  = errors.New("that node is not in the version")
	errIDCollide = errors.New("an id of the restored node is used by a different node")
)

// collideError is errIDCollide with the id a different node already uses.
type collideError struct{ ID string }

func (e *collideError) Error() string { return fmt.Sprintf("%s (%s)", errIDCollide, e.ID) }
func (e *collideError) Unwrap() error { return errIDCollide }

// restoreNode puts node id of old into cur. A node cur still holds gets its
// own fields (kind, props, styles, bindings) back and keeps the children it
// has now; one that moved is also returned next to the siblings it had. A node
// that was removed goes back with its whole old subtree the same way. When the
// old parent is gone the node is put at the end of the top level and note says
// so. A subtree id that a different node of cur uses is errIDCollide and cur is
// left as it was. note is English and only signals the move: the handler words
// the flash from a catalog id and never shows it.
func restoreNode(cur, old *builder.Doc, id string) (note string, err error) {
	src, oldParent := old.Find(id)
	if src == nil {
		return "", errNodeGone
	}
	oldSibs := siblings(old, oldParent)
	oldIndex := indexIn(oldSibs, id)
	parentID := ""
	if oldParent != nil {
		parentID = oldParent.ID
	}

	var node builder.Node
	if err := copyViaJSON(src, &node); err != nil {
		return "", err
	}
	// Work on a copy so a refusal leaves cur untouched.
	var work builder.Doc
	if err := copyViaJSON(cur, &work); err != nil {
		return "", err
	}

	existing, _ := work.Find(id)
	if existing != nil {
		// The node is still in the page: put back its own fields and keep the
		// children it has now (their changes are rows of their own).
		node.C = existing.C
		*existing = node
		moved := false
		for _, c := range builder.DiffDocs(old, cur).Changes {
			if c.ID == id && c.Op == builder.DiffMoved {
				moved = true
			}
		}
		if moved {
			removeNode(&work, id)
			note = placeNode(&work, &node, parentID, oldSibs, oldIndex)
		}
		*cur = work
		return note, nil
	}
	if used := usedID(&work, &node); used != "" {
		return "", &collideError{ID: used}
	}
	note = placeNode(&work, &node, parentID, oldSibs, oldIndex)
	*cur = work
	return note, nil
}

// placeNode inserts n under the node parentID (the top level for "") next to
// the siblings it had; a parent that is gone sends it to the end of the top
// level and the returned note says so.
func placeNode(work *builder.Doc, n *builder.Node, parentID string, oldSibs []*builder.Node, oldIndex int) (note string) {
	parent, _ := work.Find(parentID)
	if parentID != "" && parent == nil {
		insertAt(work, nil, len(work.Nodes), n)
		return "Its old parent is gone, so it was put at the end of the top level."
	}
	insertAt(work, parent, placeIndex(siblings(work, parent), oldSibs, oldIndex), n)
	return ""
}

func copyViaJSON(from, to any) error {
	raw, err := jsonx.Marshal(from)
	if err != nil {
		return err
	}
	return jsonx.Unmarshal(raw, to, jsonx.Stored)
}

// placeIndex is where in list a node goes that had position oldIndex among
// oldSibs: right after the nearest earlier sibling list still has, else right
// before the nearest later one, else its old index.
func placeIndex(list, oldSibs []*builder.Node, oldIndex int) int {
	for i := oldIndex - 1; i >= 0; i-- {
		if at := indexIn(list, oldSibs[i].ID); at < len(list) {
			return at + 1
		}
	}
	for i := oldIndex + 1; i < len(oldSibs); i++ {
		if at := indexIn(list, oldSibs[i].ID); at < len(list) {
			return at
		}
	}
	return oldIndex
}

func siblings(d *builder.Doc, parent *builder.Node) []*builder.Node {
	if parent == nil {
		return d.Nodes
	}
	return parent.C
}

func indexIn(ns []*builder.Node, id string) int {
	for i, n := range ns {
		if n.ID == id {
			return i
		}
	}
	return len(ns)
}

// removeNode takes the node with id out of d.
func removeNode(d *builder.Doc, id string) {
	var strip func(ns []*builder.Node) []*builder.Node
	strip = func(ns []*builder.Node) []*builder.Node {
		out := ns[:0:0]
		for _, n := range ns {
			if n.ID == id {
				continue
			}
			n.C = strip(n.C)
			out = append(out, n)
		}
		return out
	}
	d.Nodes = strip(d.Nodes)
}

// insertAt puts n into parent's children (the top level for nil) at index i,
// clamped to the end.
func insertAt(d *builder.Doc, parent *builder.Node, i int, n *builder.Node) {
	list := &d.Nodes
	if parent != nil {
		list = &parent.C
	}
	i = min(max(i, 0), len(*list))
	*list = append(*list, nil)
	copy((*list)[i+1:], (*list)[i:])
	(*list)[i] = n
}

func walkIDs(n *builder.Node, fn func(id string) bool) bool {
	if !fn(n.ID) {
		return false
	}
	for _, c := range n.C {
		if !walkIDs(c, fn) {
			return false
		}
	}
	return true
}

// usedID returns the first id of node's subtree that d already holds ("" none).
func usedID(d *builder.Doc, n *builder.Node) string {
	hit := ""
	walkIDs(n, func(id string) bool {
		if f, _ := d.Find(id); f != nil {
			hit = id
			return false
		}
		return true
	})
	return hit
}

// handleVersionRestoreNode puts one node of an earlier version back into the
// current page. The form carries base_version, the version the comparison was
// opened at; nothing is written when the page moved on since.
func (a *Admin) handleVersionRestoreNode(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	id := e.ID.String()
	versions := a.adminPath + "/entities/" + id + "/versions"
	if base, _ := strconv.Atoi(r.FormValue("base_version")); base != e.Version {
		a.errorBackT(w, r, http.StatusConflict, msgVersionsNodeChanged, msgVersionsNodeChangedBody, versions, msgVersionsBack)
		return
	}
	if a.ownPendingBlocks(r.Context(), e) {
		a.errorBackT(w, r, http.StatusConflict, msgVersionsNodePending, msgVersionsNodePendingBody, versions, msgVersionsBack, i18n.A("reason", l.T(msgEntitiesReviewOwnPending)))
		return
	}
	n, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || n < 1 || n >= e.Version {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsNotRestorable, versions, msgVersionsBack)
		return
	}
	v, err := a.deps.Content.Entities.GetVersion(r.Context(), e.ID, n)
	if err != nil {
		if errors.Is(err, entity.ErrVersionNotFound) {
			a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsGone, versions, msgVersionsBack)
			return
		}
		a.serverErrorT(w, r, msgVersionsLoadOne, err)
		return
	}
	old, state := builderDoc(&entity.Entity{Attributes: v.Attributes})
	cur, curState := builderDoc(e)
	nodeID := r.PathValue("node")
	if state != docOK || curState != docOK || nodeID == "" {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNodeNotFound, msgVersionsNoLayout, versions, msgVersionsBack)
		return
	}
	src, _ := old.Find(nodeID)
	if src == nil {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNodeNotFound, msgVersionsNodeNotIn, versions, msgVersionsBack, i18n.A("version", strconv.Itoa(n)))
		return
	}
	name := nodeName(src)
	note, err := restoreNode(cur, old, nodeID)
	if err != nil {
		var collide *collideError
		if errors.As(err, &collide) {
			a.flashT(w, r, "error", msgVersionsNodeCollide, i18n.A("id", collide.ID))
			Redirect(w, r, versions)
			return
		}
		a.serverErrorT(w, r, msgVersionsNodeRestoreFail, err)
		return
	}
	raw, err := jsonx.Marshal(cur)
	if err != nil {
		a.serverErrorT(w, r, msgVersionsNodeRestoreFail, err)
		return
	}
	summary := fmt.Sprintf("Restored node “%s” from version %d", name, n)
	saved, err := a.saveBuilderDocAs(r.Context(), actorID(r), e, raw, opSave, nil, summary)
	if err != nil {
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		var p *saveProblem
		if errors.As(err, &p) {
			a.ErrorBack(w, r, p.Status, l.T(msgVersionsNodeRestoreHead), p.Msg, versions, l.T(msgVersionsBack))
			return
		}
		a.serverErrorT(w, r, msgVersionsNodeRestoreFail, err)
		return
	}
	if saved.Sent {
		a.flashT(w, r, "success", msgEntitiesReviewSentFlash)
		Redirect(w, r, a.adminPath+"/entities/"+id+"/edit")
		return
	}
	msgID := msgVersionsRestoredNode
	if note != "" { // the old parent is gone: the node went to the end of the top level
		msgID = msgVersionsRestoredNodeMove
	}
	a.flashT(w, r, "success", msgID, i18n.A("name", name), i18n.A("version", strconv.Itoa(n)))
	Redirect(w, r, a.adminPath+"/entities/"+id+"/edit")
}

// nodeName is how a node is called in messages: its text, else its id.
func nodeName(n *builder.Node) string {
	for _, k := range []string{"navlabel", "text", "title", "label", "alt", "name"} {
		if s, ok := n.P[k].(string); ok && strings.TrimSpace(s) != "" {
			r := []rune(strings.TrimSpace(s))
			if len(r) > 40 {
				return string(r[:40]) + "…"
			}
			return string(r)
		}
	}
	if s, ok := n.P["html"].(string); ok && (n.T == "heading" || n.T == "text") {
		if r := []rune(strings.TrimSpace(builder.InlineText(s))); len(r) > 0 {
			if len(r) > 40 {
				return string(r[:40]) + "…"
			}
			return string(r)
		}
	}
	return n.ID
}
