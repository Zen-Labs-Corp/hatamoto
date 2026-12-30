package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/seopanel"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/urlpattern"
)

// Admin text of the entity editor's Go-built words (options, helps, titles,
// crumbs, tabs, header actions, the new-entity pages and the error pages).
// The template words live in text_entities.go.
var (
	msgEntitiesNotFound     = i18n.AM("admin.entities.not_found", "Entity not found")
	msgEntitiesNotFoundBody = i18n.AM("admin.entities.not_found_body", "That entity does not exist or was deleted.")
	msgEntitiesBack         = i18n.AM("admin.entities.back", "Back to entities")
	msgEntitiesUnavailable  = i18n.AM("admin.entities.unavailable", "Content is not available on this server.")
	msgEntitiesLoad         = i18n.AM("admin.entities.load", "The entity could not be loaded.")
	msgEntitiesFormBuild    = i18n.AM("admin.entities.form_build", "The form for this entity type could not be built.")

	msgEntitiesLocaleHelp      = i18n.AM("admin.entities.locale_help", "Changing it moves this page to another locale's address space.")
	msgEntitiesStatusDraft     = i18n.AM("admin.entities.status_draft", "Draft")
	msgEntitiesStatusPublished = i18n.AM("admin.entities.status_published", "Published")
	msgEntitiesStatusScheduled = i18n.AM("admin.entities.status_scheduled", "Scheduled")
	msgEntitiesStatusArchived  = i18n.AM("admin.entities.status_archived", "Archived")
	msgEntitiesStatusHelpHide  = i18n.AM("admin.entities.status_help_hidden", "An editor or reviewer publishes drafts.")
	msgEntitiesStatusHelpRev   = i18n.AM("admin.entities.status_help_review", "Publishing sends this entry for review.")
	msgEntitiesLocaleShared    = i18n.AM("admin.entities.locale_shared", "All languages (shared)")
	msgEntitiesLocaleNewHelp   = i18n.AM("admin.entities.locale_new_help", "Choose one language, or share the entry across all of them.")
	msgEntitiesAuthorNone      = i18n.AM("admin.entities.author_none", "No author")
	msgEntitiesAuthorOrg       = i18n.AM("admin.entities.author_org", "Site organisation")
	msgEntitiesParentNone      = i18n.AM("admin.entities.parent_none", "No parent (top level)")
	msgEntitiesParentCurrent   = i18n.AM("admin.entities.parent_current", "Current parent")
	msgSEOPrimaryAuto          = i18n.AM("admin.seo.primary_auto", "Automatic (first category)")

	msgEntitiesSubtitleVersion = i18n.AM("admin.entities.subtitle_version", "{type} · version {n}")
	msgEntitiesViewOnSite      = i18n.AM("admin.entities.view_on_site", "View on site")
	msgEntitiesVisualEditor    = i18n.AM("admin.entities.visual_editor", "Visual editor")
	msgEntitiesSharePreview    = i18n.AM("admin.entities.share_preview", "Share preview")
	msgEntitiesShareHint       = i18n.AM("admin.entities.share_hint", "Make a link to this draft")
	msgEntitiesDuplicate       = i18n.AM("admin.entities.duplicate", "Duplicate")
	msgEntitiesDuplicateHint   = i18n.AM("admin.entities.duplicate_hint", "Copy into a new draft")
	msgEntitiesNewNamed        = i18n.AM("admin.entities.new_named", "New {type}")
	msgEntitiesEditTitle       = i18n.AM("admin.entities.edit_title", "Edit entity")
	msgEntitiesCrumbNew        = i18n.AM("admin.entities.crumb_new", "New")

	msgEntitiesNounPage   = i18n.AM("admin.entities.noun_page", "page")
	msgEntitiesNounBlock  = i18n.AM("admin.entities.noun_block", "block")
	msgEntitiesNounPost   = i18n.AM("admin.entities.noun_post", "post")
	msgEntitiesCreateType = i18n.AM("admin.entities.create_type", "Create an entity type")

	msgEntitiesDeleteConfirm = i18n.AM("admin.entities.delete_confirm", "This entity and its version history will be deleted. This cannot be undone.")

	msgEntitiesTabDetails           = i18n.AM("admin.entities.tab_details", "Details")
	msgEntitiesTabVersions          = i18n.AM("admin.entities.tab_versions", "Versions")
	msgEntitiesTabTranslations      = i18n.AM("admin.entities.tab_translations", "Translations")
	msgEntitiesTabTranslationsCount = i18n.AM("admin.entities.tab_translations_count", "Translations {have}/{total}")
)

// Admin text of the flash after a create or a save and of its notes.
var (
	msgEntitiesCreated        = i18n.AM("admin.entities.created", "Entity created.")
	msgEntitiesSaved          = i18n.AM("admin.entities.saved", "Saved.")
	msgEntitiesAuthorNote     = i18n.AM("admin.entities.author_note", "The new author could not be created, so the author was left as it was.")
	msgEntitiesTermsOwnerOnly = i18n.AM("admin.entities.terms_owner_only", "Only owners can create terms.")
	msgEntitiesTermExists     = i18n.AM("admin.entities.term_exists", "The term “{name}” already exists: tick it in the list.")
	msgEntitiesTermCreateFail = i18n.AM("admin.entities.term_create_fail", "The new term could not be created.")
	msgEntitiesTermsSaveFail  = i18n.AM("admin.entities.terms_save_fail", "The terms could not be saved.")
	msgEntitiesStatusSetFail  = i18n.AM("admin.entities.status_set_fail", "The status could not be set: {reason}")
)

// Admin text of the entity editor's validation messages and the error summary
// labels. The SEO labels and messages are reused by the SEO panel.
var (
	msgEntitiesLocaleLoad      = i18n.AM("admin.entities.locale_load", "The site languages could not be loaded.")
	msgEntitiesLocaleChoose    = i18n.AM("admin.entities.locale_choose", "Choose one of the site languages.")
	msgEntitiesLocaleUnchecked = i18n.AM("admin.entities.locale_unchecked", "The translations could not be checked, so the locale was not changed.")
	msgEntitiesLocaleTaken     = i18n.AM("admin.entities.locale_taken", "Another copy of this page already uses that locale. Unlink it first.")
	msgEntitiesLocaleSlugTaken = i18n.AM("admin.entities.locale_slug_taken", "A page in that locale already uses this slug. Change the slug first.")
	msgEntitiesNameEmpty       = i18n.AM("admin.entities.name_empty", "Enter a name")
	msgEntitiesNameLong        = i18n.AM("admin.entities.name_long", "Use at most 255 characters")
	msgEntitiesStatusChoose    = i18n.AM("admin.entities.status_choose", "Choose a status")
	msgEntitiesSchemaInvalid   = i18n.AM("admin.entities.schema_invalid", "This entity type's schema is invalid.")
	msgEntitiesSlugTaken       = i18n.AM("admin.entities.slug_taken", "That slug is already used by another entity")
	msgEntitiesPickPublish     = i18n.AM("admin.entities.pick_publish", "Pick the date and time to publish")
	msgEntitiesTimeInvalid     = i18n.AM("admin.entities.time_invalid", "Enter a valid date and time")
	msgEntitiesTimeMissing     = i18n.AM("admin.entities.time_missing", "That time does not exist in {zone} (the clocks change then). Pick another")
	msgEntitiesTimePast        = i18n.AM("admin.entities.time_past", "Pick a time in the future")
	msgEntitiesUnpublishFirst  = i18n.AM("admin.entities.unpublish_first", "Pick the date and time to unpublish first")
	msgEntitiesUnpublishAfter  = i18n.AM("admin.entities.unpublish_after", "Pick a time after the publish time")
	msgEntitiesUnpublishPath   = i18n.AM("admin.entities.unpublish_path", "Use a path starting with / or a full https address")
	msgEntitiesUnknownType     = i18n.AM("admin.entities.unknown_type", "Unknown type")
	msgEntitiesUnknownTypeBody = i18n.AM("admin.entities.unknown_type_body", "Choose what kind of entity to create.")
	msgEntitiesCreateFail      = i18n.AM("admin.entities.create_fail", "The entity could not be created.")
	msgEntitiesSaveFail        = i18n.AM("admin.entities.save_fail", "The entity could not be saved.")
	msgEntitiesPublishDate     = i18n.AM("admin.entities.publish_date", "Publish date")

	msgSEOErrCrumbLong    = i18n.AM("admin.seo.err_crumb_long", "Use at most 120 characters")
	msgSEOErrPrimaryTerm  = i18n.AM("admin.seo.err_primary_term", "Choose one of this entry's terms")
	msgSEOErrMaxSnippet   = i18n.AM("admin.seo.err_max_snippet", "Enter a whole number, 0 or more, or -1 for no limit")
	msgSEOErrImagePreview = i18n.AM("admin.seo.err_image_preview", "Choose one of the listed sizes")
	msgSEOErrSchemaType   = i18n.AM("admin.seo.err_schema_type", "Choose one of the listed schema types")
	msgSEOErrNodeOption   = i18n.AM("admin.seo.err_node_option", "Choose one of the listed options")
	msgSEOErrTitleExact   = i18n.AM("admin.seo.err_title_exact", `"Use this title exactly" needs an SEO title; it was not saved.`)
	msgSEOErrCanonical    = i18n.AM("admin.seo.err_canonical", "Use a full address starting with https:// or a path starting with /")
	msgSEOTitle           = i18n.AM("admin.seo.title", "SEO title")
	msgSEOTitleExactShort = i18n.AM("admin.seo.title_exact_short", "Exact title")
	msgSEODescription     = i18n.AM("admin.seo.description", "SEO description")
	msgSEOCanonicalURL    = i18n.AM("admin.seo.canonical_url", "Canonical URL")
	msgSEOSocialImage     = i18n.AM("admin.seo.social_image", "Social image")
	msgSEOSocialTitle     = i18n.AM("admin.seo.social_title", "Social title")
	msgSEOSocialDesc      = i18n.AM("admin.seo.social_description", "Social description")
	msgSEOSchemaType      = i18n.AM("admin.seo.schema_type", "Schema type")
	msgSEOCustomJSONLD    = i18n.AM("admin.seo.custom_jsonld", "Custom JSON-LD")
	msgSEOMaxSnippet      = i18n.AM("admin.seo.max_snippet", "Max snippet")
	msgSEOMaxImagePreview = i18n.AM("admin.seo.max_image_preview", "Max image preview")
)

