package admin

import (
	"cmp"
	"encoding/json/jsontext"
	"html/template"
	"net/http"
	"net/url"
	"slices"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// docState is what a page's stored page_doc is to the editor choice.
type docState = entity.DocState

const (
	docNone   = entity.DocNone
	docOK     = entity.DocOK
	docBroken = entity.DocBroken
	docLegacy = entity.DocLegacy
)

// Admin text of the page builder shell.
var (
	msgBuilderEdit                   = i18n.AM("admin.builder.edit", "Edit {name}")
	msgBuilderOutlineFail            = i18n.AM("admin.builder.outline_fail", "The page outline could not be built.")
	msgBuilderOpenFail               = i18n.AM("admin.builder.open_fail", "The builder could not be opened.")
	msgBuilderDeletePage             = i18n.AM("admin.builder.delete_page", "Delete page")
	msgBuilderDeleteComponent        = i18n.AM("admin.builder.delete_component", "Delete component")
	msgBuilderDeletePart             = i18n.AM("admin.builder.delete_part", "Delete part")
	msgBuilderDeleteConfirmPage      = i18n.AM("admin.builder.delete_confirm_page", "This page moves to Trash with its version history. You can restore it from Trash.")
	msgBuilderDeleteConfirmComponent = i18n.AM("admin.builder.delete_confirm_component", "This component moves to Trash with its version history. You can restore it from Trash.")
	msgBuilderDeleteConfirmPart      = i18n.AM("admin.builder.delete_confirm_part", "This part moves to Trash with its version history. You can restore it from Trash.")
)

// builderDeleteText is the More menu's delete item and its confirm for noun
// ("page", "component" or "part"), in l's language: whole sentences per noun.
func builderDeleteText(l i18n.Localizer, noun string) (label, confirm string) {
	switch noun {
	case "component":
		return l.T(msgBuilderDeleteComponent), l.T(msgBuilderDeleteConfirmComponent)
	case "part":
		return l.T(msgBuilderDeletePart), l.T(msgBuilderDeleteConfirmPart)
	}
	return l.T(msgBuilderDeletePage), l.T(msgBuilderDeleteConfirmPage)
}

// builderDoc reads the page_doc stored on e.
func builderDoc(e *entity.Entity) (*builder.Doc, docState) { return entity.BuilderDoc(e) }

// handleBuilderScreen renders the builder for a page that has a page_doc. The
// no-JS outline sits inside <noscript>; ?outline=1 shows it as the page itself.
func (a *Admin) handleBuilderScreen(w http.ResponseWriter, r *http.Request, e *entity.Entity, sc *entity.EntitySchema, doc *builder.Doc, rs reviewState) {
	plain := r.URL.Query().Get("outline") == "1"
	st := newOutlineState()
	st.review, st.reviewSet = rs, true
	d, err := a.outlineData(r.Context(), e, doc, st, plain, e.Name)
	if err != nil {
		a.serverErrorT(w, r, msgBuilderOutlineFail, err)
		return
	}
	d.Outline = plain
	if !plain {
		if d.Shell, err = a.builderShellData(r, e, sc, doc); err != nil {
			a.serverErrorT(w, r, msgBuilderOpenFail, err)
			return
		}
	}
	a.renderOutline(w, r, http.StatusOK, d)
}

// builderShell is what the shell's markup needs beyond the outline's data.
// masterBanner is the info callout above a component's canvas.
type masterBanner struct {
	Name, Usage string
	Props       []string
}

type builderShell struct {
	SchemaName, ListHref, VersionsHref, ViewHref, DeleteHref, DuplicateHref, ShareHref string
	// PreviewLink is the draft Preview button's endpoint (save, then a one-hour link); empty when
	// the page is not a draft the user can share.
	PreviewLink string
	StatusBadge *ui.Badge
	// Boot is the whole <script type="application/json"> element the screen
	// module starts from. html/template would JS-escape a value placed in a
	// script element, so the element is built here: jsonx.HTMLSafe escapes <, > and
	// &, so the data cannot close it. It is data, not script: the CSP does not apply.
	Boot template.HTML
	// Role is "block" or "part" when the builder edits one (empty for a page):
	// the bar then offers Save block / Save part and no Publish.
	Role, SaveLabel, TitleLabel string
	// Noun is what the delete confirm calls the thing ("" falls back to Role).
	Noun string
	// DeleteLabel and DeleteConfirm are the More menu's delete item and its confirm, for Noun.
	DeleteLabel, DeleteConfirm string
	// Master is the banner shown in a component's own builder (nil elsewhere).
	Master *masterBanner
	// Usage is where a block is used, listed server-side in its own builder.
	Usage       []usageItem
	UsageLoaded bool
	UsageLabel  string
	// Components is the Components rail tab: blocks can be used on this site.
	Components bool
	// Translations is the drawer's URL on a page of a multi-locale site ("" otherwise:
	// no opener, no drawer).
	Translations string
}

type bootBindSource struct {
	Source string `json:"source"`
	Label  string `json:"label"`
	Group  string `json:"group"`
	Class  string `json:"class"`
}

// bootLoopSource is a plugin items source with the filters it declares: what
// the loop inspector needs to draw its Filters group.
type bootLoopSource struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Plugin string      `json:"plugin"`
	Params []bootParam `json:"params,omitempty"`
}

