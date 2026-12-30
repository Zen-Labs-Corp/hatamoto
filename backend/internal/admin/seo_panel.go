package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/seopanel"
)

// The shared SEO panel (blog editor, entity form) is analysed by seopanel; this
// file adds what only the admin pages need: the schema-type select and the
// stores that make the preview match the live head.

type (
	seoInput  = seopanel.Input
	seoCheck  = seopanel.Check
	PanelMode = seopanel.PanelMode
)

const (
	checkPass = seopanel.CheckPass
	checkWarn = seopanel.CheckWarn
	checkFail = seopanel.CheckFail

	ModeBody     = seopanel.ModeBody
	ModeMetaOnly = seopanel.ModeMetaOnly
)

// SEO panel text: the check names (by check ID), the Schema tab options, the
// site placeholder and the term page's words. The panel template's words live
// in text_seo_panel.go.
var (
	msgSEOKeyword               = i18n.AM("admin.seo.keyword", "Focus keyword")
	msgSEOChkKeywordTitle       = i18n.AM("admin.seo.chk_keyword_title", "Keyword in title")
	msgSEOChkKeywordIntro       = i18n.AM("admin.seo.chk_keyword_intro", "Keyword in first paragraph")
	msgSEOChkKeywordDescription = i18n.AM("admin.seo.chk_keyword_description", "Keyword in description")
	msgSEOChkKeywordSlug        = i18n.AM("admin.seo.chk_keyword_slug", "Keyword in address")
	msgSEOChkKeywordHeading     = i18n.AM("admin.seo.chk_keyword_heading", "Keyword in a subheading")
	msgSEOChkKeywordUse         = i18n.AM("admin.seo.chk_keyword_use", "Keyword use")
	msgSEOChkHeadings           = i18n.AM("admin.seo.chk_headings", "Headings")
	msgSEOChkImageAlt           = i18n.AM("admin.seo.chk_image_alt", "Image descriptions")
	msgSEOChkLinksInternal      = i18n.AM("admin.seo.chk_links_internal", "Internal links")
	msgSEOChkLinksExternal      = i18n.AM("admin.seo.chk_links_external", "External links")
	msgSEOChkLength             = i18n.AM("admin.seo.chk_length", "Length")
	msgSEOChkReadability        = i18n.AM("admin.seo.chk_readability", "Readability")
	msgSEOChkQuestionHeadings   = i18n.AM("admin.seo.chk_question_headings", "Question headings")
	msgSEOChkDirectAnswers      = i18n.AM("admin.seo.chk_direct_answers", "Short direct answers")
	msgSEOChkLead               = i18n.AM("admin.seo.chk_lead", "Opening summary")
	msgSEOChkFAQ                = i18n.AM("admin.seo.chk_faq", "FAQ block")
	msgSEOChkLLMs               = i18n.AM("admin.seo.chk_llms", "llms.txt")
	msgSEOSiteName              = i18n.AM("admin.seo.site_name", "Site name")
	msgSEOSchemaDefaultType     = i18n.AM("admin.seo.schema_default_type", "Use type default ({type})")
	msgSEOSchemaDefaultFixed    = i18n.AM("admin.seo.schema_default_fixed", "Use type default (the type's schema)")
	msgSEONodeDefaultAuto       = i18n.AM("admin.seo.node_default_auto", "Use schema default (Auto)")
	msgSEONodeDefaultOn         = i18n.AM("admin.seo.node_default_on", "Use schema default (On)")
	msgSEONodeDefaultOff        = i18n.AM("admin.seo.node_default_off", "Use schema default (Off)")
	msgSEONodeOn                = i18n.AM("admin.seo.node_on", "On")
	msgSEONodeOff               = i18n.AM("admin.seo.node_off", "Off")
	msgSEOTermJSONLDNote        = i18n.AM("admin.seo.term_jsonld_note", "The public archive page adds its own structured data: a collection page and breadcrumbs.")
	msgSEONounTerm              = i18n.AM("admin.seo.noun_term", "term")
)

// seoCheckNames are the admin words of the panel's check names, by the stable
// check ID seopanel gives them. Messages stay seopanel's (8a6c2).
var seoCheckNames = map[string]string{
	"keyword": msgSEOKeyword, "keyword-title": msgSEOChkKeywordTitle, "keyword-intro": msgSEOChkKeywordIntro,
	"keyword-description": msgSEOChkKeywordDescription, "keyword-slug": msgSEOChkKeywordSlug,
	"keyword-heading": msgSEOChkKeywordHeading, "keyword-density": msgSEOChkKeywordUse,
	"headings": msgSEOChkHeadings, "image-alt": msgSEOChkImageAlt, "links-internal": msgSEOChkLinksInternal,
	"links-external": msgSEOChkLinksExternal, "length": msgSEOChkLength, "readability": msgSEOChkReadability,
	"question-headings": msgSEOChkQuestionHeadings, "direct-answers": msgSEOChkDirectAnswers,
	"lead": msgSEOChkLead, "faq": msgSEOChkFAQ, "llms": msgSEOChkLLMs,
}

// nameChecks words the check names in l's language; an unknown ID keeps
// seopanel's English name.
func nameChecks(l i18n.Localizer, cs []seoCheck) {
	for i := range cs {
		if id, ok := seoCheckNames[cs[i].ID]; ok {
			cs[i].Name = l.T(id)
		}
	}
}