// seoKeys are the entity attributes the SEO panel edits (the keys the public
// site reads; meta_title_exact is the "use this title exactly as written"
// flag). They are removed from the attribute form so a field is shown once.
var seoKeys = []string{"meta_title", "meta_description", "canonical_url", "og_image", "og_title", "og_description", "no_index", "meta_title_exact"}

const (
	attrPrefix     = "attr."
	scheduleLayout = "2006-01-02T15:04"
)

// seoSchemaKeys are the entity attributes of the SEO panel's Schema tab: the
// per-entry schema type, one custom JSON-LD block and the two JSON-LD node
// switches ("on" or "off"; absent follows the schema). They are kept apart from
// seoKeys because only the entity and blog forms edit them; the builder's SEO
// drawer rewrites seoKeys and must leave these alone. Like seoKeys they are
// removed from the attribute form.
var seoSchemaKeys = []string{"schema_type", "custom_jsonld", "jsonld_webpage", "jsonld_breadcrumb"}

// seoSitemapKeys is the entity attribute of the Advanced tab's "Hide from
// sitemap" switch. Like seoSchemaKeys it stays out of seoKeys: the builder's
// SEO drawer rewrites seoKeys and would wipe it. It is removed from the
// attribute form.
var seoSitemapKeys = []string{"hide_from_sitemap"}

// seoCrumbKeys are the entity attributes of the Advanced tab's breadcrumb
// title and primary term. Like seoSitemapKeys they stay out of seoKeys (the
// builder drawer would wipe them) and out of the attribute form.
var seoCrumbKeys = []string{"breadcrumb_title", "primary_term"}

// maxCrumbTitle is the longest breadcrumb title, in characters.
const maxCrumbTitle = 120

type seoForm struct {
	Title, Description, Canonical, OGImage string
	OGTitle, OGDescription                 string
	NoIndex                                bool
	// TitleExact: Title is the whole <title>, no site suffix. Stored only with a title.
	TitleExact bool
	// SchemaType and CustomJSONLD are written by mergeSchema, not merge.
	SchemaType, CustomJSONLD string
	// JSONLDWebPage and JSONLDBreadcrumb are the tri-state node switches
	// ("", "on", "off"), written by mergeSchema.
	JSONLDWebPage, JSONLDBreadcrumb string
	// The robots directives of the Advanced tab, written by mergeRobots, not
	// merge. MaxSnippet is the typed text so a bad value can be shown again.
	NoFollow, NoArchive, NoSnippet bool
	MaxSnippet, MaxImagePreview    string
	robotsKept                     bool // the form carried no Advanced tab: seo.robots is left as stored
	// HideFromSitemap keeps the entry out of /sitemap.xml while it stays
	// indexable; written by mergeSitemap, not merge.
	HideFromSitemap bool
	// BreadcrumbTitle and PrimaryTerm (a term id) are written by mergeCrumbs,
	// not merge. PrimaryTerms are the picker's options, set by fill.
	BreadcrumbTitle, PrimaryTerm string
	PrimaryTerms                 []ui.Option
}

type termPick struct {
	ID, Name string
	Depth    int
	Checked  bool
}

// newTerm is a term the writer typed into a token input; it is created when the form is saved.
type newTerm struct{ Kind, Name string }

// newTermsFrom reads the repeated new_term fields ("kind:name"); a bare name is a tag.
func newTermsFrom(r *http.Request) []newTerm {
	var out []newTerm
	for _, raw := range r.PostForm["new_term"] {
		kind, name, ok := strings.Cut(raw, ":")
		if !ok {
			kind, name = taxonomy.KindTag, raw
		}
		if kind, name = strings.TrimSpace(kind), strings.TrimSpace(name); name != "" && kind != "" {
			out = append(out, newTerm{Kind: kind, Name: name})
		}
	}
	return out
}

type termGroup struct {
	Kind  string
	Terms []termPick
}

type entityForm struct {
	ContentDir     string           // dir attribute of the entry's text controls; empty when it matches the admin's
	Ownership      *ownershipPanel  // nil: no plugin imported the entity
	Comments       *commentsPanel   // nil: no comment service, switch off, or a new entity
	Usage          *usagePanel      // nil: no index, nothing uses the entry, or a new entity
	BranchLive     *branchLivePanel // nil: not on a branch, or the branch has no change to this entry
	DeleteConfirm  string           // the editor Delete button's confirmation; carries the usage sentence
	Parent         parentChoice
	UpdatedAt      string // when the entity was last saved, for the save indicator; empty on a new or re-rendered form
	ParentOrig     string // the parent when the form was opened; a save that posts it back leaves the parent alone
	New            bool
	ID, SchemaSlug string
	SchemaName     string
	Name, Slug     string
	Status         string
	IsPerson       bool // a person's visibility is its Public switch: no status or schedule
	StatusOptions  []ui.Option
	// HidePublish is true when the signed-in user may not publish this entry: no Published or Scheduled option and no
	// "Publish at" field. HideUnpublish hides the scheduled-unpublish fields likewise. StatusHelp says why. The zero
	// values are today's form (owners and editors).
	HidePublish, HideUnpublish bool
	StatusHelp                 string
	// Review is what the editor says about review (zero: review is off or nothing waits); reviewDone marks it computed.
	Review         reviewState
	reviewDone     bool
	Schedule, Zone string
	// UnpublishAt, UnpublishRedirect are the scheduled unpublish (site time, form layout);
	// UnpublishPosted is true when the form carried the fields.
	UnpublishAt, UnpublishRedirect string
	UnpublishPosted                bool
	ShowUnpublish                  bool
	// Locale is the entry's locale; LocaleOptions are the site's locales. ShowLocale
	// is false on a single-locale site and for a shared entry, which gets SharedNote.
	Locale               string
	LocaleOptions        []ui.Option
	LocaleHelp           string
	ShowLocale           bool
	SharedNote           bool
	ShowParent           bool
	ParentOptions        []ui.Option
	ShowAuthor           bool
	AuthorOptions        []ui.Option
	NewAuthor            string
	TermGroups           []termGroup
	ShowTerms            bool
	CanCreateTerm        bool
	NewTermName          string
	NewTerms             []newTerm // typed into the chips as "kind:name"; created on save
	NewTermKind          string
	KindOptions          []ui.Option
	SEO                  seoForm
	Attrs                template.HTML
	Errors               map[string]string
	Summary              []ui.FieldError
	Tabs                 []ui.Tab
	PublicURL, EditorURL string
	Version              int
	Actions              []ui.Button
	// Overflow is the header's More actions menu (Duplicate).
	Overflow []ui.Action
	Subtitle string
	// Panel is the shared SEO panel; AnalyzeURL is where it refreshes (empty on
	// a new entity, which has no address yet) and Noun what the entry is called.
	Panel      seoPanel
	AnalyzeURL string
	Noun       string
}

// fillLocale sets up the Locale select of an existing entry: only on a
// multi-locale site, never offering the shared locale. A shared entry gets a
// note instead of a select.
func (a *Admin) fillLocale(ctx context.Context, l i18n.Localizer, f *entityForm, self *entity.Entity) {
	cfg, err := a.loadSite(ctx)
	if err != nil {
		return
	}
	set := localeSetOf(cfg)
	if !set.Multi() {
		return
	}
	if self.Locale == entity.LocaleShared {
		f.SharedNote = true
		return
	}
	f.ShowLocale = true
	if f.Locale == "" {
		f.Locale = self.Locale
	}
	tags := set.Tags()
	if !slices.Contains(tags, self.Locale) { // a locale removed from the settings still shows as the current one
		tags = append(tags, self.Locale)
	}
	f.LocaleOptions = siteLocaleOptions(set, tags, f.Locale)
	f.LocaleHelp = l.T(msgEntitiesLocaleHelp)
}

// siteLocaleOptions lists tags as select options, marking selected.
func siteLocaleOptions(set *entity.LocaleSet, tags []string, selected string) []ui.Option {
	var out []ui.Option
	for _, tag := range tags {
		label := set.Name(tag)
		if label == "" {
			label = localeDisplayName(tag)
		}
		out = append(out, ui.Option{Value: tag, Label: label + " (" + tag + ")", Selected: tag == selected})
	}
	return out
}

// sharedChoiceLocales returns the site's locales when the New form of sc
// offers the shared option: the type is locale neutral and the site has
// several locales. Otherwise it returns nil and the form has no locale field.
func (a *Admin) sharedChoiceLocales(ctx context.Context, sc *entity.EntitySchema) *entity.LocaleSet {
	st, err := sc.URLSettings()
	if err != nil || !st.IsLocaleNeutral() {
		return nil
	}
	cfg, err := a.loadSite(ctx)
	if err != nil {
		return nil
	}
	if set := localeSetOf(cfg); set != nil && set.Multi() {
		return set
	}
	return nil
}

