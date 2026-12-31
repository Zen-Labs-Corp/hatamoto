package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// The blog editor (v1-13) is the writing view of the post types (postEditorFor):
// an inline title, a Tiptap body (attributes.content), and a sidebar for
// everything around the text. It is one <form> posted to /admin/entities/{id}/edit,
// so without JavaScript the textarea body and the sidebar fields still save.
// js/blogeditor.js upgrades it: the rich editor, slash and bubble menus, image
// upload, background autosave of drafts (POST .../edit/autosave), the live
// SEO/AEO panel (POST .../edit/analyze, which answers the panel fragment) and a
// sandboxed preview (POST .../edit/preview, answering a one-time frame ticket URL).

// CrawlerStore reads AI-crawler activity for one entity (agents.StatsRepository).
type CrawlerStore interface {
	EntityActivity(ctx context.Context, entityID uuid.UUID, agentIDs []string, today time.Time) (agents.EntityActivityData, error)
}

func blogEditorFor(sc *entity.EntitySchema) bool { return postEditorFor(sc) }

func (a *Admin) mountBlogEditor(authed *httpx.Group) {
	authed.HandleFunc("POST /entities/{id}/edit/autosave", a.handleBlogAutosave)
	authed.HandleFunc("POST /entities/{id}/edit/analyze", a.handleBlogAnalyze)
	authed.HandleFunc("POST /entities/{id}/edit/links/suggest", a.handleBlogLinkSuggest)
	authed.HandleFunc("POST /entities/{id}/edit/links/insert", a.handleBlogLinkInsert)
	authed.HandleFunc("POST /entities/{id}/edit/recovery", a.handleBlogRecoveryPut)
	authed.HandleFunc("POST /entities/{id}/edit/recovery/discard", a.handleBlogRecoveryDiscard)
	authed.HandleFunc("GET /entities/{id}/edit/crawler-sheet", a.handleCrawlerSheet)
}

// maxLiveContent bounds the live html the link endpoints accept.
const maxLiveContent = 4 << 20

// Admin text of the blog editor's save flashes.
var (
	msgEntitiesSaveUpdated    = i18n.AM("admin.entities.save_updated", "Updated.")
	msgEntitiesSavedPublished = i18n.AM("admin.entities.saved_published", "Saved and published.")
)

// Admin text of the blog editor page and its error pages.
var (
	msgBlogWrite            = i18n.AM("admin.blog.write", "Write {name}")
	msgBlogTabPost          = i18n.AM("admin.blog.tab_post", "Post")
	msgBlogTabSEO           = i18n.AM("admin.blog.tab_seo", "SEO and AEO")
	msgBlogAccessTitle      = i18n.AM("admin.blog.access_title", "Who can read this")
	msgBlogAccessPublic     = i18n.AM("admin.blog.access_public", "Public")
	msgBlogAccessTiers      = i18n.AM("admin.blog.access_tiers", "Specific tiers")
	msgBlogAccessNote       = i18n.AM("admin.blog.access_note", "The access provider did not answer; this entry stays {level}.")
	msgBlogDetailsTitle     = i18n.AM("admin.blog.details_title", "{name} details")
	msgBlogSaveFail         = i18n.AM("admin.blog.save_fail", "The post could not be saved.")
	msgBlogPostNotFound     = i18n.AM("admin.blog.post_not_found", "Post not found")
	msgBlogPostNotFoundBody = i18n.AM("admin.blog.post_not_found_body", "That post does not exist or was deleted.")
)

// Admin text of the blog editor's JSON replies (the editor script shows them).
var (
	msgBlogLinksUnavailable   = i18n.AM("admin.blog.links_unavailable", "Link suggestions are not available.")
	msgBlogLinkPostNotFound   = i18n.AM("admin.blog.link_post_not_found", "Post not found.")
	msgBlogLinksTooLarge      = i18n.AM("admin.blog.links_too_large", "The post is too large to scan.")
	msgBlogLinksFail          = i18n.AM("admin.blog.links_fail", "Link suggestions could not be loaded.")
	msgBlogLinkChoose         = i18n.AM("admin.blog.link_choose", "Choose a suggestion to insert.")
	msgBlogLinkFail           = i18n.AM("admin.blog.link_fail", "The link could not be inserted.")
	msgBlogSkipLinked         = i18n.AM("admin.blog.skip_linked", "Already linked")
	msgBlogSkipNoMatch        = i18n.AM("admin.blog.skip_no_match", "Phrase not found")
	msgBlogSkipHeading        = i18n.AM("admin.blog.skip_heading", "Only in a heading")
	msgBlogSkipCode           = i18n.AM("admin.blog.skip_code", "Only in code")
	msgBlogSkipBlocked        = i18n.AM("admin.blog.skip_blocked", "Cannot be linked")
	msgBlogAutosaveNoPost     = i18n.AM("admin.blog.autosave_no_post", "This post does not exist.")
	msgBlogAutosaveTypeFail   = i18n.AM("admin.blog.autosave_type_fail", "The post type could not be loaded.")
	msgBlogAutosaveNotPost    = i18n.AM("admin.blog.autosave_not_post", "This is not a post.")
	msgBlogAutosaveDraftsOnly = i18n.AM("admin.blog.autosave_drafts_only", "Only drafts autosave. Use Update to save this post.")
	msgBlogAutosaveFail       = i18n.AM("admin.blog.autosave_fail", "The draft could not be saved.")
)

// linkSuggestionJSON is one row of the editor's link suggestions panel.
type linkSuggestionJSON struct {
	Target     string `json:"target"`
	TargetName string `json:"target_name"`
	Anchor     string `json:"anchor"`
	URL        string `json:"url"`
	Insertable bool   `json:"insertable"`
	Reason     string `json:"reason,omitempty"`
}

// linkSkipText says why a suggestion cannot be inserted, in l's language.
func linkSkipText(l i18n.Localizer, reason string) string {
	switch reason {
	case "":
		return ""
	case "already_linked":
		return l.T(msgBlogSkipLinked)
	case "no_match":
		return l.T(msgBlogSkipNoMatch)
	case "in_heading":
		return l.T(msgBlogSkipHeading)
	case "in_code":
		return l.T(msgBlogSkipCode)
	case "excluded_schema", "not_linkable":
		return l.T(msgBlogSkipBlocked)
	}
	return strings.ReplaceAll(reason, "_", " ")
}