// seoPanel is the analysis plus the Schema tab's form fields.
type seoPanel struct {
	seopanel.Panel
	// L is the language of the panel's words (zero: English); the templates
	// read it through tr.
	L i18n.Localizer
	// Noun is what the panel's sentences call the thing ("post", "page",
	// "term"), in L's language.
	Noun string
	// ShowSchemaFields asks for the entry's schema type select and custom
	// JSON-LD box above the preview; SchemaTypes are the select's options.
	ShowSchemaFields bool
	SchemaTypes      []ui.Option
	// WebPageOptions and BreadcrumbOptions are the node switch selects: the
	// first option follows the schema, then On and Off.
	WebPageOptions, BreadcrumbOptions []ui.Option
	// TitleSuffix is " <sep> <site name>", what the exact-title switch says it
	// leaves out.
	TitleSuffix string
}

func buildPanel(l i18n.Localizer, in seoInput, noun string) seoPanel {
	l = orEnglish(l)
	sep := seo.DefaultSeparator
	if in.SEO != nil && in.SEO.Separator != "" {
		sep = in.SEO.Separator
	}
	site := strings.TrimSpace(in.SiteName)
	if site == "" {
		site = l.T(msgSEOSiteName)
	}
	p := seoPanel{Panel: seopanel.Build(in), L: l, Noun: noun, TitleSuffix: " " + sep + " " + site}
	nameChecks(l, p.SEO)
	nameChecks(l, p.Answer)
	return p
}

// withSchemaFields turns the Schema tab's fields on for the form that shows
// them. The select's first option names the @type the entry gets without an
// override.
func (p *seoPanel) withSchemaFields(sc *entity.EntitySchema, in seoInput) {
	l := orEnglish(p.L)
	st, _ := sc.URLSettings()
	label := l.T(msgSEOSchemaDefaultFixed)
	if !entity.SchemaFixesJSONLDType(sc) {
		def := st.SchemaOrgType
		if def == "" {
			if def = legacySchemaTypes[sc.Slug]; def == "" {
				def = "Thing"
			}
		}
		label = l.T(msgSEOSchemaDefaultType, i18n.A("type", def))
	}
	p.ShowSchemaFields, p.CustomJSONLD = true, in.CustomJSONLD
	p.SchemaTypes = []ui.Option{{Value: "", Label: label, Selected: in.SchemaType == ""}}
	for _, t := range entity.AllowedSchemaOrgTypes {
		p.SchemaTypes = append(p.SchemaTypes, ui.Option{Value: t, Label: t, Selected: in.SchemaType == t})
	}
	p.WebPageOptions = entrySwitchOptions(l, st.EmitWebPage, in.JSONLDWebPage)
	p.BreadcrumbOptions = entrySwitchOptions(l, st.EmitBreadcrumb, in.JSONLDBreadcrumb)
}

// entrySwitchOptions are the choices of an entry's node switch. The first one
// names what the schema does without an override.
func entrySwitchOptions(l i18n.Localizer, schema entity.NodeSwitch, current string) []ui.Option {
	def := msgSEONodeDefaultAuto
	switch schema {
	case entity.NodeSwitchOn:
		def = msgSEONodeDefaultOn
	case entity.NodeSwitchOff:
		def = msgSEONodeDefaultOff
	}
	return []ui.Option{
		{Value: "", Label: l.T(def), Selected: current == ""},
		{Value: string(entity.NodeSwitchOn), Label: l.T(msgSEONodeOn), Selected: current == string(entity.NodeSwitchOn)},
		{Value: string(entity.NodeSwitchOff), Label: l.T(msgSEONodeOff), Selected: current == string(entity.NodeSwitchOff)},
	}
}

// withSEOSettings fills in what the preview needs to match the live head: the
// stored SEO settings, the type and the site name. A missing store or a read
// error leaves the preview on the entry's own values.
func (a *Admin) withSEOSettings(r *http.Request, in *seoInput, schemaSlug string) {
	if a.deps.SEO == nil {
		return
	}
	set, err := a.deps.SEO.Get(r.Context())
	if err != nil {
		return
	}
	in.SEO, in.SchemaSlug = &set, schemaSlug
	if a.deps.Site != nil {
		if cfg, err := a.deps.Site.Get(r.Context()); err == nil && cfg != nil {
			in.SiteName, in.Tagline, in.LogoURL = cfg.CompanyName, cfg.Tagline, cfg.LogoURL
		}
	}
}

// markHome flags the preview as the homepage's when id is the entity the site
// serves at "/": the chosen one, or while none is chosen the page the public
// site falls back to. Without the stores it leaves the preview alone.
func (a *Admin) markHome(ctx context.Context, in *seoInput, id uuid.UUID) {
	if id == uuid.Nil {
		return
	}
	if a.deps.Site != nil {
		if cfg, err := a.deps.Site.Get(ctx); err == nil && cfg != nil && cfg.HomepageEntityID != uuid.Nil {
			in.Home = cfg.HomepageEntityID == id
			return
		}
	}
	if a.deps.Growth.Explain == nil {
		return
	}
	if ex, err := a.deps.Growth.Explain.ExplainURL(ctx, "/"); err == nil {
		in.Home = ex.Page.EntityID == id.String()
	}
}