type bootParam struct {
	Name    string       `json:"name"`
	Label   string       `json:"label"`
	Type    string       `json:"type"`
	Options []bootOption `json:"options,omitempty"`
}

type bootOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// loopSources lists the items sources a query loop can read, with their params
// ([] when no plugin offers one).
func loopSources() []bootLoopSource {
	out := []bootLoopSource{}
	for _, src := range builder.ExtSources() {
		if src.Kind != builder.ExtItems {
			continue
		}
		ls := bootLoopSource{ID: src.ID(), Label: src.Label, Plugin: src.Plugin}
		for _, p := range src.Params {
			bp := bootParam{Name: p.Name, Label: p.Label, Type: p.Type}
			for _, o := range p.Options {
				label := o.Label
				if label == "" {
					label = o.Value
				}
				bp.Options = append(bp.Options, bootOption{Value: o.Value, Label: label})
			}
			ls.Params = append(ls.Params, bp)
		}
		out = append(out, ls)
	}
	return out
}

type bootSection struct {
	Type        string                `json:"type"`
	Title       string                `json:"title"`
	Description string                `json:"description,omitempty"`
	Fields      []schemaform.TopField `json:"fields,omitempty"`
	Example     jsontext.Value        `json:"example,omitempty"`
}

// sectionExample returns x-hm-section.example from a raw section schema, or nil.
func sectionExample(schema jsontext.Value) jsontext.Value {
	var s struct {
		Section struct {
			Example jsontext.Value `json:"example"`
		} `json:"x-hm-section"`
	}
	if jsonx.Unmarshal(schema, &s, jsonx.StoredLoose) != nil {
		return nil
	}
	// The boot JSON is encoded with HTMLSafe, which refuses duplicate member
	// names; drop such an example rather than fail every builder page.
	if _, err := jsonx.Marshal(s.Section.Example, jsonx.HTMLSafe); err != nil {
		return nil
	}
	return s.Section.Example
}