// validateLocale checks a typed locale change on an entry's Details form. A
// single-locale site and a shared entry have no select, so a posted value is
// ignored. Otherwise the locale must be one of the site's, never the shared one, and no other copy
// in the entry's translation group may already use it.
func (a *Admin) validateLocale(r *http.Request, f *entityForm, current *entity.Entity) {
	if f.Locale == "" || f.Locale == current.Locale {
		return
	}
	ctx := r.Context()
	l := a.requestLocalizer(r)
	cfg, err := a.loadSite(ctx)
	if err != nil {
		f.Errors["locale"] = l.T(msgEntitiesLocaleLoad)
		return
	}
	set := localeSetOf(cfg)
	if !set.Multi() || current.Locale == entity.LocaleShared {
		f.Locale = current.Locale // no select is shown: a posted value is ignored
		return
	}
	if !slices.Contains(set.Tags(), f.Locale) {
		f.Errors["locale"] = l.T(msgEntitiesLocaleChoose)
		return
	}
	g := a.deps.Content.Groups
	if g == nil {
		return
	}
	ms, err := g.Members(ctx, current.ID)
	if err != nil {
		f.Errors["locale"] = l.T(msgEntitiesLocaleUnchecked)
		return
	}
	for _, m := range ms {
		if m.ID != current.ID && m.Locale == f.Locale {
			f.Errors["locale"] = l.T(msgEntitiesLocaleTaken)
			return
		}
	}
}

// entityNotFound is the 404 of a missing entity.
func (a *Admin) entityNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgEntitiesNotFound, msgEntitiesNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
}

func (a *Admin) loadEntity(w http.ResponseWriter, r *http.Request) (*entity.Entity, *entity.EntitySchema, bool) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.entityNotFound(w, r)
		return nil, nil, false
	}
	e, err := c.Entities.GetEntity(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.entityNotFound(w, r)
		} else {
			a.serverErrorT(w, r, msgEntitiesLoad, err)
		}
		return nil, nil, false
	}
	sc := e.Schema
	if sc == nil {
		if sc, err = c.Entities.GetSchema(r.Context(), e.SchemaID); err != nil {
			a.serverErrorT(w, r, msgSchemasLoad, err)
			return nil, nil, false
		}
	}
	return e, sc, true
}

// schemaIsNested reports whether the schema's URL pattern uses {parent} or
// {path}, i.e. whether entities of it have a parent.
func schemaIsNested(sc *entity.EntitySchema) bool {
	st, err := sc.URLSettings()
	if err != nil || st.URLPattern == "" {
		return false
	}
	p, err := urlpattern.Parse(st.URLPattern)
	return err == nil && (p.HasParent() || p.HasPath())
}