// blogLinkSource loads the post and reads the live content field for the link endpoints.
func (a *Admin) blogLinkSource(w http.ResponseWriter, r *http.Request, l i18n.Localizer) (*entity.Entity, string, LinkingStore, bool) {
	ls := a.deps.Growth.Linking
	if ls == nil {
		a.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": l.T(msgBlogLinksUnavailable)})
		return nil, "", nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		a.writeJSON(w, http.StatusNotFound, map[string]string{"error": l.T(msgBlogLinkPostNotFound)})
		return nil, "", nil, false
	}
	e, err := a.deps.Content.Entities.GetEntity(r.Context(), id)
	if err != nil || e == nil {
		a.writeJSON(w, http.StatusNotFound, map[string]string{"error": l.T(msgBlogLinkPostNotFound)})
		return nil, "", nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLiveContent)
	if err := r.ParseForm(); err != nil {
		a.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": l.T(msgBlogLinksTooLarge)})
		return nil, "", nil, false
	}
	return e, r.PostFormValue("content"), ls, true
}

// handleBlogLinkSuggest lists the link rules that match the editor's live
// content (unsaved edits count), insertable ones first.
func (a *Admin) handleBlogLinkSuggest(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	e, html, ls, ok := a.blogLinkSource(w, r, l)
	if !ok {
		return
	}
	list, err := ls.SuggestIn(r.Context(), e.ID, html)
	if err != nil {
		a.logger().Error("editor link suggestions failed", "err", err, "entity", e.ID)
		a.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": l.T(msgBlogLinksFail)})
		return
	}
	out := make([]linkSuggestionJSON, 0, len(list))
	paths := map[uuid.UUID]string{} // the target's public path, as the list shows it (parents included)
	for _, s := range list {
		if s.TargetEntityID == e.ID || s.SkipReason == "no_match" {
			continue // the phrase is not in this post: not worth a row
		}
		u, seen := paths[s.TargetEntityID]
		if !seen {
			u = s.URL
			if pp := a.deps.Content.PublicPath; pp != nil {
				if t, err := a.deps.Content.Entities.GetEntity(r.Context(), s.TargetEntityID); err == nil && t != nil {
					if pth := pp(r.Context(), t); pth != "" {
						u = pth
					}
				}
			}
			paths[s.TargetEntityID] = u
		}
		out = append(out, linkSuggestionJSON{Target: s.TargetEntityID.String(), TargetName: s.TargetName, Anchor: s.AnchorPhrase, URL: u, Insertable: s.Status == "insertable", Reason: linkSkipText(l, s.SkipReason)})
	}
	slices.SortStableFunc(out, func(x, y linkSuggestionJSON) int {
		if x.Insertable != y.Insertable {
			if x.Insertable {
				return -1
			}
			return 1
		}
		return 0
	})
	a.writeJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

// handleBlogLinkInsert links one suggested phrase in the live content and
// answers the new html; the editor applies it and saves it with the post.
func (a *Admin) handleBlogLinkInsert(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	src, html, ls, ok := a.blogLinkSource(w, r, l)
	if !ok {
		return
	}
	target, err := uuid.Parse(r.PostFormValue("target"))
	anchor := strings.TrimSpace(r.PostFormValue("anchor"))
	if err != nil || anchor == "" {
		a.writeJSON(w, http.StatusBadRequest, map[string]string{"error": l.T(msgBlogLinkChoose)})
		return
	}
	out, res, err := ls.WrapIn(r.Context(), target, anchor, html)
	if err != nil {
		a.logger().Error("editor link insert failed", "err", err, "target", target)
		a.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": l.T(msgBlogLinkFail)})
		return
	}
	if !res.Inserted {
		a.writeJSON(w, http.StatusOK, map[string]any{"inserted": false, "reason": linkSkipText(l, res.SkipReason)})
		return
	}
	a.audit(r, AuditEntityLinksInserted, src.ID.String(), map[string]any{"count": 1})
	a.writeJSON(w, http.StatusOK, map[string]any{"inserted": true, "html": out})
}

type crawlerRow struct{ Name, Operator, Last, Status string }

// crawlerCard is "AI crawlers" for one published post.
type crawlerCard struct {
	Fetch7d, Fetch30d int64
	FirstCrawl        string
	Rows              []crawlerRow
	Tracked           bool
	Error             bool
}

type blogData struct {
	*entityForm
	Content, Excerpt, Featured, Keyword string
	InLLMs                              bool
	CrawlerVersion                      bool   // the switch as posted or stored
	CrawlerPreview                      string // the preview link; "" unless the stored version is on and the builder is wired
	Panel                               seoPanel
	SlugAuto                            bool
	Published, CanPreview               bool
	Noun                                string // what the type is called: "post", "guide"
	// Fields is the type's own fields as a form (audio, number, ...), FieldsTitle the card's title; "" when the type has none.
	Fields           template.HTML
	FieldsTitle      string
	Conflict, Notice string
	Crawlers         *crawlerCard
	// RecoveryScript is the caller's recovery copy as a script element (""
	// when none); set on the editor GET only, never on a save re-render.
	RecoveryScript template.HTML
	// AsideTabs are the tabs of the settings aside; Translations is the panel
	// of a multi-locale site, nil otherwise.
	AsideTabs    []asideTab
	Translations *translationsPanelData
	SiteHost     string
	// EmbedProviders is the JSON list of embed providers (all, with their enabled flag) the editor turns pasted links with.
	EmbedProviders string
	// The editor top bar.
	SchemaName, ListHref, VersionsHref, DetailsHref, ViewHref, DuplicateHref, ShareHref, UpdatedAt, EditedBy string
	StatusBadge                                                                                              *ui.Badge
	Ownership                                                                                                *ownershipPanel // nil: no plugin imported the entity
	Access                                                                                                   *accessPanel    // "Who can read this"; nil on the checks fragment
}

// accessPanel is the "Who can read this" card. Levels is Public plus what the
// access provider offers; Tiers are the provider's tier items. Unavailable is
// set when the provider gave no options: the card then posts no marker, so a
// save keeps the stored access, and shows Note when that access is not public.
type accessPanel struct {
	Levels      []ui.Option
	Tiers       []accessTier
	Unavailable bool
	Note        string
}

// accessTier is one tier checkbox of the card.
type accessTier struct {
	Slug, Label string
	Checked     bool
}

// accessPanelFor builds the card for the access held in attrs (the stored
// attributes, or the posted ones on a re-render).
func (a *Admin) accessPanelFor(ctx context.Context, l i18n.Localizer, attrs map[string]any) *accessPanel {
	raw, _ := jsonx.Marshal(attrs)
	cur := entity.AccessOf(raw)
	pub := ui.Option{Value: string(entity.LevelPublic), Label: l.T(msgBlogAccessPublic), Selected: cur.Level == entity.LevelPublic}
	var opts AccessOptions
	loaded := false
	if f := a.deps.Content.AccessOptions; f != nil {
		opts, loaded = f(ctx)
	}
	if !loaded {
		p := &accessPanel{Levels: []ui.Option{pub}, Unavailable: true}
		if cur.Gated() {
			p.Levels = nil
			level := "restricted"
			if cur.Level != entity.LevelUnknown {
				level = string(cur.Level)
			}
			p.Note = l.T(msgBlogAccessNote, i18n.A("level", level))
		}
		return p
	}
	p := &accessPanel{Levels: []ui.Option{pub}}
	for _, o := range opts.Options {
		if o.Level != string(entity.LevelTiers) {
			p.Levels = append(p.Levels, ui.Option{Value: o.Level, Label: o.Label, Selected: cur.Level == entity.AccessLevel(o.Level)})
			continue
		}
		if len(p.Tiers) == 0 {
			p.Levels = append(p.Levels, ui.Option{Value: o.Level, Label: l.T(msgBlogAccessTiers), Selected: cur.Level == entity.LevelTiers})
		}
		p.Tiers = append(p.Tiers, accessTier{Slug: o.Tier, Label: o.Label, Checked: cur.Level == entity.LevelTiers && slices.Contains(cur.Tiers, o.Tier)})
	}
	return p
}

// mergeAccess writes the posted access into attrs: public removes the
// attribute, the other levels store the canonical object. Whether it is valid
// is checked on save (entity.CheckAccessAttrs).
func mergeAccess(attrs map[string]any, level string, tiers []string) {
	switch level {
	case "":
	case string(entity.LevelPublic):
		delete(attrs, "access")
	case string(entity.LevelTiers):
		attrs["access"] = map[string]any{"level": level, "tiers": tiers}
	default:
		attrs["access"] = map[string]any{"level": level}
	}
}

// asideTab is one tab of the blog editor's settings aside.
type asideTab struct {
	ID, Controls, Label string
	Active              bool
}

// ---- reading the form ----------------------------------------------------------

// blogBody is what the writing view owns in the attributes.
type blogBody struct {
	Content, Excerpt, Featured, Keyword string
	InLLMs, CrawlerVersion              bool
}

func blogBodyFrom(attrs map[string]any) blogBody {
	seo, _ := attrs["seo"].(map[string]any)
	in := true
	if v, ok := seo["include_in_llms_txt"].(bool); ok {
		in = v
	}
	cv, _ := seo["crawler_version"].(bool) // anything but JSON true is off (entity.CrawlerVersionOn)
	return blogBody{Content: str(attrs, "content"), Excerpt: str(attrs, "excerpt"), Featured: str(attrs, "featured_image"), Keyword: str(seo, "focus_keyword"), InLLMs: in, CrawlerVersion: cv}
}

// mergeBlog writes the body fields into attrs; empty optional values are removed.
func (b blogBody) mergeBlog(attrs map[string]any) {
	attrs["content"] = b.Content
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			attrs[k] = v
		} else {
			delete(attrs, k)
		}
	}
	set("excerpt", b.Excerpt)
	set("featured_image", b.Featured)
}