func (a *Admin) builderShellData(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, doc *builder.Doc) (*builderShell, error) {
	id := e.ID.String()
	l := a.requestLocalizer(r)
	kinds := builder.BootKinds(false)
	bindSources := []bootBindSource{}
	for _, b := range builder.BindSources() {
		bindSources = append(bindSources, bootBindSource{Source: b.Source, Label: b.Label, Group: b.Group, Class: b.Class})
	}
	sections := []bootSection{}
	_, types := a.themeTypes()
	for _, t := range types {
		sections = append(sections, bootSection{Type: t.Type, Title: t.Title, Description: t.Description, Fields: schemaform.TopFields(t.Schema), Example: sectionExample(t.Schema)})
	}
	sh := &builderShell{
		SchemaName: sc.Name + "s", ListHref: a.adminPath + "/entities?type=" + url.QueryEscape(sc.Slug),
		VersionsHref: a.adminPath + "/entities/" + id + "/versions", DeleteHref: a.adminPath + "/entities/" + id + "/delete", DuplicateHref: a.duplicateHref(r, sc, id), StatusBadge: statusBadge(l, e.Status),
		ShareHref: a.shareHrefFor(id, string(e.Status)),
	}
	if c := a.deps.Content; c.PublicPath != nil && e.Status == entity.StatusPublished {
		e.Schema = sc
		sh.ViewHref = c.PublicPath(r.Context(), e)
	}
	base := a.adminPath + "/entities/" + id
	user := ""
	if u := userFrom(r.Context()); u != nil {
		user = u.ID
	}
	a.shellReuse(r, sh, e, sc)
	sh.DeleteLabel, sh.DeleteConfirm = builderDeleteText(l, cmp.Or(sh.Noun, sh.Role, "page"))
	if sh.Role == "" && sh.ShareHref != "" && a.can(r.Context(), authz.ActionEntityShare) {
		sh.PreviewLink = base + "/builder/preview-link"
	}
	if sh.Role == "" {
		if _, ok := a.multiLocale(r.Context()); ok && e.Locale != entity.LocaleShared && a.deps.Content.Copier != nil {
			sh.Translations = base + "/builder/translations"
		}
	}
	// Site styles is owner only (the Theme routes are): editors get neither the flag nor the values.
	// It is also live only: on a branch the drawer would save to a settings screen it cannot send item tokens to.
	canStyle := a.can(r.Context(), authz.ActionBuilderStyle) && branchFrom(r.Context()) == nil
	var siteStyles *bootSiteStyles
	if canStyle {
		if cfg, err := a.loadSite(r.Context()); err == nil {
			siteStyles = siteStylesBoot(cfg)
		} else {
			canStyle = false
		}
	}
	options, schemaAttrs := a.builderOptions(r)
	bootMap := map[string]any{
		"doc": doc, "version": e.Version, "status": string(e.Status), "name": e.Name, "user": user, "entity": id,
		"kinds": kinds, "bindSources": bindSources, "sections": sections, "options": options, "schemaAttrs": schemaAttrs, "loopSources": loopSources(), "pageList": a.builderPageList(r, e), "design": a.builderDesign(r), "reuse": a.builderReuse(r, e, sc),
		"urls": map[string]string{
			"stage": base + "/builder/stage", "render": base + "/edit/render", "component": base + "/builder/component",
			"save": base + "/builder/save", "seo": base + "/builder/seo", "analyze": base + "/builder/analyze", "nodeVersions": base + "/builder/node-versions", "paste": base + "/builder/paste", "stylespec": a.adminPath + "/builder/stylespec", "presets": a.adminPath + "/builder/presets", "details": base, "versions": sh.VersionsHref, "view": sh.ViewHref, "theme": a.adminPath + "/theme/colours",
			"recovery": base + "/builder/recovery", "recoveryDiscard": base + "/builder/recovery/discard",
		},
		"canStyle": canStyle,
	}
	if sh.PreviewLink != "" {
		bootMap["urls"].(map[string]string)["previewLink"] = sh.PreviewLink
	}
	if sh.ViewHref != "" && a.deps.Content.Preview != nil {
		bootMap["urls"].(map[string]string)["preview"] = base + "/builder/preview"
	}
	if sh.Translations != "" {
		bootMap["urls"].(map[string]string)["translations"] = sh.Translations
	}
	if c := a.recoveryFor(r, e.ID); c != nil {
		bootMap["recovery"] = recoveryView(c, true)
	}
	if siteStyles != nil {
		bootMap["siteStyles"] = siteStyles
	}
	boot, err := jsonx.Marshal(bootMap, jsonx.HTMLSafe)
	if err != nil {
		return nil, err
	}
	sh.Boot = template.HTML(`<script type="application/json" id="hm-builder-boot">` + string(boot) + `</script>`) //nolint:gosec // jsonx.HTMLSafe output: <, >, & and U+2028/9 are escaped
	return sh, nil
}

// maxBuilderTerms caps the term choices of the loop inspector; maxBuilderPages
// the published page paths the link field offers.
const (
	maxBuilderTerms = 200
	maxBuilderPages = 200
)

// builderOptions are the choices the datalist props offer: form slugs, menu
// locations, public schema slugs, "<kind>:<slug>" terms and the plugin item
// sources a loop can read, from the services
// that are wired (an empty list otherwise: the inspector then shows a plain
// text field). The second result lists, per schema slug, the attributes a
// query loop can sort or filter by (schemas with none are left out).
func (a *Admin) builderOptions(r *http.Request) (map[string][]string, map[string][]schemaform.Attr) {
	out := map[string][]string{"forms": {}, "menus": {}, "schemas": {}, "terms": {}, "sources": {}, "pages": a.builderPages(r), "reserved": builder.ReservedAnchors}
	for _, src := range builder.ExtSources() {
		if src.Kind == builder.ExtItems {
			out["sources"] = append(out["sources"], src.ID())
		}
	}
	attrs := map[string][]schemaform.Attr{}
	if es := a.deps.Content.Entities; es != nil {
		if list, err := es.ListSchemas(r.Context()); err == nil {
			for _, sc := range list {
				if !entity.IsReuseSlug(sc.Slug) {
					out["schemas"] = append(out["schemas"], sc.Slug)
					if as := schemaform.Attrs(sc.Schema); len(as) > 0 {
						attrs[sc.Slug] = as
					}
				}
			}
		}
	}
	if ts := a.deps.Content.Terms; ts != nil {
		if res, err := ts.ListTerms(r.Context(), "", "", 1, maxBuilderTerms); err == nil {
			for _, t := range res.Items {
				out["terms"] = append(out["terms"], t.Kind+":"+t.Slug)
			}
		}
	}
	if fs := a.deps.Growth.Forms; fs != nil {
		if list, err := fs.ListForms(r.Context(), ""); err == nil {
			for _, f := range list {
				out["forms"] = append(out["forms"], f.Slug)
			}
		}
	}
	if ms := a.deps.Growth.Menus; ms != nil {
		if list, err := ms.ListMenus(r.Context()); err == nil {
			seen := map[string]bool{}
			for _, m := range list {
				if m.Location != nil && *m.Location != "" && !seen[*m.Location] {
					seen[*m.Location] = true
					out["menus"] = append(out["menus"], *m.Location)
				}
			}
		}
	}
	return out, attrs
}