func attrsMap(raw jsontext.Value) map[string]any {
	m := map[string]any{}
	if len(raw) > 0 {
		_ = jsonx.Unmarshal(raw, &m, jsonx.Stored)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// dropNoIndexRobots removes the noindex directive from attributes.seo.robots,
// keeping its other directives (and removing the key when none are left).
func dropNoIndexRobots(m map[string]any) {
	seo, _ := m["seo"].(map[string]any)
	if seo == nil {
		return
	}
	var keep []string
	for _, d := range strings.Split(str(seo, "robots"), ",") {
		if d = strings.TrimSpace(d); d != "" && !strings.EqualFold(d, "noindex") {
			keep = append(keep, d)
		}
	}
	if len(keep) > 0 {
		seo["robots"] = strings.Join(keep, ", ")
	} else {
		delete(seo, "robots")
	}
}

func seoFrom(m map[string]any) seoForm {
	f := seopanel.FromAttrs(m)
	return seoForm{Title: f.Title, Description: f.Description, Canonical: f.Canonical, OGImage: f.OGImage,
		OGTitle: f.OGTitle, OGDescription: f.OGDescription, NoIndex: f.NoIndex, TitleExact: f.TitleExact,
		SchemaType: f.SchemaType, CustomJSONLD: f.CustomJSONLD, HideFromSitemap: f.HideFromSitemap,
		JSONLDWebPage: str(m, "jsonld_webpage"), JSONLDBreadcrumb: str(m, "jsonld_breadcrumb"),
		BreadcrumbTitle: f.BreadcrumbTitle, PrimaryTerm: f.PrimaryTerm,
		NoFollow: f.NoFollow, NoArchive: f.NoArchive, NoSnippet: f.NoSnippet, MaxSnippet: f.MaxSnippet, MaxImagePreview: f.MaxImagePreview}
}

// mergeRobots writes the Advanced tab's directives into attributes.seo.robots.
// It runs after merge, which already added or removed noindex; every other
// token the field does not own (unknown ones too) is kept. The entity and blog
// forms call it; the builder never does.
func (s seoForm) mergeRobots(m map[string]any) {
	if s.robotsKept {
		return
	}
	seoMap, _ := m["seo"].(map[string]any)
	d := seo.ParseDirectives(str(seoMap, "robots"))
	d.NoFollow, d.NoArchive, d.NoSnippet = s.NoFollow, s.NoArchive, s.NoSnippet
	d.MaxSnippet, d.MaxImagePreview = nil, ""
	if n, err := strconv.Atoi(strings.TrimSpace(s.MaxSnippet)); err == nil && n >= -1 {
		d.MaxSnippet = &n
	}
	if slices.Contains(seo.MaxImagePreviews, s.MaxImagePreview) {
		d.MaxImagePreview = s.MaxImagePreview
	}
	if v := d.String(); v != "" {
		if seoMap == nil {
			seoMap = map[string]any{}
			m["seo"] = seoMap
		}
		seoMap["robots"] = v
	} else if seoMap != nil {
		delete(seoMap, "robots")
		if len(seoMap) == 0 {
			delete(m, "seo")
		}
	}
}

// keepUnpostedRobots gives the Advanced tab fields the stored values when the
// form did not carry the tab (marked by _seo_robots; an unticked switch sends
// nothing), so a save that never showed it cannot clear them.
func (s *seoForm) keepUnpostedRobots(r *http.Request, prev map[string]any) {
	if r.PostForm.Get("_seo_robots") == "1" {
		return
	}
	stored := seoFrom(prev)
	s.robotsKept = true
	s.NoFollow, s.NoArchive, s.NoSnippet = stored.NoFollow, stored.NoArchive, stored.NoSnippet
	s.MaxSnippet, s.MaxImagePreview = stored.MaxSnippet, stored.MaxImagePreview
}

// mergeSitemap writes the Advanced tab's "Hide from sitemap" switch into
// attributes.hide_from_sitemap: true when on, the key removed when off.
func (s seoForm) mergeSitemap(m map[string]any) {
	if s.HideFromSitemap {
		m["hide_from_sitemap"] = true
	} else {
		delete(m, "hide_from_sitemap")
	}
}

// keepUnpostedSitemap gives the switch its stored value when the form did not
// carry it (marked by _seo_sitemap; an unticked switch sends nothing).
func (s *seoForm) keepUnpostedSitemap(r *http.Request, prev map[string]any) {
	if r.PostForm.Get("_seo_sitemap") == "1" {
		return
	}
	s.HideFromSitemap = seoFrom(prev).HideFromSitemap
}

// mergeCrumbs writes the Advanced tab's breadcrumb title and primary term into
// attrs; an empty value removes the key.
func (s seoForm) mergeCrumbs(m map[string]any) {
	for k, v := range map[string]string{"breadcrumb_title": s.BreadcrumbTitle, "primary_term": s.PrimaryTerm} {
		if v = strings.TrimSpace(v); v != "" {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
}

// keepUnpostedCrumbs gives the two fields their stored values when the form did
// not carry them (marked by _seo_crumb; an emptied select still posts "").
func (s *seoForm) keepUnpostedCrumbs(r *http.Request, prev map[string]any) {
	if r.PostForm.Get("_seo_crumb") == "1" {
		return
	}
	stored := seoFrom(prev)
	s.BreadcrumbTitle, s.PrimaryTerm = stored.BreadcrumbTitle, stored.PrimaryTerm
}

// crumbErrors checks the breadcrumb fields into the form's error map. When the
// form carried the term picker (termsSet), the primary term must be one of the
// posted terms.
func (s seoForm) crumbErrors(l i18n.Localizer, errs map[string]string, picked map[string]bool, termsSet bool) {
	if len([]rune(s.BreadcrumbTitle)) > maxCrumbTitle {
		errs["seo_breadcrumb_title"] = l.T(msgSEOErrCrumbLong)
	}
	if s.PrimaryTerm == "" {
		return
	}
	if _, err := uuid.Parse(s.PrimaryTerm); err != nil || (termsSet && !picked[s.PrimaryTerm]) {
		errs["seo_primary_term"] = l.T(msgSEOErrPrimaryTerm)
	}
}

// robotsErrors checks the Advanced tab fields into the form's error map.
func (s seoForm) robotsErrors(l i18n.Localizer, errs map[string]string) {
	if v := strings.TrimSpace(s.MaxSnippet); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < -1 {
			errs["seo_max_snippet"] = l.T(msgSEOErrMaxSnippet)
		}
	}
	if s.MaxImagePreview != "" && !slices.Contains(seo.MaxImagePreviews, s.MaxImagePreview) {
		errs["seo_max_image_preview"] = l.T(msgSEOErrImagePreview)
	}
}

// ImagePreviewOptions are the options of the max-image-preview select.
func (s seoForm) ImagePreviewOptions() []ui.Option {
	opts := []ui.Option{{Value: "", Label: "Use the site default", Selected: s.MaxImagePreview == ""}}
	for _, v := range seo.MaxImagePreviews[1:] {
		opts = append(opts, ui.Option{Value: v, Label: v, Selected: s.MaxImagePreview == v})
	}
	return opts
}

// mergeSchema writes the Schema tab's keys into attrs, dropping empty
// values. The entity and blog forms call it after merge; the builder never does.
func (s seoForm) mergeSchema(m map[string]any) {
	for k, v := range map[string]string{"schema_type": s.SchemaType, "custom_jsonld": s.CustomJSONLD, "jsonld_webpage": s.JSONLDWebPage, "jsonld_breadcrumb": s.JSONLDBreadcrumb} {
		if v = strings.TrimSpace(v); v != "" {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
}

// keepUnpostedSchema gives the Schema tab fields the stored values when the
// form carried no such field (a script posting the plain entity fields), so a
// save that never showed the tab cannot clear them.
func (s *seoForm) keepUnpostedSchema(r *http.Request, prev map[string]any) {
	stored := seoFrom(prev)
	if !r.PostForm.Has("seo_schema_type") {
		s.SchemaType = stored.SchemaType
	}
	if !r.PostForm.Has("seo_custom_jsonld") {
		s.CustomJSONLD = stored.CustomJSONLD
	}
	if !r.PostForm.Has("seo_jsonld_webpage") {
		s.JSONLDWebPage = stored.JSONLDWebPage
	}
	if !r.PostForm.Has("seo_jsonld_breadcrumb") {
		s.JSONLDBreadcrumb = stored.JSONLDBreadcrumb
	}
}

// schemaErrors checks the Schema tab fields into the form's error map.
func (s seoForm) schemaErrors(l i18n.Localizer, errs map[string]string) {
	if t := strings.TrimSpace(s.SchemaType); t != "" && !entity.IsAllowedSchemaOrgType(t) {
		errs["seo_schema_type"] = l.T(msgSEOErrSchemaType)
	}
	for id, v := range map[string]string{"seo_jsonld_webpage": s.JSONLDWebPage, "seo_jsonld_breadcrumb": s.JSONLDBreadcrumb} {
		if v != "" && v != string(entity.NodeSwitchOn) && v != string(entity.NodeSwitchOff) {
			errs[id] = l.T(msgSEOErrNodeOption)
		}
	}
	if err := entity.ValidateCustomJSONLD(s.CustomJSONLD); err != nil {
		// Entity errors are lowercase Go strings; the form shows a sentence.
		msg := err.Error()
		errs["seo_custom_jsonld"] = strings.ToUpper(msg[:1]) + msg[1:]
	}
}

// titleExactErrors refuses the exact-title switch without an SEO title, which
// merge would otherwise drop without a word.
func (s seoForm) titleExactErrors(l i18n.Localizer, errs map[string]string) {
	if s.TitleExact && strings.TrimSpace(s.Title) == "" {
		errs["seo_title_exact"] = l.T(msgSEOErrTitleExact)
	}
}

// merge writes the SEO panel into attrs, dropping empty values.
func (s seoForm) merge(m map[string]any) {
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
	set("meta_title", s.Title)
	if s.TitleExact && strings.TrimSpace(s.Title) != "" {
		m["meta_title_exact"] = true
	} else {
		delete(m, "meta_title_exact")
	}
	set("meta_description", s.Description)
	set("canonical_url", s.Canonical)
	set("og_image", s.OGImage)
	set("og_title", s.OGTitle)
	set("og_description", s.OGDescription)
	if s.NoIndex {
		m["no_index"] = true
	} else {
		delete(m, "no_index")
		dropNoIndexRobots(m)
	}
}

func seoFromForm(r *http.Request) seoForm {
	return seoForm{Title: r.PostFormValue("seo_title"), Description: r.PostFormValue("seo_description"), Canonical: r.PostFormValue("seo_canonical"),
		OGImage: r.PostFormValue("seo_og_image"),
		OGTitle: r.PostFormValue("seo_og_title"), OGDescription: r.PostFormValue("seo_og_description"), NoIndex: r.PostFormValue("seo_noindex") == "true", TitleExact: r.PostFormValue("seo_title_exact") == "true",
		SchemaType: r.PostFormValue("seo_schema_type"), CustomJSONLD: r.PostFormValue("seo_custom_jsonld"),
		JSONLDWebPage: r.PostFormValue("seo_jsonld_webpage"), JSONLDBreadcrumb: r.PostFormValue("seo_jsonld_breadcrumb"),
		HideFromSitemap: r.PostFormValue("seo_hide_sitemap") == "true",
		BreadcrumbTitle: strings.TrimSpace(r.PostFormValue("seo_breadcrumb_title")), PrimaryTerm: strings.TrimSpace(r.PostFormValue("seo_primary_term")),
		NoFollow: r.PostFormValue("seo_nofollow") == "true", NoArchive: r.PostFormValue("seo_noarchive") == "true", NoSnippet: r.PostFormValue("seo_nosnippet") == "true",
		MaxSnippet: strings.TrimSpace(r.PostFormValue("seo_max_snippet")), MaxImagePreview: r.PostFormValue("seo_max_image_preview")}
}

// draftNounT is draftNoun for display: the built-in nouns in l's language, a
// schema's own name (data) as is. draftNoun stays for stored names.
func draftNounT(l i18n.Localizer, sc *entity.EntitySchema) string {
	switch {
	case sc.Slug == "page":
		return l.T(msgEntitiesNounPage)
	case entity.IsBlockSchema(sc):
		return l.T(msgEntitiesNounBlock)
	case postEditors[sc.Slug]:
		return l.T(msgEntitiesNounPost)
	}
	return strings.ToLower(strings.TrimSpace(sc.Name))
}

// entityStatusOptions lists the statuses an entry can be set to. With hidePublish the Published and Scheduled options
// are dropped, unless one of them is the current status (a published entry still shows its status).
func entityStatusOptions(l i18n.Localizer, selected string, hidePublish bool) []ui.Option {
	var out []ui.Option
	for _, s := range []struct{ v, id string }{{"draft", msgEntitiesStatusDraft}, {"published", msgEntitiesStatusPublished}, {"scheduled", msgEntitiesStatusScheduled}, {"archived", msgEntitiesStatusArchived}} {
		if hidePublish && (s.v == "published" || s.v == "scheduled") && s.v != selected {
			continue
		}
		out = append(out, ui.Option{Value: s.v, Label: l.T(s.id), Selected: s.v == selected})
	}
	return out
}

// fill loads the choices of the form (parents, authors, terms) around f.
func (a *Admin) fill(r *http.Request, f *entityForm, sc *entity.EntitySchema, self *entity.Entity, parentID, authorID string, picked map[string]bool) {
	c := a.deps.Content
	ctx := r.Context()
	l := a.requestLocalizer(r)
	loc := a.siteLocation(ctx)
	f.Zone = loc.String()
	if self != nil {
		f.HidePublish = !a.canEntity(ctx, authz.ActionEntityPublish, self)
		if f.Review.SendsForReview {
			// With review on, a publish is a request for review, not a publish.
			f.HidePublish = !a.canEntity(ctx, authz.ActionEntityReviewRequest, self)
		}
		f.HideUnpublish = !a.canEntity(ctx, authz.ActionEntityUnpublish, self)
	} else {
		f.HidePublish = !a.canObj(ctx, authz.ActionEntityPublish, authz.Object{Kind: "entity", Schema: sc.Slug})
		f.HideUnpublish = !a.canObj(ctx, authz.ActionEntityUnpublish, authz.Object{Kind: "entity", Schema: sc.Slug})
	}
	if f.HidePublish {
		f.StatusHelp = l.T(msgEntitiesStatusHelpHide)
	} else if f.Review.SendsForReview {
		f.StatusHelp = l.T(msgEntitiesStatusHelpRev)
	}
	f.StatusOptions = entityStatusOptions(l, f.Status, f.HidePublish)
	f.SchemaSlug, f.SchemaName = sc.Slug, sc.Name
	f.IsPerson = sc.Slug == person.SchemaSlug
	f.ShowUnpublish = !f.IsPerson && c.Unpublish != nil
	if f.ShowUnpublish && self != nil && !f.New {
		a.fillUnpublish(ctx, f, self)
	}
	if self != nil && !f.New {
		a.fillLocale(ctx, l, f, self)
	}
	if f.New {
		if set := a.sharedChoiceLocales(ctx, sc); set != nil {
			f.ShowLocale = true
			f.LocaleOptions = append([]ui.Option{{Value: "", Label: l.T(msgEntitiesLocaleShared), Selected: f.Locale == ""}}, siteLocaleOptions(set, set.Tags(), f.Locale)...)
			f.LocaleHelp = l.T(msgEntitiesLocaleNewHelp)
		}
	}

	if schemaIsNested(sc) && c.Entities != nil {
		f.ShowParent = true
		var exclude uuid.UUID
		if self != nil {
			exclude = self.ID
		}
		f.Parent = a.findParents(ctx, l, "", parentID, exclude)
		f.Parent.Error = f.Errors["parent"]
	}
	// A person is their own byline: the picker is for everything else.
	if c.Authors != nil && sc.Slug != person.SchemaSlug {
		if list, err := c.Authors.List(ctx); err == nil {
			f.ShowAuthor = true
			f.AuthorOptions = []ui.Option{
				{Value: "", Label: l.T(msgEntitiesAuthorNone), Selected: authorID == ""},
				{Value: bylineOrgValue, Label: l.T(msgEntitiesAuthorOrg), Selected: authorID == bylineOrgValue},
			}
			for _, au := range list {
				f.AuthorOptions = append(f.AuthorOptions, ui.Option{Value: au.ID.String(), Label: au.Name, Selected: authorID == au.ID.String()})
			}
		}
	}
	if c.Terms != nil && a.can(ctx, authz.ActionEntityTermsUpdate) {
		if nodes, err := a.termNodes(ctx); err == nil {
			f.ShowTerms = true
			kinds := map[string]bool{"tag": true, "category": true}
			for _, n := range nodes {
				kinds[n.Kind] = true
				if len(f.TermGroups) == 0 || f.TermGroups[len(f.TermGroups)-1].Kind != n.Kind {
					f.TermGroups = append(f.TermGroups, termGroup{Kind: n.Kind})
				}
				g := &f.TermGroups[len(f.TermGroups)-1]
				g.Terms = append(g.Terms, termPick{ID: n.ID.String(), Name: n.Name, Depth: min(n.Depth, 8), Checked: picked[n.ID.String()]})
			}
			f.KindOptions = kindOptions(kinds, f.NewTermKind)
			f.SEO.PrimaryTerms = primaryTermOptions(l, f.TermGroups, f.SEO.PrimaryTerm)
		}
		if a.can(ctx, authz.ActionTermManage) {
			f.CanCreateTerm = f.ShowTerms
		}
	}
}

// primaryTermOptions is the primary-term picker: "Automatic", then the terms
// ticked in the form. A stored pick that is no longer ticked is not offered.
func primaryTermOptions(l i18n.Localizer, groups []termGroup, selected string) []ui.Option {
	out := []ui.Option{{Label: l.T(msgSEOPrimaryAuto)}}
	for _, g := range groups {
		for _, t := range g.Terms {
			if t.Checked {
				out = append(out, ui.Option{Value: t.ID, Label: t.Name + " (" + g.Kind + ")", Selected: t.ID == selected})
			}
		}
	}
	out[0].Selected = !slices.ContainsFunc(out[1:], func(o ui.Option) bool { return o.Selected })
	return out
}

// parentSearchLimit caps the matches the parent picker lists at once; typing
// narrows them (server side), so no site size makes the list unusable.
const parentSearchLimit = 20

// parentChoice is the parent picker's select: "no parent", the chosen parent
// (always present, whatever its type or name) and the entities matching q.
type parentChoice struct {
	Q       string
	Exclude string
	Error   string // set on the edit form, not in search results
	Options []ui.Option
}

// findParents lists candidate parents of every entity type (the service allows
// cross-type parents). The selected parent is always among the options, loaded
// by id when the search does not return it.
func (a *Admin) findParents(ctx context.Context, l i18n.Localizer, q, selected string, exclude uuid.UUID) parentChoice {
	c := a.deps.Content
	pc := parentChoice{Q: q}
	if exclude != uuid.Nil {
		pc.Exclude = exclude.String()
	}
	typeNames := map[uuid.UUID]string{}
	var reuse []uuid.UUID
	if schemas, err := c.Entities.ListSchemas(ctx); err == nil {
		for _, sc := range schemas {
			typeNames[sc.ID] = sc.Name
		}
		reuse = reuseSchemaIDs(schemas)
	}
	label := func(p *entity.Entity) string {
		s := p.Name + " (/" + p.Slug + ")"
		if t := typeNames[p.SchemaID]; t != "" {
			s += " · " + t
		}
		return s
	}
	pc.Options = []ui.Option{{Value: "", Label: l.T(msgEntitiesParentNone), Selected: selected == ""}}
	seen := map[string]bool{}
	if id, err := uuid.Parse(selected); err == nil && id != exclude {
		if cur, err := c.Entities.GetEntity(ctx, id); err == nil {
			pc.Options = append(pc.Options, ui.Option{Value: selected, Label: label(cur), Selected: true})
		} else {
			pc.Options = append(pc.Options, ui.Option{Value: selected, Label: l.T(msgEntitiesParentCurrent), Selected: true})
		}
		seen[selected] = true
	}
	res, err := c.Entities.ListEntitiesWithOffset(ctx, &entity.ListEntitiesFilter{Search: q, Sort: "name", Asc: true, ExcludeSchemaIDs: reuse}, &entity.OffsetPage{Page: 1, Limit: parentSearchLimit + 1})
	if err != nil {
		return pc
	}
	for _, p := range res.Items {
		if p.ID == exclude || seen[p.ID.String()] {
			continue
		}
		pc.Options = append(pc.Options, ui.Option{Value: p.ID.String(), Label: label(p)})
	}
	return pc
}

// handleParentOptions answers the parent picker's search box with a fresh
// select. The chosen parent stays in it.
func (a *Admin) handleParentOptions(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	q := r.URL.Query()
	exclude, _ := uuid.Parse(q.Get("exclude"))
	v := a.newViewT(w, r, msgEntitiesParent)
	v.Data = a.findParents(r.Context(), v.localizer(), strings.TrimSpace(q.Get("parent_q")), q.Get("parent"), exclude)
	a.Render(w, r, http.StatusOK, "entities/parent", v)
}

func kindOptions(kinds map[string]bool, selected string) []ui.Option {
	var names []string
	for k := range kinds {
		names = append(names, k)
	}
	sortStrings(names)
	if selected == "" {
		selected = "tag"
	}
	var out []ui.Option
	for _, k := range names {
		out = append(out, ui.Option{Value: k, Label: k, Selected: k == selected})
	}
	return out
}

func (a *Admin) entityTabs(l i18n.Localizer, id, active string) []ui.Tab {
	return []ui.Tab{
		{Label: l.T(msgEntitiesTabDetails), Href: a.adminPath + "/entities/" + id, Active: active == "details"},
		{Label: l.T(msgEntitiesTabVersions), Href: a.adminPath + "/entities/" + id + "/versions", Active: active == "versions"},
	}
}

// renderAttrs renders the schema's own fields. SEO keys are shown by the SEO panel.
func renderAttrs(sc *entity.EntitySchema, values map[string]any, opt schemaform.Options) (template.HTML, error) {
	schema, err := schemaform.WithoutProperties(sc.Schema, slices.Concat(seoKeys, seoSchemaKeys, seoSitemapKeys, seoCrumbKeys)...)
	if err != nil {
		return "", err
	}
	return schemaform.Render(schema, values, opt)
}

// attrFormOptions are the schemaform options of an entry's own fields: the site zone, the content
// direction, and the reference picker (names of stored entries, search limited to the referenced type).
func (a *Admin) attrFormOptions(r *http.Request, errs schemaform.Errors, dir string) schemaform.Options {
	ctx := r.Context()
	return schemaform.Options{
		Prefix: attrPrefix, Errors: errs, Location: a.siteLocation(ctx), Dir: dir, Localizer: a.requestLocalizer(r),
		EntityPickURL: a.adminPath + "/pick/entities",
		EntityLabel: func(id string) string {
			u, err := uuid.Parse(id)
			if err != nil || a.deps.Growth.Pickers == nil {
				return ""
			}
			return a.deps.Growth.Pickers.EntityName(ctx, u)
		},
	}
}

// entryDir is the content direction of the entry f edits: its form locale, else
// the stored one. A new entry with neither gets the site's default locale, as the
// service will give it, unless the type offers the shared choice (there "" is shared).
func (a *Admin) entryDir(r *http.Request, f *entityForm, e *entity.Entity, sc *entity.EntitySchema) string {
	loc := f.Locale
	if loc == "" && e != nil {
		loc = e.Locale
	}
	if loc == "" && e == nil && a.deps.Site != nil && a.sharedChoiceLocales(r.Context(), sc) == nil {
		if cfg, err := a.loadSite(r.Context()); err == nil {
			loc = cfg.Language
		}
	}
	return a.contentDir(r, loc)
}

func (a *Admin) renderEntityForm(w http.ResponseWriter, r *http.Request, status int, f *entityForm, e *entity.Entity, sc *entity.EntitySchema, values map[string]any, errs schemaform.Errors, parentID, authorID string, picked map[string]bool) {
	l := a.requestLocalizer(r)
	if !f.reviewDone && e != nil {
		f.Review, f.reviewDone = a.reviewStateFor(r.Context(), e), true
	}
	a.fill(r, f, sc, e, parentID, authorID, picked)
	f.ContentDir = a.entryDir(r, f, e, sc)
	html, err := renderAttrs(sc, values, a.attrFormOptions(r, errs, f.ContentDir))
	if err != nil {
		a.serverErrorT(w, r, msgEntitiesFormBuild, err)
		return
	}
	f.Attrs = html
	f.Subtitle = sc.Name
	if !f.New {
		f.Subtitle = l.T(msgEntitiesSubtitleVersion, i18n.A("type", sc.Name), i18n.N(f.Version))
	}
	f.Actions = nil
	if f.PublicURL != "" {
		f.Actions = append(f.Actions, ui.Button{Label: l.T(msgEntitiesViewOnSite), Href: f.PublicURL})
	}
	if f.EditorURL != "" {
		f.Actions = append(f.Actions, ui.Button{Label: l.T(msgEntitiesVisualEditor), Href: f.EditorURL})
	}
	f.Overflow = nil
	if href := a.shareHrefFor(f.ID, f.Status); !f.New && href != "" {
		f.Overflow = append(f.Overflow, ui.Action{Label: l.T(msgEntitiesSharePreview), Hint: l.T(msgEntitiesShareHint), Href: href})
	}
	if href := a.duplicateHref(r, sc, f.ID); !f.New && href != "" {
		f.Overflow = append(f.Overflow, ui.Action{Label: l.T(msgEntitiesDuplicate), Hint: l.T(msgEntitiesDuplicateHint), Post: href})
	}
	f.Noun = draftNoun(sc)
	if !f.New {
		f.AnalyzeURL = a.adminPath + "/entities/" + f.ID + "/analyze"
	}
	f.Panel = a.entityPanel(r, e, sc, f, values)
	if !f.New {
		f.Ownership = a.ownershipPanel(r, e)
		f.Comments = a.commentsPanel(r, f.ID)
		f.Usage = a.usagePanel(r, e, "usage")
		f.BranchLive = a.branchLivePanel(r, e)
		f.DeleteConfirm = withUsage(l, f.Usage, l.T(msgEntitiesDeleteConfirm))
	}
	// token labels are schema.org type names, not translated
	for _, k := range []struct{ id, label, token string }{{"name", msgCommonName, ""}, {"slug", msgEntitiesSlug, ""}, {"status", msgEntitiesStatus, ""}, {"locale", msgEntitiesLocale, ""}, {"schedule", msgEntitiesPublishDate, ""}, {"parent", msgEntitiesParent, ""}, {"new_term_name", msgEntitiesNewTerm, ""}, {"seo_title", msgSEOTitle, ""}, {"seo_title_exact", msgSEOTitleExactShort, ""}, {"seo_description", msgSEODescription, ""}, {"seo_canonical", msgSEOCanonicalURL, ""}, {"seo_og_image", msgSEOSocialImage, ""}, {"seo_og_title", msgSEOSocialTitle, ""}, {"seo_og_description", msgSEOSocialDesc, ""}, {"seo_schema_type", msgSEOSchemaType, ""}, {"seo_custom_jsonld", msgSEOCustomJSONLD, ""}, {"seo_jsonld_webpage", "", "WebPage"}, {"seo_jsonld_breadcrumb", "", "BreadcrumbList"}, {"seo_max_snippet", msgSEOMaxSnippet, ""}, {"seo_max_image_preview", msgSEOMaxImagePreview, ""}} {
		if m := f.Errors[k.id]; m != "" {
			label := k.token
			if k.label != "" {
				label = l.T(k.label)
			}
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: label, Message: m})
		}
	}
	for path, msgs := range errs {
		if len(msgs) > 0 {
			id := attrPrefix + path
			f.Summary = append(f.Summary, ui.FieldError{ID: strings.ReplaceAll(id, ".", "-"), Label: schemaform.Humanize(path), Message: msgs[0]})
		}
	}
	title := f.Name
	if f.New {
		title = l.T(msgEntitiesNewNamed, i18n.A("type", strings.ToLower(sc.Name)))
	}
	if title == "" && e != nil {
		title = e.Name // a name cleared in the form must not rename the page
	}
	if title == "" {
		title = l.T(msgEntitiesEditTitle)
	}
	v := a.NewView(w, r, title)
	v.Data = f
	v.Crumbs = []Crumb{{Label: l.T(msgNavContent), Href: a.adminPath + "/entities"}, {Label: title}}
	a.Render(w, r, status, "entities/edit", v)
}

// entityPanel builds the shared SEO panel for the entity as the form holds it.
// A type with no text body is checked on its title, description and address
// only. e is nil on a new entity.
func (a *Admin) entityPanel(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, f *entityForm, attrs map[string]any) seoPanel {
	in := seoInput{
		Title: f.Name, MetaTitle: f.SEO.Title, MetaTitleExact: f.SEO.TitleExact, MetaDescription: f.SEO.Description, Slug: f.Slug, Excerpt: str(attrs, "excerpt"),
		Canonical: f.SEO.Canonical, Published: f.Status == string(entity.StatusPublished), Mode: ModeMetaOnly, NoKeyword: true, NoLLMs: true,
		OGTitle: f.SEO.OGTitle, OGDescription: f.SEO.OGDescription, OGImage: f.SEO.OGImage, Social: true,
		SchemaType: f.SEO.SchemaType, CustomJSONLD: f.SEO.CustomJSONLD,
		JSONLDWebPage: f.SEO.JSONLDWebPage, JSONLDBreadcrumb: f.SEO.JSONLDBreadcrumb,
	}
	if prop := seopanel.BodyProperty(sc); prop != "" {
		in.Mode, in.Content = ModeBody, str(attrs, prop)
	}
	if a.deps.BaseURL != nil {
		in.BaseURL = a.deps.BaseURL(r)
	}
	if e != nil && a.deps.Content.PublicPath != nil {
		ee := *e
		ee.Schema, ee.Name, ee.Slug = sc, f.Name, f.Slug
		in.Path = a.deps.Content.PublicPath(r.Context(), &ee)
	}
	if in.Path == "" {
		in.Path = "/" + f.Slug
	}
	a.withSEOSettings(r, &in, sc.Slug)
	if e != nil {
		a.markHome(r.Context(), &in, e.ID)
	}
	panel := buildPanel(in)
	panel.withSchemaFields(sc, in)
	if e != nil {
		panel.JSONLD, panel.JSONLDType = a.jsonLDPreview(e, sc, &posted{f: f, attrs: attrs}, in)
	}
	return panel
}

// handleEntityAnalyze is POST /admin/entities/{id}/analyze: the SEO panel for
// the entity form as posted, an htmx fragment.
func (a *Admin) handleEntityAnalyze(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	p := a.readEntityForm(r, sc, attrsMap(e.Attributes), false)
	p.f.ID, p.f.Status = e.ID.String(), string(e.Status)
	v := a.NewView(w, r, "Search checks")
	v.Data = struct{ Panel seoPanel }{a.entityPanel(r, e, sc, p.f, p.attrs)}
	a.Render(w, r, http.StatusOK, "entities/seopanel", v)
}

func (a *Admin) handleEntityEdit(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	if !a.canEntity(r.Context(), authz.ActionEntityUpdate, e) {
		a.renderEntityReadOnly(w, r, e, sc)
		return
	}
	c := a.deps.Content
	rs := a.reviewStateFor(r.Context(), e)
	e = withPendingChange(e, rs) // the requester edits their own waiting change
	attrs := attrsMap(e.Attributes)
	f := &entityForm{ID: e.ID.String(), Name: e.Name, Slug: e.Slug, Status: string(e.Status), Locale: e.Locale, SEO: seoFrom(attrs), Version: e.Version, Tabs: a.entityTabsFor(r.Context(), e, "details"), Review: rs, reviewDone: true}
	loc := a.siteLocation(r.Context())
	if !e.UpdatedAt.IsZero() {
		f.UpdatedAt = fmtDateTime(e.UpdatedAt.In(loc))
	}
	if e.Status == entity.StatusScheduled && e.PublishedAt != nil {
		f.Schedule = e.PublishedAt.In(loc).Format(scheduleLayout)
	}
	if usesVisualEditor(sc, e) {
		f.EditorURL = a.adminPath + "/entities/" + e.ID.String() + "/edit"
	}
	e.Schema = sc
	if c.PublicPath != nil && e.Status == entity.StatusPublished {
		f.PublicURL = c.PublicPath(r.Context(), e)
	}
	parentID, authorID := "", ""
	if e.ParentID != nil {
		parentID = e.ParentID.String()
	}
	authorID = bylineValue(e)
	f.ParentOrig = parentID
	picked := map[string]bool{}
	if c.Terms != nil {
		if ts, err := c.Terms.ListTermsForEntity(r.Context(), e.ID); err == nil {
			for _, t := range ts {
				picked[t.ID.String()] = true
			}
		}
	}
	a.renderEntityForm(w, r, http.StatusOK, f, e, sc, attrs, nil, parentID, authorID, picked)
}

func (a *Admin) handleEntityNew(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("type") == person.SchemaSlug {
		// People have their own list, with Add person.
		http.Redirect(w, r, a.adminPath+"/people", http.StatusSeeOther)
		return
	}
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	schemas, err := c.Entities.ListSchemas(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgSchemasListLoad, err)
		return
	}
	slug := r.URL.Query().Get("type")
	for _, sc := range schemas {
		if entity.IsReuseSchema(sc) {
			continue // blocks and layout parts are made under Theme
		}
		if sc.Slug == slug {
			if draftType(sc) {
				// A GET must not write: confirm, then POST to the draft route.
				noun := draftNounT(l, sc)
				v := a.newViewT(w, r, msgEntitiesStartNew, i18n.A("noun", noun))
				v.Data = struct{ Type, Noun, Name string }{slug, noun, sc.Name}
				v.Width = "narrow"
				v.Crumbs = []Crumb{{Label: l.T(msgNavContent), Href: a.adminPath + "/entities"}, {Label: l.T(msgEntitiesCrumbNew)}}
				a.Render(w, r, http.StatusOK, "entities/start", v)
				return
			}
			f := &entityForm{New: true, Status: "draft"}
			attrs := map[string]any{}
			a.renderEntityForm(w, r, http.StatusOK, f, nil, sc, attrs, nil, "", "", nil)
			return
		}
	}
	type choice struct {
		Name, Description, Href, Icon, Slug string
		Draft                               bool // one click creates the draft (a POST), as the Create menu does
	}
	var choices []choice
	for _, sc := range schemas {
		if entity.IsReuseSchema(sc) {
			continue
		}
		d := ""
		if sc.Description != nil {
			d = *sc.Description
		}
		choices = append(choices, choice{Name: sc.Name, Description: d, Href: a.adminPath + "/entities/new?type=" + url.QueryEscape(sc.Slug), Icon: typeIcon(sc.Slug), Slug: sc.Slug, Draft: draftType(sc)})
	}
	empty := ui.Empty{Icon: "file-text", Title: l.T(msgSchemasEmpty), Body: l.T(msgSchemasEmptyBody)}
	if a.can(r.Context(), authz.ActionSchemaManage) {
		empty.Actions = []ui.Button{{Label: l.T(msgEntitiesCreateType), Variant: "primary", Href: a.adminPath + "/settings/types/new"}}
	}
	v := a.newViewT(w, r, msgEntitiesNewEntity)
	v.Data = struct {
		Choices []choice
		Empty   ui.Empty
	}{choices, empty}
	v.Width = "narrow"
	v.Crumbs = []Crumb{{Label: l.T(msgNavContent), Href: a.adminPath + "/entities"}, {Label: l.T(msgEntitiesCrumbNew)}}
	a.Render(w, r, http.StatusOK, "entities/new", v)
}

// typeIcon is the glyph on a type's card: a fixed pick for the built-in types, a page for the rest.
func typeIcon(slug string) string {
	if slug == "post" {
		return "edit"
	}
	return "file-text"
}

// readEntityForm reads the posted entity form against the schema: the
// attributes (schema fields plus the SEO panel), and the plain fields.
type posted struct {
	f        *entityForm
	attrs    map[string]any
	errs     schemaform.Errors
	parentID string
	authorID string
	picked   map[string]bool
	termsSet bool
	// authorNote is set when the new author could not be created.
	authorNote saveNote
}

func (a *Admin) readEntityForm(r *http.Request, sc *entity.EntitySchema, prev map[string]any, isNew bool) *posted {
	_ = r.ParseForm()
	p := &posted{picked: map[string]bool{}, f: &entityForm{
		New: isNew, Name: strings.TrimSpace(r.PostFormValue("name")), Slug: strings.TrimSpace(r.PostFormValue("slug")), Status: r.PostFormValue("status"), Locale: strings.TrimSpace(r.PostFormValue("locale")),
		Schedule: strings.TrimSpace(r.PostFormValue("schedule")), SEO: seoFromForm(r), NewAuthor: strings.TrimSpace(r.PostFormValue("new_author")),
		NewTermName: strings.TrimSpace(r.PostFormValue("new_term_name")), NewTermKind: r.PostFormValue("new_term_kind"), NewTerms: newTermsFrom(r), Errors: map[string]string{},
	}}
	readUnpublish(r, p.f)
	if p.f.Status == "" {
		p.f.Status = "draft" // a form that omits it (the API client of a script) keeps drafts as drafts
	}
	p.parentID, p.authorID = r.PostFormValue("parent"), r.PostFormValue("author")
	if _, err := uuid.Parse(r.PostFormValue("parent_orig")); err == nil {
		p.f.ParentOrig = r.PostFormValue("parent_orig")
	}
	p.termsSet = r.PostFormValue("_terms") == "1"
	for _, id := range r.PostForm["term"] {
		p.picked[id] = true
	}
	schema, err := schemaform.WithoutProperties(sc.Schema, slices.Concat(seoKeys, seoSchemaKeys, seoSitemapKeys, seoCrumbKeys)...)
	if err != nil {
		p.f.Errors["name"] = a.T(r, msgEntitiesSchemaInvalid)
		return p
	}
	attrs, errs := schemaform.Decode(schema, r.PostForm, prev, schemaform.Options{Prefix: attrPrefix, Location: a.siteLocation(r.Context()), Localizer: a.requestLocalizer(r)})
	p.attrs, p.errs = attrs, errs
	p.f.SEO.keepUnpostedSchema(r, prev)
	p.f.SEO.keepUnpostedRobots(r, prev)
	p.f.SEO.keepUnpostedSitemap(r, prev)
	p.f.SEO.keepUnpostedCrumbs(r, prev)
	p.f.SEO.merge(p.attrs)
	p.f.SEO.mergeSchema(p.attrs)
	p.f.SEO.mergeRobots(p.attrs)
	p.f.SEO.mergeSitemap(p.attrs)
	p.f.SEO.mergeCrumbs(p.attrs)
	return p
}

// validate fills p.f.Errors for the plain fields.
func (a *Admin) validateEntityForm(r *http.Request, p *posted, sc *entity.EntitySchema, current *entity.Entity) {
	f := p.f
	l := a.requestLocalizer(r)
	if f.Name == "" {
		f.Errors["name"] = l.T(msgEntitiesNameEmpty)
	} else if len([]rune(f.Name)) > 255 {
		f.Errors["name"] = l.T(msgEntitiesNameLong)
	}
	if _, err := entity.ParseStatus(f.Status); err != nil {
		f.Errors["status"] = l.T(msgEntitiesStatusChoose)
		f.Status = "draft"
	}
	if f.Status == "scheduled" {
		if msg := a.scheduleError(r, f.Schedule, current); msg != "" {
			f.Errors["schedule"] = msg
		}
	}
	a.unpublishErrors(r, f, current)
	var storedCanonical string
	if current != nil {
		storedCanonical = seoFrom(attrsMap(current.Attributes)).Canonical
	}
	if !seo.CanonicalOK(f.SEO.Canonical, storedCanonical) {
		f.Errors["seo_canonical"] = l.T(msgSEOErrCanonical)
	}
	f.SEO.schemaErrors(l, f.Errors)
	f.SEO.titleExactErrors(l, f.Errors)
	f.SEO.robotsErrors(l, f.Errors)
	f.SEO.crumbErrors(l, f.Errors, p.picked, p.termsSet)
	if raw, err := jsonx.Marshal(p.attrs); err == nil {
		if verrs := schemaform.Validate(l, sc.Schema, raw); len(verrs) > 0 {
			if p.errs == nil {
				p.errs = schemaform.Errors{}
			}
			for path, msgs := range verrs {
				switch path {
				case "meta_title":
					f.Errors["seo_title"] = msgs[0]
				case "meta_description":
					f.Errors["seo_description"] = msgs[0]
				case "canonical_url":
					f.Errors["seo_canonical"] = msgs[0]
				case "og_image":
					f.Errors["seo_og_image"] = msgs[0]
				case "og_title":
					f.Errors["seo_og_title"] = msgs[0]
				case "og_description":
					f.Errors["seo_og_description"] = msgs[0]
				case "no_index", "meta_title_exact", "schema_type", "custom_jsonld", "jsonld_webpage", "jsonld_breadcrumb", "breadcrumb_title", "primary_term":
				default:
					if _, dup := p.errs[path]; !dup {
						p.errs[path] = msgs
					}
				}
			}
		}
	}
}

// scheduleError explains why the typed publish time cannot be used ("" when it
// can). A time that is already scheduled for exactly that moment stays valid
// even if it has just passed.
func (a *Admin) scheduleError(r *http.Request, typed string, current *entity.Entity) string {
	if typed == "" {
		return a.T(r, msgEntitiesPickPublish)
	}
	loc := a.siteLocation(r.Context())
	at, err := time.ParseInLocation(scheduleLayout, typed, loc)
	switch {
	case err != nil:
		return a.T(r, msgEntitiesTimeInvalid)
	case at.Format(scheduleLayout) != typed:
		// ParseInLocation moves a time that does not exist (the hour skipped
		// when the clocks go forward) instead of failing.
		return a.T(r, msgEntitiesTimeMissing, i18n.A("zone", loc.String()))
	case at.After(time.Now()):
		return ""
	case current != nil && current.Status == entity.StatusScheduled && current.PublishedAt != nil && current.PublishedAt.Equal(at):
		return ""
	}
	return a.T(r, msgEntitiesTimePast)
}

func (a *Admin) handleEntityCreate(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgEntitiesUnavailable)
		return
	}
	sc := a.schemaBySlug(r, r.PostFormValue("type"))
	if sc == nil {
		a.errorT(w, r, http.StatusBadRequest, msgEntitiesUnknownType, msgEntitiesUnknownTypeBody)
		return
	}
	p := a.readEntityForm(r, sc, map[string]any{}, true)
	a.validateEntityForm(r, p, sc, nil)
	if schemaform.Structural(r.PostForm) || len(p.f.Errors) > 0 || len(p.errs) > 0 {
		status := http.StatusUnprocessableEntity
		if schemaform.Structural(r.PostForm) {
			status, p.errs = http.StatusOK, nil
			p.f.Errors = map[string]string{}
		}
		a.renderEntityForm(w, r, status, p.f, nil, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
		return
	}
	// Only a locale-neutral type on a multi-locale site shows the select; for
	// others a posted locale is ignored. The empty choice is the shared entry
	// and reaches the service as no locale, which defaults it. und is refused.
	var locale string
	if set := a.sharedChoiceLocales(r.Context(), sc); set != nil && p.f.Locale != "" {
		if !slices.Contains(set.Tags(), p.f.Locale) {
			p.f.Errors["locale"] = a.T(r, msgEntitiesLocaleChoose)
			a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, nil, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
			return
		}
		locale = p.f.Locale
	}
	raw, _ := jsonx.Marshal(p.attrs)
	in := &entity.CreateEntityInput{SchemaID: sc.ID, Name: p.f.Name, Slug: p.f.Slug, Locale: locale, Attributes: raw}
	if p.f.Name != "" && schemaIsNested(sc) {
		if id, err := uuid.Parse(p.parentID); err == nil {
			in.ParentID = &id
		}
	}
	if b := a.resolveAuthor(r, sc, p); b.set {
		in.BylinePersonID, in.BylineOrg = b.person, b.org
	}
	created, err := c.Entities.CreateEntity(a.entityAuditCtx(r, map[string]any{"schema": sc.Slug}), actorID(r), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if a.entityFormError(r, p.f, err) {
			a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, nil, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		a.serverErrorT(w, r, msgEntitiesCreateFail, err)
		return
	}
	msg, kind := a.T(r, msgEntitiesCreated), "success"
	if notes := a.afterSave(r, p, created, sc, created.Status); len(notes) > 0 {
		msg, kind = msg+" "+notes.String(), notes.createKind()
	}
	a.SetFlash(w, r, kind, msg)
	Redirect(w, r, a.entityEditHref(usesVisualEditor(sc, created), created.ID.String()))
}

func (a *Admin) schemaBySlug(r *http.Request, slug string) *entity.EntitySchema {
	if a.deps.Content.Entities == nil {
		return nil
	}
	schemas, err := a.deps.Content.Entities.ListSchemas(r.Context())
	if err != nil {
		return nil
	}
	for _, s := range schemas {
		if s.Slug == slug {
			return s
		}
	}
	return nil
}

// bylineOrgValue is the author picker's value for the site organisation.
const bylineOrgValue = "org"

// bylineValue is the author picker value of an entity: the credited person's
// id, "org" for the site organisation, "" for nobody.
func bylineValue(e *entity.Entity) string {
	switch {
	case e.BylinePersonID != nil:
		return e.BylinePersonID.String()
	case e.BylineOrg:
		return bylineOrgValue
	}
	return ""
}

// bylineChoice is what the author picker (and the new-author name) asks for.
// set is false when the form leaves the byline alone.
type bylineChoice struct {
	set    bool
	person *uuid.UUID
	org    bool
}

// resolveAuthor reads the author picker. A person's own form has none, so a
// posted value is ignored there: the byline of a person is not theirs to edit.
func (a *Admin) resolveAuthor(r *http.Request, sc *entity.EntitySchema, p *posted) bylineChoice {
	c := a.deps.Content
	if c.Authors == nil || sc.Slug == person.SchemaSlug || (r.PostForm["author"] == nil && p.f.NewAuthor == "") {
		return bylineChoice{}
	}
	if p.f.NewAuthor != "" {
		b, err := c.Authors.Resolve(r.Context(), p.f.NewAuthor)
		if err != nil {
			a.logger().Error("create author failed", "err", err)
			p.authorNote = saveNote{text: a.T(r, msgEntitiesAuthorNote), failed: true}
			return bylineChoice{}
		}
		return bylineChoice{set: true, person: b.PersonID, org: b.Org}
	}
	if p.authorID == bylineOrgValue {
		return bylineChoice{set: true, org: true}
	}
	if id, err := uuid.Parse(p.authorID); err == nil {
		return bylineChoice{set: true, person: &id}
	}
	return bylineChoice{set: true} // cleared
}

// apply writes the choice into an update: a person or the organisation, or
// nobody (both columns cleared).
func (b bylineChoice) apply(in *entity.UpdateEntityInput) {
	switch {
	case !b.set:
	case b.person != nil:
		in.BylinePersonID = b.person
	case b.org:
		on := true
		in.BylineOrg = &on
	default:
		in.ClearAuthor = true
	}
}

// entityFormError maps a save error onto a field; false when it is not one the
// editor can fix.
func (a *Admin) entityFormError(r *http.Request, f *entityForm, err error) bool {
	l := a.requestLocalizer(r)
	switch {
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		f.Errors["slug"] = l.T(msgEntitiesSlugTaken)
	case errors.Is(err, entity.ErrParentCycle), errors.Is(err, entity.ErrParentTooDeep), errors.Is(err, entity.ErrParentNotFound):
		f.Errors["parent"] = sentence(entityErrorText(l, err))
	case errors.Is(err, entity.ErrReviewPending), errors.Is(err, entity.ErrReviewUnsupported):
		f.Errors["name"] = sentence(entityErrorText(l, err))
	case errors.Is(err, entity.ErrRejectedByPlugin):
		f.Errors["name"] = sentence(err.Error())
	case errors.Is(err, entity.ErrValidationFailed), errors.Is(err, entity.ErrInvalidDoc), errors.Is(err, entity.ErrPageSectionsRemoved):
		f.Errors["name"] = sentence(err.Error())
	default:
		return false
	}
	return true
}

// afterSave applies status, schedule and terms to a saved entity and returns
// a note for the flash message when something could not be done.
func (a *Admin) afterSave(r *http.Request, p *posted, e *entity.Entity, sc *entity.EntitySchema, before entity.EntityStatus) saveNotes {
	c := a.deps.Content
	ctx := r.Context()
	var notes saveNotes
	if p.authorNote.text != "" {
		notes = append(notes, p.authorNote)
	}
	want := entity.EntityStatus(p.f.Status)
	switch {
	case sc.Slug == person.SchemaSlug:
		// The Public switch decides; the entity service refuses a status change.
	case want == entity.StatusScheduled:
		at, err := time.ParseInLocation(scheduleLayout, p.f.Schedule, a.siteLocation(ctx))
		if err == nil && (before != entity.StatusScheduled || e.PublishedAt == nil || !e.PublishedAt.Equal(at)) {
			actx := a.entityAuditCtx(r, map[string]any{"schema": sc.Slug, "from": string(before), "to": string(want)})
			if _, err := c.Entities.ScheduleEntity(actx, e.ID, actorID(r), at); errors.Is(err, entity.ErrSentForReview) {
				notes = append(notes, saveNote{text: a.T(r, msgEntitiesReviewSent), sent: true})
			} else if err != nil {
				notes = append(notes, a.statusNote(r, err))
			}
		}
	case want != before && entity.ValidStatus(want):
		actx := a.entityAuditCtx(r, map[string]any{"schema": sc.Slug, "from": string(before)})
		if _, err := c.Entities.UpdateEntityStatus(actx, e.ID, actorID(r), want); errors.Is(err, entity.ErrSentForReview) {
			notes = append(notes, saveNote{text: a.T(r, msgEntitiesReviewSent), sent: true})
		} else if err != nil {
			notes = append(notes, a.statusNote(r, err))
		}
	}
	if sc.Slug != person.SchemaSlug {
		if note := a.saveUnpublish(r, p, e, sc.Slug); note.text != "" {
			notes = append(notes, note)
		}
	}
	if c.Terms != nil && p.termsSet && a.can(ctx, authz.ActionEntityTermsUpdate) {
		ids := make([]uuid.UUID, 0, len(p.picked))
		for raw := range p.picked {
			if id, err := uuid.Parse(raw); err == nil {
				ids = append(ids, id)
			}
		}
		created := p.f.NewTerms
		if name := p.f.NewTermName; name != "" {
			kind := p.f.NewTermKind
			if kind == "" {
				kind = taxonomy.KindTag
			}
			created = append(created, newTerm{Kind: kind, Name: name})
		}
		if len(created) > 0 {
			if !a.can(ctx, authz.ActionTermManage) {
				notes = append(notes, saveNote{text: a.T(r, msgEntitiesTermsOwnerOnly)})
				created = nil
			}
		}
		for _, nt := range created {
			t, err := c.Terms.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: nt.Kind, Name: nt.Name})
			switch {
			case err == nil:
				ids = append(ids, t.ID)
			case errors.Is(err, taxonomy.ErrTermSlugConflict):
				notes = append(notes, saveNote{text: a.T(r, msgEntitiesTermExists, i18n.A("name", nt.Name))})
			default:
				notes = append(notes, saveNote{text: a.T(r, msgEntitiesTermCreateFail), failed: true})
			}
		}
		if err := c.Terms.ReplaceEntityTerms(ctx, e.ID, ids); err != nil {
			if errors.Is(err, ErrBranchUnsupported) {
				notes = append(notes, saveNote{text: a.T(r, msgBranchLiveOnly)})
			} else {
				a.logger().Error("replace entity terms failed", "err", err)
				notes = append(notes, saveNote{text: a.T(r, msgEntitiesTermsSaveFail), failed: true})
			}
		}
	}
	return notes
}

