package admin

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Reuse in the builder: blocks (entities of the block type, embedded by a ref
// node) and layout parts (entities of the theme_part type). Both open in the
// builder like a page and are saved explicitly; they are never published.

// reuseListMax bounds the block list the palette and the picker carry.
const reuseListMax = 100

// Editor roles: what the builder is editing.
const (
	rolePage  = entity.RolePage
	roleBlock = entity.RoleBlock
	rolePart  = entity.RolePart
)

// reuseRole is what the builder edits for a schema of the entity.
func reuseRole(sc *entity.EntitySchema) string { return entity.ReuseRole(sc) }

// reuseAvailable reports whether blocks can be used on this site: the block
// type exists and is the built-in one (a site type that took the slug turns
// the feature off).
func (a *Admin) reuseAvailable(r *http.Request) bool {
	sc := a.schemaBySlug(r, entity.BlockSchemaSlug)
	return sc != nil && sc.IsBuiltin
}

func (a *Admin) mountBuilderReuse(authed *httpx.Group) {
	w := authed.Group("", a.RequireCan(authz.ActionBuilderBlockManage))
	w.HandleFunc("GET /theme/blocks", a.handleBlocksPage)
	w.HandleFunc("POST /entities/{id}/builder/block", a.handleMakeBlock)
	w.HandleFunc("GET /builder/blocks", a.handleBlocksList)
	w.HandleFunc("GET /builder/blocks/{id}", a.handleBlockNodes)
	w.HandleFunc("POST /builder/blocks/{id}/detach", a.handleBlockDetach)
	w.HandleFunc("GET /builder/blocks/{id}/usage", a.handleBlockUsage)
	a.mountBuilderTemplates(w)
}

// partDraftAttrs is the first document of a new part: a single or archive part
// starts with its one Content slot.
func partDraftAttrs(slot string) jsontext.Value {
	nodes := `[]`
	if slot == builder.SlotSingle || slot == builder.SlotArchive {
		nodes = `[{"id":"slot0","t":"slot"}]`
	}
	b, _ := jsonx.Marshal(map[string]any{
		"slot":     slot,
		"page_doc": jsontext.Value(`{"v":2,"nodes":` + nodes + `}`),
	})
	return b
}

// entityDoc reads the page_doc of the entity id when it is of schema slug.
func (a *Admin) entityDoc(ctx context.Context, id, slug string) (*builder.Doc, bool) {
	return entity.LoadDoc(ctx, a.deps.Content.Entities, id, slug)
}

// entityRole is the editor role of e, from its schema (loaded when e has none).
func (a *Admin) entityRole(ctx context.Context, e *entity.Entity) string {
	return entity.EntityRole(ctx, a.deps.Content.Entities, e)
}

// makeProp turns one field of a node in the selection into a component prop.
type makeProp struct {
	Key   string `json:"key"`
	Type  string `json:"type"`
	Label string `json:"label"`
	Node  string `json:"node"`  // id of a node in the posted doc, inside the selection
	Field string `json:"field"` // prop of that node (text, href, src, ...), or "hidden" for a toggle
}

type makeBlockRequest struct {
	Name   string         `json:"name"`
	NodeID string         `json:"nodeId"`
	Doc    jsontext.Value `json:"doc"`
	Props  []makeProp     `json:"props"`
}

// propItem is one component prop as the editor reads it: the definition and
// the default, which is the master's literal.
type propItem struct {
	builder.PropDef
	Default any `json:"default"`
}

// propItems lists the definitions of d with their defaults; never nil.
func propItems(d *builder.Doc) []propItem {
	out := make([]propItem, 0, len(d.Props))
	defaults := builder.PropDefaults(d)
	for _, def := range d.Props {
		out = append(out, propItem{PropDef: def, Default: defaults[def.Key]})
	}
	return out
}

// Admin text of the builder's block replies.
var (
	msgBuilderBlocksUnavailable = i18n.AM("admin.builder.blocks_unavailable", "Blocks are not available on this site.")
	msgBuilderBlockNameInvalid  = i18n.AM("admin.builder.block_name_invalid", "Name the block, using at most 255 characters.")
	msgBuilderNotInPage         = i18n.AM("admin.builder.not_in_page", "That element is not in the page.")
	msgBuilderNotInSelection    = i18n.AM("admin.builder.not_in_selection", "That element is not in the selection.")
	msgBuilderBlockEmpty        = i18n.AM("admin.builder.block_empty", "There is nothing to put in a block yet.")
	msgBuilderBlockBuildFail    = i18n.AM("admin.builder.block_build_fail", "The block could not be built.")
	msgBuilderBlockPartSlot     = i18n.AM("admin.builder.block_part_slot", "A block cannot hold the Content slot of a layout part.")
	msgBuilderBlockCreateFail   = i18n.AM("admin.builder.block_create_fail", "The block could not be created.")
	msgBuilderBlockMissing      = i18n.AM("admin.builder.block_missing", "No such block.")
	msgBuilderBlockUnreadable   = i18n.AM("admin.builder.block_unreadable", "This block has no readable content.")
	msgBuilderUsageLoadFail     = i18n.AM("admin.builder.usage_load_fail", "The usage list could not be loaded.")
)

// bindMakeProps declares the props of req on work (a copy the caller owns, with
// the posted ids) and writes their prop.<key> bindings. It returns the
// definitions, or the id of the message for the first prop that does not fit.
func bindMakeProps(work []*builder.Node, props []makeProp) ([]builder.PropDef, string) {
	probe := &builder.Doc{Nodes: work}
	defs := make([]builder.PropDef, 0, len(props))
	for _, p := range props {
		n, _ := probe.Find(p.Node)
		if n == nil || p.Field == "" {
			return nil, msgBuilderNotInSelection
		}
		if p.Field == "text" {
			if txt, _ := n.P["text"].(string); txt == "" {
				if html, _ := n.P["html"].(string); html != "" {
					if n.P == nil {
						n.P = map[string]any{}
					}
					n.P["text"] = builder.InlineText(html)
				}
			}
		}
		if n.B == nil {
			n.B = map[string]string{}
		}
		n.B[p.Field] = builder.PropBindPrefix + p.Key
		defs = append(defs, builder.PropDef{Key: p.Key, Type: p.Type, Label: p.Label})
	}
	return defs, ""
}

// handleMakeBlock creates a block from a subtree (nodeId) or the whole page of
// the posted doc, with fresh ids. The page itself is not touched: the client
// replaces the subtree by a ref and saves like any edit.
func (a *Admin) handleMakeBlock(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	reply := func(status int, v any) { a.writeJSON(w, status, v) }
	problem := func(status int, code, msg string) { reply(status, map[string]string{"code": code, "error": msg}) }
	bs := a.schemaBySlug(r, entity.BlockSchemaSlug)
	if bs == nil || !bs.IsBuiltin {
		problem(http.StatusNotFound, "unavailable", a.T(r, msgBuilderBlocksUnavailable))
		return
	}
	var req makeBlockRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, builderSaveMaxBody); status != 0 {
		problem(status, "bad_request", a.T(r, msgBuilderBadBody))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 255 {
		problem(http.StatusUnprocessableEntity, "invalid_name", a.T(r, msgBuilderBlockNameInvalid))
		return
	}
	var doc *builder.Doc
	if len(req.Doc) > 0 {
		var err error
		if doc, err = builder.Parse(req.Doc); err != nil {
			problem(http.StatusUnprocessableEntity, "invalid_page_doc", sentence(err.Error()))
			return
		}
	} else {
		doc, _ = builderDoc(e)
	}
	src := doc.Nodes
	if req.NodeID != "" {
		n, _ := doc.Find(req.NodeID)
		if n == nil {
			problem(http.StatusUnprocessableEntity, "unknown_node", a.T(r, msgBuilderNotInPage))
			return
		}
		src = []*builder.Node{n}
	}
	if len(src) == 0 {
		problem(http.StatusUnprocessableEntity, "empty", a.T(r, msgBuilderBlockEmpty))
		return
	}
	// A deep copy that keeps the posted ids (props name nodes by them). Copying
	// through CopyWithProps also drops the prop.* bindings of an outer
	// component, keeping their literals.
	work := builder.CopyWithProps(src, nil, nil)
	defs, why := bindMakeProps(work, req.Props)
	if why != "" {
		problem(http.StatusUnprocessableEntity, "unknown_node", a.T(r, why))
		return
	}
	copyDoc := &builder.Doc{V: 2, Props: defs, Nodes: builder.FreshIDs(work, newNodeID)}
	raw, err := jsonx.Marshal(copyDoc)
	if err != nil {
		a.serverErrorT(w, r, msgBuilderBlockBuildFail, err)
		return
	}
	if _, err := builder.Parse(raw); err != nil {
		problem(http.StatusUnprocessableEntity, "invalid_page_doc", sentence(err.Error()))
		return
	}
	if builder.SlotCount(copyDoc) > 0 {
		problem(http.StatusUnprocessableEntity, "part_slot", a.T(r, msgBuilderBlockPartSlot))
		return
	}
	if err := builder.CheckRefs(uuid.Nil.String(), copyDoc, func(id string) (*builder.Doc, bool) {
		return a.entityDoc(r.Context(), id, entity.BlockSchemaSlug)
	}); err != nil {
		problem(http.StatusUnprocessableEntity, "ref_cycle", sentence(err.Error()))
		return
	}
	attrs, _ := jsonx.Marshal(map[string]jsontext.Value{"page_doc": raw})
	in := &entity.CreateEntityInput{SchemaID: bs.ID, Name: name, Slug: "block-" + uuid.NewString()[:8], Attributes: attrs}
	created, err := a.deps.Content.Entities.CreateEntity(a.entityAuditCtx(r, map[string]any{"schema": bs.Slug}), actorID(r), in)
	if err != nil {
		if errors.Is(err, entity.ErrValidationFailed) {
			problem(http.StatusUnprocessableEntity, "invalid", sentence(entityErrorText(a.requestLocalizer(r), err)))
			return
		}
		a.logger().Error("admin: make block failed", "err", err)
		problem(http.StatusInternalServerError, "server_error", a.T(r, msgBuilderBlockCreateFail))
		return
	}
	reply(http.StatusCreated, map[string]any{"id": created.ID.String(), "name": created.Name, "props": propItems(copyDoc)})
}

type blockItem struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Updated string            `json:"updated"`
	Props   []builder.PropDef `json:"props,omitempty"`
}