// mergeFocusKeyword writes the focus keyword into attributes.seo.focus_keyword
// (an empty keyword removes it, and an emptied seo map is dropped). The blog
// editor and the inline SEO view both write the keyword through here.
func mergeFocusKeyword(attrs map[string]any, kw string) {
	seo, _ := attrs["seo"].(map[string]any)
	if seo == nil {
		seo = map[string]any{}
	}
	if k := strings.TrimSpace(kw); k != "" {
		seo["focus_keyword"] = k
	} else {
		delete(seo, "focus_keyword")
	}
	if len(seo) == 0 {
		delete(attrs, "seo")
	} else {
		attrs["seo"] = seo
	}
}

// mergeSEO writes the focus keyword, the llms.txt choice and the crawler
// version into attributes.seo.
func (b blogBody) mergeSEO(attrs map[string]any) {
	mergeFocusKeyword(attrs, b.Keyword)
	seo, _ := attrs["seo"].(map[string]any)
	if seo == nil {
		seo = map[string]any{}
	}
	if b.InLLMs {
		delete(seo, "include_in_llms_txt") // listed unless switched off
	} else {
		seo["include_in_llms_txt"] = false
	}
	if b.CrawlerVersion {
		seo["crawler_version"] = true
	} else {
		delete(seo, "crawler_version") // off is the default: absent
	}
	if len(seo) == 0 {
		delete(attrs, "seo")
	} else {
		attrs["seo"] = seo
	}
}