// statusNote is the note for a status or schedule change that failed: the live-only notice on a branch.
func (a *Admin) statusNote(r *http.Request, err error) saveNote {
	if errors.Is(err, ErrBranchUnsupported) {
		return saveNote{text: a.T(r, msgBranchLiveOnly)}
	}
	l := a.requestLocalizer(r)
	return saveNote{text: l.T(msgEntitiesStatusSetFail, i18n.A("reason", entityErrorText(l, err))), failed: true}
}

func (a *Admin) handleEntitySave(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	c := a.deps.Content
	prev := attrsMap(e.Attributes)
	p := a.readEntityForm(r, sc, prev, false)
	if r.PostFormValue("status") == "" {
		p.f.Status = string(e.Status)
	}
	if p.f.Locale == "" {
		p.f.Locale = e.Locale // a form without the field leaves the locale alone
	}
	p.f.ID, p.f.Version, p.f.Tabs = e.ID.String(), e.Version, a.entityTabsFor(r.Context(), e, "details")
	if usesVisualEditor(sc, e) {
		p.f.EditorURL = a.adminPath + "/entities/" + e.ID.String() + "/edit"
	}
	if schemaform.Structural(r.PostForm) {
		p.f.Errors = map[string]string{}
		a.renderEntityForm(w, r, http.StatusOK, p.f, e, sc, p.attrs, nil, p.parentID, p.authorID, p.picked)
		return
	}
	a.validateEntityForm(r, p, sc, e)
	a.validateLocale(r, p.f, e)
	if len(p.f.Errors) > 0 || len(p.errs) > 0 {
		a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, e, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
		return
	}
	if msg := a.heldExtras(r, p, e, sc); msg != "" {
		p.f.Errors["status"] = msg
		a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, e, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
		return
	}
	raw, _ := jsonx.Marshal(p.attrs)
	summary := "Updated in the admin"
	in := &entity.UpdateEntityInput{Name: &p.f.Name, Attributes: (*jsontext.Value)(&raw), ChangeSummary: &summary}
	if p.f.Locale != e.Locale {
		in.Locale = &p.f.Locale
	}
	if p.f.Slug != "" {
		in.Slug = &p.f.Slug
	}
	// Only a parent the editor actually changed is written: a form that posts
	// the parent it was opened with (even one the picker no longer lists) is a no-op.
	if schemaIsNested(sc) && r.PostForm["parent"] != nil && p.parentID != p.f.ParentOrig {
		if id, err := uuid.Parse(p.parentID); err == nil {
			in.ParentID = &id
		} else {
			in.ClearParent = true
		}
	}
	a.resolveAuthor(r, sc, p).apply(in)
	detail := map[string]any{"schema": sc.Slug}
	if in.Locale != nil {
		detail["locale"] = *in.Locale
	}
	updated, err := c.Entities.UpdateEntity(a.entityAuditCtx(r, detail), e.ID, actorID(r), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if errors.Is(err, entity.ErrEntityNotFound) {
			a.entityNotFound(w, r)
			return
		}
		if in.Locale != nil && errors.Is(err, entity.ErrSlugAlreadyExists) {
			p.f.Errors["locale"] = a.T(r, msgEntitiesLocaleSlugTaken)
			a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, e, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
			return
		}
		if a.entityFormError(r, p.f, err) {
			a.renderEntityForm(w, r, http.StatusUnprocessableEntity, p.f, e, sc, p.attrs, p.errs, p.parentID, p.authorID, p.picked)
			return
		}
		if a.sentForReview(w, r, e, err) {
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		a.serverErrorT(w, r, msgEntitiesSaveFail, err)
		return
	}
	updated.PublishedAt = e.PublishedAt
	msg := a.T(r, msgEntitiesSaved)
	kind := "success"
	if notes := a.afterSave(r, p, updated, sc, e.Status); len(notes) > 0 {
		msg, kind = msg+" "+notes.String(), notes.saveKind()
	}
	if updated.TookOwnership {
		msg += " " + a.tookOverNote(r, e.ID)
	}
	a.SetFlash(w, r, kind, msg)
	Redirect(w, r, a.adminPath+"/entities/"+e.ID.String())
}

// duplicateHref is the POST address of the Duplicate item, "" when this
// caller or schema cannot duplicate or the site has no duplicator.
func (a *Admin) duplicateHref(r *http.Request, sc *entity.EntitySchema, id string) string {
	if a.deps.Content.Duplicator == nil || !canEditTranslations(r) || !entity.CanDuplicate(sc) {
		return ""
	}
	return a.adminPath + "/entities/" + id + "/duplicate"
}