// blockPropDefs reads the prop definitions of a block's stored doc. The read is
// loose and cheap: a block that does not parse simply lists none.
func blockPropDefs(b *entity.Entity) []builder.PropDef {
	var attrs struct {
		Doc struct {
			Props []builder.PropDef `json:"props"`
		} `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(b.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		return nil
	}
	return attrs.Doc.Props
}

// blockItems lists the blocks by name, matching q, except skip.
func (a *Admin) blockItems(r *http.Request, q string, skip uuid.UUID) []blockItem {
	out := []blockItem{}
	bs := a.schemaBySlug(r, entity.BlockSchemaSlug)
	if bs == nil || !bs.IsBuiltin {
		return out
	}
	res, err := a.deps.Content.Entities.ListEntitiesWithOffset(r.Context(),
		&entity.ListEntitiesFilter{SchemaID: &bs.ID, Search: q, Sort: "name", Asc: true}, &entity.OffsetPage{Page: 1, Limit: reuseListMax})
	if err != nil || res == nil {
		return out
	}
	for _, b := range res.Items {
		if b.ID != skip {
			out = append(out, blockItem{ID: b.ID.String(), Name: b.Name, Updated: b.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"), Props: blockPropDefs(b)})
		}
	}
	return out
}

func (a *Admin) handleBlocksList(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, a.blockItems(r, strings.TrimSpace(r.URL.Query().Get("q")), uuid.Nil))
}

// block loads the block named in the URL; it answers 404 for anything else.
func (a *Admin) block(w http.ResponseWriter, r *http.Request) (*entity.Entity, bool) {
	id, ok := uuidParam(r, "id")
	if !ok {
		a.writeJSON(w, http.StatusNotFound, map[string]string{"code": "not_found", "error": a.T(r, msgBuilderBlockMissing)})
		return nil, false
	}
	e, err := a.deps.Content.Entities.GetEntity(r.Context(), id)
	if err == nil {
		sc := e.Schema
		if sc == nil {
			sc, err = a.deps.Content.Entities.GetSchema(r.Context(), e.SchemaID)
		}
		if err == nil && entity.IsBlockSchema(sc) {
			return e, true
		}
	}
	a.writeJSON(w, http.StatusNotFound, map[string]string{"code": "not_found", "error": a.T(r, msgBuilderBlockMissing)})
	return nil, false
}

// handleBlockNodes returns the block's nodes with fresh ids and the defaults
// applied, no prop binding left: what Detach puts in place of a ref. The ids
// differ on every call.
func (a *Admin) handleBlockNodes(w http.ResponseWriter, r *http.Request) {
	e, ok := a.block(w, r)
	if !ok {
		return
	}
	d, state := builderDoc(e)
	if state != docOK {
		a.writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"code": "invalid_page_doc", "error": a.T(r, msgBuilderBlockUnreadable)})
		return
	}
	nodes := builder.FreshIDs(d.Nodes, newNodeID)
	builder.ApplyProps(nodes, d.Props, nil)
	a.writeJSON(w, http.StatusOK, map[string]any{"id": e.ID.String(), "name": e.Name, "nodes": nodes, "props": propItems(d)})
}

// handleBlockDetach returns the block's nodes as plain nodes with fresh ids,
// with the values of one use ({"props": {...}}) applied and no prop binding
// left: what Detach puts in place of a ref. It is a POST because the values
// can be long.
func (a *Admin) handleBlockDetach(w http.ResponseWriter, r *http.Request) {
	e, ok := a.block(w, r)
	if !ok {
		return
	}
	var req struct {
		Props map[string]any `json:"props"`
	}
	if status, _ := jsonx.DecodeRequest(w, r, &req, builderSaveMaxBody); status != 0 {
		a.writeJSON(w, status, map[string]string{"code": "bad_request", "error": a.T(r, msgBuilderBadBody)})
		return
	}
	d, state := builderDoc(e)
	if state != docOK {
		a.writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"code": "invalid_page_doc", "error": a.T(r, msgBuilderBlockUnreadable)})
		return
	}
	nodes := builder.FreshIDs(d.Nodes, newNodeID)
	builder.ApplyProps(nodes, d.Props, req.Props)
	a.writeJSON(w, http.StatusOK, map[string]any{"id": e.ID.String(), "name": e.Name, "nodes": nodes})
}

type usageItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Href   string `json:"href"`
}

func (a *Admin) blockUsage(ctx context.Context, id uuid.UUID) ([]usageItem, bool, error) {
	users, capped, err := a.deps.Content.Entities.RefUsers(ctx, id, entity.MaxRefUsers)
	if err != nil {
		return nil, false, err
	}
	out := make([]usageItem, 0, len(users))
	for _, u := range users {
		out = append(out, usageItem{ID: u.ID.String(), Name: u.Name, Type: u.SchemaSlug, Status: string(u.Status), Href: a.adminPath + "/entities/" + url.PathEscape(u.ID.String()) + "/edit"})
	}
	return out, capped, nil
}

func (a *Admin) handleBlockUsage(w http.ResponseWriter, r *http.Request) {
	e, ok := a.block(w, r)
	if !ok {
		return
	}
	users, capped, err := a.blockUsage(r.Context(), e.ID)
	if err != nil {
		a.logger().Error("admin: block usage failed", "err", err)
		a.writeJSON(w, http.StatusInternalServerError, map[string]string{"code": "server_error", "error": a.T(r, msgBuilderUsageLoadFail)})
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"users": users, "capped": capped})
}

// builderReuse is the boot data of the reuse features for e.
func (a *Admin) builderReuse(r *http.Request, e *entity.Entity, sc *entity.EntitySchema) map[string]any {
	role := reuseRole(sc)
	out := map[string]any{
		"available": a.reuseAvailable(r), "role": role, "slot": "",
		"blocks": []blockItem{}, "templates": a.templateItems(r),
		"urls": map[string]string{
			"blocks": a.adminPath + "/builder/blocks", "makeBlock": a.adminPath + "/entities/" + e.ID.String() + "/builder/block",
			"template": a.adminPath + "/builder/templates", "saveTemplate": a.adminPath + "/entities/" + e.ID.String() + "/builder/template",
		},
	}
	if role == rolePart {
		var attrs struct {
			Slot string `json:"slot"`
		}
		_ = jsonx.Unmarshal(e.Attributes, &attrs, jsonx.StoredLoose)
		out["slot"] = attrs.Slot
	}
	if out["available"] == true {
		skip := uuid.Nil
		if role == roleBlock {
			skip = e.ID
		}
		out["blocks"] = a.blockItems(r, "", skip)
	}
	return out
}

// shellReuse fills the shell data of a block or part: the save label and, for a
// block, where it is used.
func (a *Admin) shellReuse(r *http.Request, sh *builderShell, e *entity.Entity, sc *entity.EntitySchema) {
	l := a.requestLocalizer(r)
	sh.Components = a.reuseAvailable(r)
	switch reuseRole(sc) {
	case roleBlock:
		sh.Role, sh.SaveLabel, sh.TitleLabel, sh.ListHref = roleBlock, l.T(msgBuilderSaveComponent), l.T(msgBuilderComponentName), a.adminPath+blocksPath
		sh.Noun = "component"
		sh.StatusBadge = nil
		users, capped, err := a.blockUsage(r.Context(), e.ID)
		if err != nil {
			a.logger().Warn("admin: block usage failed", "err", err)
			return
		}
		sh.Usage, sh.UsageLoaded = users, true
		sh.UsageLabel = usageLabel(l, len(users), capped)
		sh.Master = &masterBanner{Name: e.Name, Usage: sh.UsageLabel}
		if d, _ := builderDoc(e); d != nil {
			for _, def := range d.Props {
				sh.Master.Props = append(sh.Master.Props, cmp.Or(def.Label, def.Key))
			}
		}
	case rolePart:
		sh.Role, sh.SaveLabel, sh.TitleLabel, sh.ListHref = rolePart, l.T(msgBuilderSavePart), l.T(msgBuilderPartName), a.adminPath+"/theme/parts"
		sh.StatusBadge = nil
	}
}

// Admin text of the component and part builder shells.
var (
	msgBuilderSaveComponent = i18n.AM("admin.builder.save_component", "Save component")
	msgBuilderComponentName = i18n.AM("admin.builder.component_name", "Component name")
	msgBuilderSavePart      = i18n.AM("admin.builder.save_part", "Save part")
	msgBuilderPartName      = i18n.AM("admin.builder.part_name", "Part name")
	msgBuilderUsedOn        = i18n.AP("admin.builder.used_on", "Used on {n} pages", "one", "Used on {n} page")
	msgBuilderUsedOnCapped  = i18n.AM("admin.builder.used_on_capped", "Used on {n}+ pages")
)

// usageLabel is the "Used on N pages" label, in l's language; capped means N is a floor.
func usageLabel(l i18n.Localizer, n int, capped bool) string {
	if capped {
		return l.T(msgBuilderUsedOnCapped, i18n.A("n", strconv.Itoa(n)))
	}
	return l.Plural(msgBuilderUsedOn, n)
}