// readBlogForm decodes the posted writing view over the stored attributes (keys
// the view does not own are kept as they are).
func (a *Admin) readBlogForm(r *http.Request, sc *entity.EntitySchema, prev map[string]any) (*posted, blogBody) {
	_ = r.ParseForm()
	p := &posted{picked: map[string]bool{}, attrs: prev, f: &entityForm{
		Name: strings.TrimSpace(r.PostFormValue("name")), Slug: strings.TrimSpace(r.PostFormValue("slug")), Status: r.PostFormValue("status"),
		Schedule: strings.TrimSpace(r.PostFormValue("schedule")), SEO: seoFromForm(r), NewAuthor: strings.TrimSpace(r.PostFormValue("new_author")),
		NewTermName: strings.TrimSpace(r.PostFormValue("new_term_name")), NewTermKind: r.PostFormValue("new_term_kind"), NewTerms: newTermsFrom(r), Errors: map[string]string{},
	}}
	readUnpublish(r, p.f)
	p.authorID = r.PostFormValue("author")
	p.termsSet = r.PostFormValue("_terms") == "1"
	for _, id := range r.PostForm["term"] {
		p.picked[id] = true
	}
	// A field the form did not send keeps its stored value (a script posting
	// only the title must not wipe the body).
	b := blogBodyFrom(prev)
	field := func(name string, dst *string) {
		if _, ok := r.PostForm[name]; ok {
			*dst = r.PostFormValue(name)
		}
	}
	field("content", &b.Content)
	field("excerpt", &b.Excerpt)
	field("featured_image", &b.Featured)
	field("seo_keyword", &b.Keyword)
	if r.PostFormValue("_seo_llms") == "1" { // the form's marker: an unticked box sends nothing
		b.InLLMs = r.PostFormValue("seo_llms") == "true"
	}
	if r.PostFormValue("_seo_crawler") == "1" { // the panel's marker: an unticked switch sends nothing
		b.CrawlerVersion = r.PostFormValue("seo_crawler") == "true"
	}
	// The type's own fields: a field the form did not send keeps its stored value (Decode's untouched).
	if schema, ok, err := typeFieldsSchema(sc); err == nil && ok {
		p.attrs, p.errs = schemaform.Decode(schema, r.PostForm, prev, a.attrFormOptions(r, nil, ""))
	}
	b.mergeBlog(p.attrs)
	b.mergeSEO(p.attrs)
	if r.PostFormValue("_access") == "1" { // the card's marker: sent only when the provider's options were shown
		mergeAccess(p.attrs, r.PostFormValue("access_level"), r.PostForm["access_tiers"])
	}
	p.f.SEO.keepUnpostedSchema(r, prev)
	p.f.SEO.keepUnpostedRobots(r, prev)
	p.f.SEO.keepUnpostedSitemap(r, prev)
	p.f.SEO.keepUnpostedCrumbs(r, prev)
	p.f.SEO.merge(p.attrs)
	p.f.SEO.mergeSchema(p.attrs)
	p.f.SEO.mergeRobots(p.attrs)
	p.f.SEO.mergeSitemap(p.attrs)
	p.f.SEO.mergeCrumbs(p.attrs)
	return p, b
}

// ---- rendering -------------------------------------------------------------------