// walkRoutable calls visit for every entity of a schema that has a public URL
// (blocks and theme parts excluded, type "page" first) with its public path
// ("" when unknown), until visit returns false. status filters the entities
// (nil: any). Entities are listed one page per schema page and their paths are
// resolved in one batch per list, never one query per entity. Nothing is
// visited when the entity or path services are not wired.
func (a *Admin) walkRoutable(r *http.Request, status *entity.EntityStatus, skip func(*entity.EntitySchema) bool, visit func(e *entity.Entity, path string) bool) {
	c := a.deps.Content
	if c.Entities == nil || (c.PublicPath == nil && c.PublicPaths == nil) {
		return
	}
	schemas, err := c.Entities.ListSchemas(r.Context())
	if err != nil {
		return
	}
	slices.SortStableFunc(schemas, func(x, y *entity.EntitySchema) int {
		return cmp.Compare(btoi(x.Slug != "page"), btoi(y.Slug != "page")) // pages first
	})
	for _, sc := range schemas {
		if entity.IsReuseSchema(sc) || (skip != nil && skip(sc)) {
			continue
		}
		if c.PublicPaths != nil {
			if _, routable := c.PublicPaths(r.Context(), sc, nil); !routable {
				continue
			}
		}
		for page := 1; ; page++ {
			// the repository serves at most 100 a page (a larger limit falls back to 20)
			res, err := c.Entities.ListEntitiesWithOffset(r.Context(), &entity.ListEntitiesFilter{SchemaID: &sc.ID, Status: status}, &entity.OffsetPage{Page: page, Limit: 100})
			if err != nil {
				return
			}
			for _, e := range res.Items {
				e.Schema = sc
			}
			var paths []string
			if c.PublicPaths != nil {
				paths, _ = c.PublicPaths(r.Context(), sc, res.Items)
			} else {
				for _, e := range res.Items {
					paths = append(paths, c.PublicPath(r.Context(), e))
				}
			}
			for i, e := range res.Items {
				p := ""
				if i < len(paths) {
					p = paths[i]
				}
				if !visit(e, p) {
					return
				}
			}
			if page >= res.TotalPages {
				break
			}
		}
	}
}

// builderPages lists the public paths of published entities, type "page"
// first, capped at maxBuilderPages, for the link field's datalist. Empty when
// the entity or path services are not wired.
func (a *Admin) builderPages(r *http.Request) []string {
	out := []string{}
	pub := entity.StatusPublished
	seen := map[string]bool{}
	a.walkRoutable(r, &pub, nil, func(_ *entity.Entity, p string) bool {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
		return len(out) < maxBuilderPages
	})
	return out
}

// bootPage is one row of the builder's Pages tab.
type bootPage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	EditHref string `json:"editHref"`
	Status   string `json:"status"`
	Current  bool   `json:"current,omitzero"`
}

// builderPageList lists the routable, non-archived entities the builder edits
// (pageEditorFor: pages and the types that carry sections, never posts or
// people; drafts included, path "" for an unpublished one) for the Pages tab, capped at maxBuilderPages.
// The page being edited is added when the walk did not reach it.
func (a *Admin) builderPageList(r *http.Request, cur *entity.Entity) []bootPage {
	out := []bootPage{}
	row := func(e *entity.Entity, p string) bootPage {
		id := e.ID.String()
		if e.Status != entity.StatusPublished {
			p = "" // PublicPaths answers the would-be address of a draft too; only a live page has a path
		}
		return bootPage{ID: id, Title: e.Name, Path: p, EditHref: a.adminPath + "/entities/" + id + "/edit", Status: string(e.Status), Current: cur != nil && e.ID == cur.ID}
	}
	found := false
	// posts and people are never pages: skip their schemas before listing them, so a large blog costs no queries
	notPages := func(sc *entity.EntitySchema) bool { return postEditorFor(sc) || sc.Slug == personSchemaSlug }
	a.walkRoutable(r, nil, notPages, func(e *entity.Entity, p string) bool {
		if e.Status == entity.StatusArchived || !pageEditorFor(e.Schema, e) {
			return true // a post, a person or any entity the builder does not edit is no page to open
		}
		pg := row(e, p)
		found = found || pg.Current
		out = append(out, pg)
		return len(out) < maxBuilderPages
	})
	if cur != nil && !found {
		out = append(out, row(cur, ""))
	}
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