func slugifyName(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// panelFor builds the SEO and AEO panel for the draft in p.
func (a *Admin) panelFor(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, p *posted, b blogBody) seoPanel {
	in := seoInput{
		Title: p.f.Name, MetaTitle: p.f.SEO.Title, MetaTitleExact: p.f.SEO.TitleExact, MetaDescription: p.f.SEO.Description, Slug: p.f.Slug, Excerpt: b.Excerpt, Content: b.Content,
		Keyword: b.Keyword, Canonical: p.f.SEO.Canonical, InLLMs: b.InLLMs,
		OGTitle: p.f.SEO.OGTitle, OGDescription: p.f.SEO.OGDescription, OGImage: p.f.SEO.OGImage, Social: true, Published: e.Status == entity.StatusPublished,
		SchemaType: p.f.SEO.SchemaType, CustomJSONLD: p.f.SEO.CustomJSONLD,
		JSONLDWebPage: p.f.SEO.JSONLDWebPage, JSONLDBreadcrumb: p.f.SEO.JSONLDBreadcrumb,
	}
	if a.deps.BaseURL != nil {
		in.BaseURL = a.deps.BaseURL(r)
	}
	if a.deps.Content.PublicPath != nil {
		ee := *e
		ee.Schema, ee.Name, ee.Slug = sc, p.f.Name, p.f.Slug
		in.Path = a.deps.Content.PublicPath(r.Context(), &ee)
	}
	if in.Path == "" {
		in.Path = "/" + p.f.Slug
	}
	a.withSEOSettings(r, &in, sc.Slug)
	if e != nil {
		a.markHome(r.Context(), &in, e.ID)
	}
	l := a.requestLocalizer(r)
	panel := buildPanel(l, in, draftNounT(l, sc))
	panel.withSchemaFields(sc, in)
	panel.JSONLD, panel.JSONLDType = a.jsonLDPreview(e, sc, p, in)
	return panel
}

// jsonLDPreview builds the document with the generator the public page uses,
// including the FAQPage the FAQ blocks add.
func (a *Admin) jsonLDPreview(e *entity.Entity, sc *entity.EntitySchema, p *posted, in seoInput) (string, string) {
	raw, err := jsonx.Marshal(p.attrs)
	if err != nil {
		return "", ""
	}
	ee := *e
	ee.Schema, ee.Name, ee.Slug, ee.Attributes = sc, p.f.Name, p.f.Slug, raw
	// The same FAQ switch the public page honours.
	var faq []entity.FAQItem
	if st, _ := sc.URLSettings(); st.FAQEnabled() {
		faq = entity.ExtractFAQItems(in.Content)
	}
	doc, err := entity.GenerateJSONLDWithFAQ(&ee, in.BaseURL, faq)
	if err != nil || doc == nil {
		return "", ""
	}
	var types []string
	add := func(m map[string]any) {
		if t, ok := m["@type"].(string); ok {
			types = append(types, t)
		}
	}
	if graph, ok := doc["@graph"].([]map[string]any); ok {
		for _, g := range graph {
			add(g)
		}
	} else {
		add(doc)
	}
	pretty, err := jsonx.Indent(doc)
	if err != nil {
		return "", ""
	}
	text := string(pretty)
	// The custom block is its own script after the generated one.
	for _, extra := range entity.CustomJSONLDDocs(raw) {
		if b, err := jsonx.IndentValue(extra); err == nil {
			text += "\n\n" + string(b)
		}
	}
	return text, strings.Join(types, " + ")
}

// crawlers is the AI-crawler card of a published post (nil otherwise).
func (a *Admin) crawlers(ctx context.Context, e *entity.Entity) *crawlerCard {
	c := a.deps.Content
	if c.Crawlers == nil || e.Status != entity.StatusPublished {
		return nil
	}
	reg := a.deps.Growth.AgentRegistry
	if reg == nil {
		reg = agents.Default()
	}
	var list []agents.Agent
	var ids []string
	for _, ag := range reg.Agents {
		if ag.Purpose.IsAI() && len(ag.UA) > 0 {
			list = append(list, ag)
			ids = append(ids, ag.ID)
		}
	}
	loc := a.siteLocation(ctx)
	d, err := c.Crawlers.EntityActivity(ctx, e.ID, ids, time.Now().UTC().Truncate(24*time.Hour))
	if err != nil {
		a.logger().Error("blog editor: crawler activity failed", "err", err)
		return &crawlerCard{Error: true}
	}
	card := &crawlerCard{Fetch7d: d.UserFetch7d, Fetch30d: d.UserFetch30d, Tracked: d.TrackingFrom != nil}
	if d.FirstAt != nil && d.PublishedAt != nil && d.TrackingFrom != nil && !d.PublishedAt.Before(*d.TrackingFrom) {
		card.FirstCrawl = fmtDateTime(d.FirstAt.In(loc))
	}
	for _, ag := range list {
		lf, ok := d.Last[ag.ID]
		if !ok {
			continue
		}
		row := crawlerRow{Name: ag.Name, Operator: ag.Operator, Last: fmtDateTime(lf.At.In(loc))}
		if lf.Status != nil {
			row.Status = strconv.Itoa(*lf.Status)
		}
		card.Rows = append(card.Rows, row)
	}
	sort.Slice(card.Rows, func(i, j int) bool { return card.Rows[i].Name < card.Rows[j].Name })
	return card
}

// buildBlog assembles the page's view data. version is the version the draft is
// based on.
func (a *Admin) buildBlog(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, p *posted, b blogBody, version int) *blogData {
	return a.buildBlogView(r, e, sc, p, b, version, true)
}

// buildBlogView is buildBlog; full=false builds only what the panel fragment
// shows (the checks), skipping the author, term and crawler queries.
func (a *Admin) buildBlogView(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, p *posted, b blogBody, version int, full bool) *blogData {
	l := a.requestLocalizer(r)
	f := p.f
	f.ID, f.Version = e.ID.String(), version
	if f.Status == "" {
		f.Status = string(e.Status)
	}
	if f.Schedule == "" && e.Status == entity.StatusScheduled && e.PublishedAt != nil {
		f.Schedule = e.PublishedAt.In(a.siteLocation(r.Context())).Format(scheduleLayout)
	}
	authorID := p.authorID
	if p.authorID == "" && r.Method == http.MethodGet {
		authorID = bylineValue(e)
	}
	if full {
		if !f.reviewDone {
			f.Review, f.reviewDone = a.reviewStateFor(r.Context(), e), true
		}
		a.fill(r, f, sc, e, "", authorID, p.picked)
	}
	f.ShowParent = false
	f.ContentDir = a.entryDir(r, f, e, sc)
	d := &blogData{entityForm: f, Content: b.Content, Excerpt: b.Excerpt, Featured: b.Featured, Keyword: b.Keyword, InLLMs: b.InLLMs,
		Published: e.Status == entity.StatusPublished, CanPreview: a.deps.Content.Preview != nil}
	d.CrawlerVersion = b.CrawlerVersion
	if entity.CrawlerVersionOn(e.Attributes) && a.deps.CrawlerSheet != nil {
		d.CrawlerPreview = a.adminPath + "/entities/" + f.ID + "/edit/crawler-sheet"
	}
	fields, hasFields, err := typeFieldsSchema(sc)
	if err != nil {
		a.logger().Error("post editor type fields failed", "schema", sc.Slug, "err", err)
		hasFields = false
	}
	if full && hasFields {
		if html, err := schemaform.Render(fields, p.attrs, a.attrFormOptions(r, p.errs, f.ContentDir)); err != nil {
			a.logger().Error("post editor type fields failed", "schema", sc.Slug, "err", err)
			hasFields = false
		} else {
			d.Fields, d.FieldsTitle = html, detailsTitleT(l, sc)
		}
	}
	// Validation errors on attributes this view has no field for (errors on the type's own fields show inline).
	paths := make([]string, 0, len(p.errs))
	for path := range p.errs {
		if hasFields && full && slices.Contains(topPropertyNames(fields), strings.SplitN(path, ".", 2)[0]) {
			continue
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		d.Summary = append(d.Summary, ui.FieldError{ID: strings.ReplaceAll(path, ".", "-"), Label: schemaform.Humanize(path), Message: sentence(p.errs[path][0])})
	}
	d.Noun = draftNounT(l, sc)
	d.SchemaName, d.ListHref = sc.Name+"s", a.adminPath+"/entities?type="+url.QueryEscape(sc.Slug)
	d.VersionsHref, d.DetailsHref = a.adminPath+"/entities/"+f.ID+"/versions", a.adminPath+"/entities/"+f.ID
	d.DuplicateHref = a.duplicateHref(r, sc, f.ID)
	d.ShareHref = a.shareHrefFor(f.ID, string(e.Status))
	d.StatusBadge = statusBadge(l, e.Status)
	if d.Ownership = a.ownershipPanel(r, e); d.Ownership != nil {
		d.Ownership.CardID = "be-own"
	}
	if d.Comments = a.commentsPanel(r, f.ID); d.Comments != nil {
		d.Comments.CardID = "be-comments"
	}
	d.Usage = a.usagePanel(r, e, "be-usage")
	d.BranchLive = a.branchLivePanel(r, e)
	d.DeleteConfirm = withUsage(l, d.Usage, l.T(msgEntitiesDeleteConfirm, a.trashDays(r.Context())))
	if !e.UpdatedAt.IsZero() {
		d.UpdatedAt = fmtDateTime(e.UpdatedAt.In(a.siteLocation(r.Context())))
	}
	if e.UpdatedBy != nil && a.deps.Users != nil {
		if usr, err := a.deps.Users.GetByID(r.Context(), *e.UpdatedBy); err == nil {
			d.EditedBy = displayName(usr)
		}
	}
	d.SlugAuto = neverPublished(e) && (f.Slug == "" || strings.HasPrefix(f.Slug, "untitled-") || f.Slug == slugifyName(e.Name))
	d.Panel = a.panelFor(r, e, sc, p, b)
	if full {
		d.Access = a.accessPanelFor(r.Context(), l, p.attrs)
	}
	if a.deps.BaseURL != nil {
		if u, err := url.Parse(a.deps.BaseURL(r)); err == nil {
			d.SiteHost = u.Hostname()
		}
	}
	if raw, err := jsonx.Marshal(entity.EmbedProviders()); err == nil {
		d.EmbedProviders = string(raw)
	}
	if full {
		d.Crawlers = a.crawlers(r.Context(), e)
	}
	e.Schema = sc
	d.AsideTabs = []asideTab{{ID: "be-tab-post", Controls: "be-tabpanel-post", Label: l.T(msgBlogTabPost), Active: true}, {ID: "be-tab-seo", Controls: "be-tabpanel-seo", Label: l.T(msgBlogTabSEO)}}
	if set, ok := a.multiLocale(r.Context()); ok && full {
		if tp, err := a.translationsPanel(r.Context(), r, e, set); err != nil {
			a.logger().Error("translations panel failed", "entity", e.ID, "err", err)
			d.Translations = &translationsPanelData{Err: l.T(msgTranslationsLoadFail)}
			if r.Method != http.MethodPost {
				d.Translations.RetryURL = a.adminPath + "/entities/" + e.ID.String() + "/edit"
			}
			d.AsideTabs = append(d.AsideTabs, asideTab{ID: "be-tab-translations", Controls: "be-tabpanel-translations", Label: l.T(msgEntitiesTabTranslations)})
		} else if tp != nil {
			d.Translations = tp
			d.AsideTabs = append(d.AsideTabs, asideTab{ID: "be-tab-translations", Controls: "be-tabpanel-translations", Label: l.T(msgEntitiesTabTranslations)})
		}
	}
	if a.deps.Content.PublicPath != nil && e.Status == entity.StatusPublished {
		if pth := a.deps.Content.PublicPath(r.Context(), e); pth != "" {
			d.ViewHref = pth
		}
	}
	return d
}

func (a *Admin) renderBlog(w http.ResponseWriter, r *http.Request, status int, d *blogData) {
	l := a.requestLocalizer(r)
	// token labels are schema.org type names, not translated
	for _, k := range []struct{ id, label, token string }{{"name", msgEntitiesTitle, ""}, {"slug", msgEntitiesSlug, ""}, {"status", msgEntitiesStatus, ""}, {"schedule", msgEntitiesPublishDate, ""}, {"access", msgBlogAccessTitle, ""}, {"new_term_name", msgEntitiesNewTerm, ""}, {"seo_title", msgSEOTitle, ""}, {"seo_title_exact", msgSEOTitleExactShort, ""}, {"seo_description", msgSEODescription, ""}, {"seo_canonical", msgSEOCanonicalURL, ""}, {"seo_og_image", msgSEOSocialImage, ""}, {"seo_og_title", msgSEOSocialTitle, ""}, {"seo_og_description", msgSEOSocialDesc, ""}, {"seo_schema_type", msgSEOSchemaType, ""}, {"seo_custom_jsonld", msgSEOCustomJSONLD, ""}, {"seo_jsonld_webpage", "", "WebPage"}, {"seo_jsonld_breadcrumb", "", "BreadcrumbList"}, {"seo_max_snippet", msgSEOMaxSnippet, ""}, {"seo_max_image_preview", msgSEOMaxImagePreview, ""}} {
		if m := d.Errors[k.id]; m != "" {
			label := k.token
			if k.label != "" {
				label = l.T(k.label)
			}
			d.Summary = append(d.Summary, ui.FieldError{ID: k.id, Label: label, Message: m})
		}
	}
	v := a.newViewT(w, r, msgBlogWrite, i18n.A("name", d.Name))
	v.Data = d
	v.Width = "full"
	a.Render(w, r, status, "entities/blogedit", v)
}

// handleBlogEditor is GET /admin/entities/{id}/edit for post types.
func (a *Admin) handleBlogEditor(w http.ResponseWriter, r *http.Request, e *entity.Entity, sc *entity.EntitySchema) {
	rs := a.reviewStateFor(r.Context(), e)
	e = withPendingChange(e, rs) // the requester edits their own waiting change
	attrs := attrsMap(e.Attributes)
	p := &posted{picked: map[string]bool{}, attrs: attrs, f: &entityForm{Name: e.Name, Slug: e.Slug, Status: string(e.Status), SEO: seoFrom(attrs), Errors: map[string]string{}, Review: rs, reviewDone: true}}
	if c := a.deps.Content; c.Terms != nil {
		if ts, err := c.Terms.ListTermsForEntity(r.Context(), e.ID); err == nil {
			for _, t := range ts {
				p.picked[t.ID.String()] = true
			}
		}
	}
	d := a.buildBlog(r, e, sc, p, blogBodyFrom(attrs), e.Version)
	d.RecoveryScript = a.blogRecoveryScript(r, e.ID)
	a.renderBlog(w, r, http.StatusOK, d)
}

// handleBlogSave is POST /admin/entities/{id}/edit for post types.
func (a *Admin) handleBlogSave(w http.ResponseWriter, r *http.Request, e *entity.Entity, sc *entity.EntitySchema) {
	c := a.deps.Content
	p, b := a.readBlogForm(r, sc, attrsMap(e.Attributes))
	op := r.PostFormValue("_op")
	switch {
	case op == "publish" && e.Status == entity.StatusScheduled && a.deps.Review != nil && a.deps.Review.Plan(r.Context(), e):
		// With review on, "Send for review" on a scheduled post sends the content
		// change and keeps the schedule; it is not a status change.
		p.f.Status = string(e.Status)
	case op == "publish":
		p.f.Status = string(entity.StatusPublished)
	case r.PostFormValue("status") == "":
		p.f.Status = string(e.Status)
	}
	posted, _ := strconv.Atoi(r.PostFormValue("version"))
	render := func(status int, conflict bool) {
		d := a.buildBlog(r, e, sc, p, b, posted)
		if conflict {
			d.Version = e.Version
			d.Conflict = staleMessageT(a.requestLocalizer(r), posted, e.Version)
		}
		a.renderBlog(w, r, status, d)
	}
	if schemaform.Structural(r.PostForm) { // Add/Remove/Move on a repeater re-renders; it never saves
		render(http.StatusOK, false)
		return
	}
	mirrorTitle(sc, p.attrs, p.f.Name)
	a.validateEntityForm(r, p, sc, e)
	if len(p.f.Errors) > 0 || len(p.errs) > 0 {
		render(http.StatusUnprocessableEntity, false)
		return
	}
	if posted != e.Version {
		render(http.StatusConflict, true)
		return
	}
	if msg := a.heldExtras(r, p, e, sc); msg != "" {
		p.f.Errors["status"] = msg
		render(http.StatusUnprocessableEntity, false)
		return
	}
	raw, _ := jsonx.Marshal(p.attrs)
	if err := entity.CheckAccessAttrs(raw); err != nil {
		p.f.Errors["access"] = sentence(err.Error())
		render(http.StatusUnprocessableEntity, false)
		return
	}
	summary := "Updated in the blog editor"
	in := &entity.UpdateEntityInput{Name: &p.f.Name, Attributes: (*jsontext.Value)(&raw), ChangeSummary: &summary}
	if p.f.Slug != "" {
		in.Slug = &p.f.Slug
	}
	// A slug that follows the title keeps following it on a full save too, not only on
	// autosave: the field in the form may still show the address the draft was made with.
	if r.PostFormValue("slug_auto") == "1" && neverPublished(e) {
		if slug := slugifyName(p.f.Name); slug != "" {
			in.Slug = &slug
		}
	}
	a.resolveAuthor(r, sc, p).apply(in)
	updated, err := c.Entities.UpdateEntity(a.entityAuditCtx(r, map[string]any{"schema": sc.Slug}), e.ID, actorID(r), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.errorBackT(w, r, http.StatusNotFound, msgEntitiesNotFound, msgEntitiesNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
			return
		}
		if a.entityFormError(r, p.f, err) { // a refusal keeps the typed input and the recovery copy
			render(http.StatusUnprocessableEntity, false)
			return
		}
		if a.sentForReviewAt(w, r, a.adminPath+"/entities/"+e.ID.String()+"/edit", err) {
			a.dropRecovery(r.Context(), actorID(r), e.ID)
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		a.serverErrorT(w, r, msgBlogSaveFail, err)
		return
	}
	updated.PublishedAt = e.PublishedAt
	a.dropRecovery(r.Context(), actorID(r), e.ID)
	msg, kind := a.T(r, msgEntitiesSaved), "success"
	switch {
	case e.Status == entity.StatusPublished && p.f.Status == string(entity.StatusPublished):
		msg = a.T(r, msgEntitiesSaveUpdated)
	case op == "publish" && e.Status != entity.StatusPublished:
		msg = a.T(r, msgEntitiesSavedPublished)
	}
	if notes := a.afterSave(r, p, updated, sc, e.Status); len(notes) > 0 {
		msg, kind = a.T(r, msgEntitiesSaved)+" "+notes.String(), notes.saveKind()
	}
	if updated.TookOwnership {
		msg += " " + a.tookOverNote(r, e.ID)
	}
	a.SetFlash(w, r, kind, msg)
	Redirect(w, r, a.adminPath+"/entities/"+e.ID.String()+"/edit")
}

// ---- autosave -----------------------------------------------------------------------

type autosaveReply struct {
	OK       bool   `json:"ok"`
	Version  int    `json:"version"`
	SavedAt  string `json:"saved_at,omitempty"`
	Conflict bool   `json:"conflict,omitzero"`
	Error    string `json:"error,omitempty"`
}

// handleBlogAutosave saves the text of a draft in the background: title, body,
// excerpt and featured image, checked against the version the browser holds
// (409 with the current version when somebody else saved). Published and
// scheduled posts are never touched here: they change only on "Update", and the
// server keeps a recovery copy per user instead (recovery_handlers.go).
func (a *Admin) handleBlogAutosave(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	reply := func(status int, v autosaveReply) { a.writeJSON(w, status, v) }
	id, ok := uuidParam(r, "id")
	c := a.deps.Content
	if !ok || c.Entities == nil {
		reply(http.StatusNotFound, autosaveReply{Error: l.T(msgBlogAutosaveNoPost)})
		return
	}
	e, err := c.Entities.GetEntity(r.Context(), id)
	if err != nil {
		reply(http.StatusNotFound, autosaveReply{Error: l.T(msgBlogAutosaveNoPost)})
		return
	}
	sc := e.Schema
	if sc == nil {
		if sc, err = c.Entities.GetSchema(r.Context(), e.SchemaID); err != nil {
			reply(http.StatusInternalServerError, autosaveReply{Error: l.T(msgBlogAutosaveTypeFail)})
			return
		}
	}
	if !blogEditorFor(sc) {
		reply(http.StatusNotFound, autosaveReply{Error: l.T(msgBlogAutosaveNotPost)})
		return
	}
	if e.Status != entity.StatusDraft {
		reply(http.StatusConflict, autosaveReply{Version: e.Version, Error: l.T(msgBlogAutosaveDraftsOnly)})
		return
	}
	_ = r.ParseForm()
	if posted, _ := strconv.Atoi(r.PostFormValue("version")); posted != e.Version {
		reply(http.StatusConflict, autosaveReply{Conflict: true, Version: e.Version, Error: staleMessageT(l, posted, e.Version)})
		return
	}
	attrs := attrsMap(e.Attributes)
	b := blogBodyFrom(attrs)
	// A field the request did not send keeps its stored value, as in readBlogForm.
	for name, dst := range map[string]*string{"content": &b.Content, "excerpt": &b.Excerpt, "featured_image": &b.Featured} {
		if _, ok := r.PostForm[name]; ok {
			*dst = r.PostFormValue(name)
		}
	}
	b.mergeBlog(attrs)
	name := strings.TrimSpace(r.PostFormValue("name"))
	if len([]rune(name)) <= 255 {
		mirrorTitle(sc, attrs, name)
	}
	raw, _ := jsonx.Marshal(attrs)
	summary := entity.AutosaveSummary
	in := &entity.UpdateEntityInput{Attributes: (*jsontext.Value)(&raw), ChangeSummary: &summary, Autosave: true}
	if name != "" && len([]rune(name)) <= 255 {
		in.Name = &name
		// A slug that follows the title keeps following it: the form says so
		// until the writer edits the slug by hand.
		if r.PostFormValue("slug_auto") == "1" && neverPublished(e) {
			if slug := slugifyName(name); slug != "" {
				in.Slug = &slug
			}
		}
	}
	// Autosave is not audited: it runs on every pause in typing. Only the explicit
	// save in handleBlogSave writes an audit row, and the one autosave that takes
	// a plugin's page over (it happens once per page).
	updated, err := c.Entities.UpdateEntity(r.Context(), e.ID, actorID(r), in)
	if err != nil {
		if errors.Is(err, entity.ErrSlugAlreadyExists) && in.Slug != nil {
			// The title's slug is taken: save the text without it.
			in.Slug = nil
			updated, err = c.Entities.UpdateEntity(r.Context(), e.ID, actorID(r), in)
		}
	}
	if err != nil {
		if _, msg, ok := a.branchAnswer(r, err); ok {
			reply(http.StatusConflict, autosaveReply{Conflict: errors.Is(err, changeset.ErrBranchStale), Version: e.Version, Error: msg})
			return
		}
		if errors.Is(err, entity.ErrNotAllowed) {
			reply(http.StatusForbidden, autosaveReply{Version: e.Version, Error: notAllowedSentence(l, err)})
			return
		}
		if errors.Is(err, entity.ErrValidationFailed) || errors.Is(err, entity.ErrRejectedByPlugin) {
			reply(http.StatusUnprocessableEntity, autosaveReply{Version: e.Version, Error: sentence(err.Error())})
			return
		}
		a.logger().Error("blog autosave failed", "err", err)
		reply(http.StatusInternalServerError, autosaveReply{Version: e.Version, Error: l.T(msgBlogAutosaveFail)})
		return
	}
	if updated.TookOwnership {
		a.auditEntity(r, auditEntityTakeOver, e.ID, updated, map[string]any{"schema": sc.Slug, "autosave": true})
	}
	reply(http.StatusOK, autosaveReply{OK: true, Version: updated.Version, SavedAt: time.Now().UTC().Format(time.RFC3339)})
}

// handleBlogAnalyze answers the SEO and AEO panel for the draft as posted.
func (a *Admin) handleBlogAnalyze(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	if !blogEditorFor(sc) {
		a.errorBackT(w, r, http.StatusNotFound, msgBlogPostNotFound, msgBlogPostNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
		return
	}
	p, b := a.readBlogForm(r, sc, attrsMap(e.Attributes))
	d := a.buildBlogView(r, e, sc, p, b, e.Version, false)
	v := a.newViewT(w, r, msgSEOViewSearchAnswer)
	v.Data = d
	a.Render(w, r, http.StatusOK, "entities/seopanel", v)
}

// blogPreviewRequest is the render-preview body for the writing view's draft.
func (a *Admin) blogPreviewRequest(r *http.Request, e *entity.Entity, sc *entity.EntitySchema) ([]byte, error) {
	p, _ := a.readBlogForm(r, sc, attrsMap(e.Attributes))
	attrs := p.attrs
	attrs["name"] = p.f.Name
	raw, err := jsonx.Marshal(attrs)
	if err != nil {
		return nil, err
	}
	// The draft is sanitised like stored content, so the preview shows what the
	// public page would and runs nothing the sanitiser would drop.
	if raw, err = entity.SanitizeAttributesAgainst(raw, nil); err != nil {
		return nil, err
	}
	req := map[string]any{"entity_id": e.ID.String(), "schema": sc.Slug, "attributes": jsontext.Value(raw)}
	if a.deps.Content.PublicPath != nil && e.Status == entity.StatusPublished {
		e.Schema = sc
		if pth := a.deps.Content.PublicPath(r.Context(), e); pth != "" {
			req["path"] = pth
		}
	}
	return jsonx.Marshal(req)
}

// neverPublished is true while an address may still follow the title: a live or
// once-live entity keeps its slug, since changing it breaks links.
func neverPublished(e *entity.Entity) bool {
	return e.Status == entity.StatusDraft && e.PublishedAt == nil
}

// postOwnedKeys are the attributes the post editor edits in its own controls; legacyPostKeys are the
// built-in post type's extra keys, which the post editor has never shown (the byline and terms cards own them).
var (
	postOwnedKeys  = []string{"title", "content", "excerpt", "featured_image", "access"}
	legacyPostKeys = []string{"tags", "author", "series", "series_part", "series_slug", "series_total"}
)

// typeFieldsSchema is sc's schema without the keys the post editor owns; ok is false when nothing is left.
func typeFieldsSchema(sc *entity.EntitySchema) (schema jsontext.Value, ok bool, err error) {
	schema, err = schemaform.WithoutProperties(sc.Schema, slices.Concat(postOwnedKeys, legacyPostKeys, seoKeys, seoSchemaKeys, seoSitemapKeys, seoCrumbKeys)...)
	if err != nil {
		return nil, false, err
	}
	return schema, len(schemaform.TopFields(schema)) > 0, nil
}

// detailsTitleT names the type's own fields card in l's language: "Episode details".
// A type named in the plural ("Episodes") is named in the singular, as the card
// describes one entry.
func detailsTitleT(l i18n.Localizer, sc *entity.EntitySchema) string {
	name := strings.TrimSpace(sc.Name)
	if strings.HasSuffix(name, "s") && !strings.HasSuffix(name, "ss") && len(name) > 1 {
		name = strings.TrimSuffix(name, "s")
	}
	return l.T(msgBlogDetailsTitle, i18n.A("name", name))
}

// detailsTitle is detailsTitleT in English.
func detailsTitle(sc *entity.EntitySchema) string { return detailsTitleT(adminEnglish(), sc) }

// topPropertyNames lists the top-level property names of schema.
func topPropertyNames(schema jsontext.Value) []string {
	var names []string
	for _, f := range schemaform.TopFields(schema) {
		names = append(names, f.Key)
	}
	return names
}
