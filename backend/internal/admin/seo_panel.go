package admin

import (
	"context"
	"net/http"
	"strconv"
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
	msgSEOPanelHeading          = i18n.AM("admin.seo.panel_heading", "SEO")
	msgSEOSearchChecks          = i18n.AM("admin.seo.search_checks", "Search checks")
	msgSEOViewSearchAnswer      = i18n.AM("admin.seo.view_search_answer", "Search and answer checks")
)

// seoCheckNames are the admin words of the panel's check names, by the stable
// check ID seopanel gives them.
var seoCheckNames = map[string]string{
	"keyword": msgSEOKeyword, "keyword-title": msgSEOChkKeywordTitle, "keyword-intro": msgSEOChkKeywordIntro,
	"keyword-description": msgSEOChkKeywordDescription, "keyword-slug": msgSEOChkKeywordSlug,
	"keyword-heading": msgSEOChkKeywordHeading, "keyword-density": msgSEOChkKeywordUse,
	"headings": msgSEOChkHeadings, "image-alt": msgSEOChkImageAlt, "links-internal": msgSEOChkLinksInternal,
	"links-external": msgSEOChkLinksExternal, "length": msgSEOChkLength, "readability": msgSEOChkReadability,
	"question-headings": msgSEOChkQuestionHeadings, "direct-answers": msgSEOChkDirectAnswers,
	"lead": msgSEOChkLead, "faq": msgSEOChkFAQ, "llms": msgSEOChkLLMs,
}

// SEO check messages, by seopanel Check.Code ("<check ID>.<variant>"). The
// English equals seopanel.MessageTemplates byte for byte; a message with {n}
// is a plural whose English one form equals other, as the panel prints today.
var (
	msgSEOMsgTitleEmpty             = i18n.AM("admin.seo.msg_title_empty", "Add a title.")
	msgSEOMsgTitleShort             = i18n.AP("admin.seo.msg_title_short", "Title is too short ({n} characters). Aim for 50 to 60.", "one", "Title is too short ({n} characters). Aim for 50 to 60.")
	msgSEOMsgTitleLonger            = i18n.AP("admin.seo.msg_title_longer", "Title could be longer ({n} characters). Aim for 50 to 60.", "one", "Title could be longer ({n} characters). Aim for 50 to 60.")
	msgSEOMsgTitleLong              = i18n.AP("admin.seo.msg_title_long", "Title may be cut off in results ({n} characters). Keep it under 60.", "one", "Title may be cut off in results ({n} characters). Keep it under 60.")
	msgSEOMsgTitleOk                = i18n.AP("admin.seo.msg_title_ok", "Title is {n} characters: a good length.", "one", "Title is {n} characters: a good length.")
	msgSEOMsgDescriptionEmpty       = i18n.AM("admin.seo.msg_description_empty", "No description. Write one of 120 to 160 characters.")
	msgSEOMsgDescriptionShort       = i18n.AP("admin.seo.msg_description_short", "Description is short ({n} characters). Aim for 120 to 160.", "one", "Description is short ({n} characters). Aim for 120 to 160.")
	msgSEOMsgDescriptionLong        = i18n.AP("admin.seo.msg_description_long", "Description may be cut off ({n} characters). Keep it under 160.", "one", "Description may be cut off ({n} characters). Keep it under 160.")
	msgSEOMsgDescriptionOk          = i18n.AP("admin.seo.msg_description_ok", "Description is {n} characters: a good length.", "one", "Description is {n} characters: a good length.")
	msgSEOMsgKeywordNone            = i18n.AM("admin.seo.msg_keyword_none", "No focus keyword set. Enter the phrase this entry should rank for.")
	msgSEOMsgKeywordTitlePass       = i18n.AM("admin.seo.msg_keyword_title_pass", "The keyword is in the title.")
	msgSEOMsgKeywordTitleFail       = i18n.AM("admin.seo.msg_keyword_title_fail", "The keyword is not in the title.")
	msgSEOMsgKeywordIntroPass       = i18n.AM("admin.seo.msg_keyword_intro_pass", "The keyword is in the first paragraph.")
	msgSEOMsgKeywordIntroFail       = i18n.AM("admin.seo.msg_keyword_intro_fail", "The keyword is not in the first paragraph.")
	msgSEOMsgKeywordDescriptionPass = i18n.AM("admin.seo.msg_keyword_description_pass", "The keyword is in the description.")
	msgSEOMsgKeywordDescriptionFail = i18n.AM("admin.seo.msg_keyword_description_fail", "The keyword is not in the description.")
	msgSEOMsgKeywordSlugPass        = i18n.AM("admin.seo.msg_keyword_slug_pass", "The keyword is in the address.")
	msgSEOMsgKeywordSlugFail        = i18n.AM("admin.seo.msg_keyword_slug_fail", "The keyword is not in the address.")
	msgSEOMsgKeywordHeadingPass     = i18n.AM("admin.seo.msg_keyword_heading_pass", "The keyword is in a subheading.")
	msgSEOMsgKeywordHeadingFail     = i18n.AM("admin.seo.msg_keyword_heading_fail", "The keyword is not in any subheading.")
	msgSEOMsgKeywordDensityNone     = i18n.AM("admin.seo.msg_keyword_density_none", "The keyword does not appear in the text.")
	msgSEOMsgKeywordDensityStuffing = i18n.AP("admin.seo.msg_keyword_density_stuffing", "The keyword appears {n} times: that reads as stuffing. Use it naturally.", "one", "The keyword appears {n} times: that reads as stuffing. Use it naturally.")
	msgSEOMsgKeywordDensityOk       = i18n.AP("admin.seo.msg_keyword_density_ok", "The keyword appears {n} times.", "one", "The keyword appears {n} times.")
	msgSEOMsgHeadingsNone           = i18n.AM("admin.seo.msg_headings_none", "No subheadings. Break a long entry up with H2 headings.")
	msgSEOMsgHeadingsShort          = i18n.AM("admin.seo.msg_headings_short", "A short entry needs no subheadings.")
	msgSEOMsgHeadingsH1             = i18n.AM("admin.seo.msg_headings_h1", "The body has an H1. The title is already the page's H1: use H2 and below.")
	msgSEOMsgHeadingsSkip           = i18n.AM("admin.seo.msg_headings_skip", "A heading jumps from H{from} to H{to}. Do not skip levels.")
	msgSEOMsgHeadingsOk             = i18n.AP("admin.seo.msg_headings_ok", "{n} subheadings in order.", "one", "{n} subheadings in order.")
	msgSEOMsgImageAltNone           = i18n.AM("admin.seo.msg_image_alt_none", "No images. A picture helps readers and search results.")
	msgSEOMsgImageAltMissing        = i18n.AP("admin.seo.msg_image_alt_missing", "{missing} of {n} images have no description (alt text).", "one", "{missing} of {n} images have no description (alt text).")
	msgSEOMsgImageAltOk             = i18n.AP("admin.seo.msg_image_alt_ok", "All {n} images have a description.", "one", "All {n} images have a description.")
	msgSEOMsgLinksInternalNone      = i18n.AM("admin.seo.msg_links_internal_none", "No links to other pages of your site.")
	msgSEOMsgLinksInternalOk        = i18n.AP("admin.seo.msg_links_internal_ok", "{n} links to your own pages.", "one", "{n} links to your own pages.")
	msgSEOMsgLinksExternalNone      = i18n.AM("admin.seo.msg_links_external_none", "No links to other sites. Cite a source where you can.")
	msgSEOMsgLinksExternalOk        = i18n.AP("admin.seo.msg_links_external_ok", "{n} links to other sites.", "one", "{n} links to other sites.")
	msgSEOMsgLengthShort            = i18n.AP("admin.seo.msg_length_short", "{n} words. Entries under 300 words rarely rank.", "one", "{n} words. Entries under 300 words rarely rank.")
	msgSEOMsgLengthMedium           = i18n.AP("admin.seo.msg_length_medium", "{n} words. 600 or more covers a topic better.", "one", "{n} words. 600 or more covers a topic better.")
	msgSEOMsgLengthOk               = i18n.AP("admin.seo.msg_length_ok", "{n} words (about {minutes} minutes to read).", "one", "{n} words (about {minutes} minutes to read).")
	msgSEOMsgReadabilityHard        = i18n.AM("admin.seo.msg_readability_hard", "Reading ease {score}: hard going. Use shorter sentences and words.")
	msgSEOMsgReadabilityFair        = i18n.AM("admin.seo.msg_readability_fair", "Reading ease {score}: fairly difficult.")
	msgSEOMsgReadabilityEasy        = i18n.AM("admin.seo.msg_readability_easy", "Reading ease {score}: easy to read.")
	msgSEOMsgQuestionHeadingsNone   = i18n.AM("admin.seo.msg_question_headings_none", "No subheading is phrased as a question. Assistants quote the answer under the question people ask.")
	msgSEOMsgQuestionHeadingsOk     = i18n.AP("admin.seo.msg_question_headings_ok", "{n} subheadings are questions.", "one", "{n} subheadings are questions.")
	msgSEOMsgDirectAnswersNone      = i18n.AM("admin.seo.msg_direct_answers_none", "Add a question heading, then answer it in a sentence or two.")
	msgSEOMsgDirectAnswersOk        = i18n.AM("admin.seo.msg_direct_answers_ok", "Every question is answered in a short paragraph (60 words or fewer) right under it.")
	msgSEOMsgDirectAnswersMissing   = i18n.AP("admin.seo.msg_direct_answers_missing", "{missing} of {n} questions are not followed by a short paragraph (60 words or fewer).", "one", "{missing} of {n} questions are not followed by a short paragraph (60 words or fewer).")
	msgSEOMsgLeadShort              = i18n.AM("admin.seo.msg_lead_short", "The first paragraph is very short. Open with a one or two sentence summary.")
	msgSEOMsgLeadLong               = i18n.AP("admin.seo.msg_lead_long", "The first paragraph is {n} words. Open with a summary of 60 words or fewer.", "one", "The first paragraph is {n} words. Open with a summary of 60 words or fewer.")
	msgSEOMsgLeadOk                 = i18n.AM("admin.seo.msg_lead_ok", "The entry opens with a short summary.")
	msgSEOMsgFaqOk                  = i18n.AP("admin.seo.msg_faq_ok", "{n} questions in FAQ blocks are published as FAQPage structured data.", "one", "{n} questions in FAQ blocks are published as FAQPage structured data.")
	msgSEOMsgFaqNone                = i18n.AM("admin.seo.msg_faq_none", "No FAQ block. Add one with / then FAQ to publish FAQPage structured data.")
	msgSEOMsgLlmsExcluded           = i18n.AM("admin.seo.msg_llms_excluded", "This entry is left out of /llms.txt. Tick the box in the sidebar to list it.")
	msgSEOMsgLlmsListed             = i18n.AM("admin.seo.msg_llms_listed", "This entry is listed in /llms.txt.")
	msgSEOMsgLlmsPending            = i18n.AM("admin.seo.msg_llms_pending", "This entry will be listed in /llms.txt once it is published.")
)

// seoCheckMessages maps a seopanel Check.Code to its message id.
var seoCheckMessages = map[string]string{
	"title.empty":              msgSEOMsgTitleEmpty,
	"title.short":              msgSEOMsgTitleShort,
	"title.longer":             msgSEOMsgTitleLonger,
	"title.long":               msgSEOMsgTitleLong,
	"title.ok":                 msgSEOMsgTitleOk,
	"description.empty":        msgSEOMsgDescriptionEmpty,
	"description.short":        msgSEOMsgDescriptionShort,
	"description.long":         msgSEOMsgDescriptionLong,
	"description.ok":           msgSEOMsgDescriptionOk,
	"keyword.none":             msgSEOMsgKeywordNone,
	"keyword-title.pass":       msgSEOMsgKeywordTitlePass,
	"keyword-title.fail":       msgSEOMsgKeywordTitleFail,
	"keyword-intro.pass":       msgSEOMsgKeywordIntroPass,
	"keyword-intro.fail":       msgSEOMsgKeywordIntroFail,
	"keyword-description.pass": msgSEOMsgKeywordDescriptionPass,
	"keyword-description.fail": msgSEOMsgKeywordDescriptionFail,
	"keyword-slug.pass":        msgSEOMsgKeywordSlugPass,
	"keyword-slug.fail":        msgSEOMsgKeywordSlugFail,
	"keyword-heading.pass":     msgSEOMsgKeywordHeadingPass,
	"keyword-heading.fail":     msgSEOMsgKeywordHeadingFail,
	"keyword-density.none":     msgSEOMsgKeywordDensityNone,
	"keyword-density.stuffing": msgSEOMsgKeywordDensityStuffing,
	"keyword-density.ok":       msgSEOMsgKeywordDensityOk,
	"headings.none":            msgSEOMsgHeadingsNone,
	"headings.short":           msgSEOMsgHeadingsShort,
	"headings.h1":              msgSEOMsgHeadingsH1,
	"headings.skip":            msgSEOMsgHeadingsSkip,
	"headings.ok":              msgSEOMsgHeadingsOk,
	"image-alt.none":           msgSEOMsgImageAltNone,
	"image-alt.missing":        msgSEOMsgImageAltMissing,
	"image-alt.ok":             msgSEOMsgImageAltOk,
	"links-internal.none":      msgSEOMsgLinksInternalNone,
	"links-internal.ok":        msgSEOMsgLinksInternalOk,
	"links-external.none":      msgSEOMsgLinksExternalNone,
	"links-external.ok":        msgSEOMsgLinksExternalOk,
	"length.short":             msgSEOMsgLengthShort,
	"length.medium":            msgSEOMsgLengthMedium,
	"length.ok":                msgSEOMsgLengthOk,
	"readability.hard":         msgSEOMsgReadabilityHard,
	"readability.fair":         msgSEOMsgReadabilityFair,
	"readability.easy":         msgSEOMsgReadabilityEasy,
	"question-headings.none":   msgSEOMsgQuestionHeadingsNone,
	"question-headings.ok":     msgSEOMsgQuestionHeadingsOk,
	"direct-answers.none":      msgSEOMsgDirectAnswersNone,
	"direct-answers.ok":        msgSEOMsgDirectAnswersOk,
	"direct-answers.missing":   msgSEOMsgDirectAnswersMissing,
	"lead.short":               msgSEOMsgLeadShort,
	"lead.long":                msgSEOMsgLeadLong,
	"lead.ok":                  msgSEOMsgLeadOk,
	"faq.ok":                   msgSEOMsgFaqOk,
	"faq.none":                 msgSEOMsgFaqNone,
	"llms.excluded":            msgSEOMsgLlmsExcluded,
	"llms.listed":              msgSEOMsgLlmsListed,
	"llms.pending":             msgSEOMsgLlmsPending,
}

// seoCheckMessage words one check message in l's language. An unknown code
// keeps seopanel's English. Plural reads the count args carries as "n"; a
// message with no count is read with T.
func seoCheckMessage(l i18n.Localizer, code string, args map[string]int, english string) string {
	id, ok := seoCheckMessages[code]
	if !ok {
		return english
	}
	as := make([]i18n.Arg, 0, len(args))
	for k, v := range args {
		if k != "n" {
			as = append(as, i18n.A(k, strconv.Itoa(v)))
		}
	}
	if n, ok := args["n"]; ok {
		return l.Plural(id, n, as...)
	}
	return l.T(id, as...)
}

// serpArgs are the numbers of a search-result length message: its count is the
// length; the "empty" messages show none.
func serpArgs(code string, n int) map[string]int {
	if strings.HasSuffix(code, ".empty") {
		return nil
	}
	return map[string]int{"n": n}
}

// wordChecks words the check names and messages in l's language; an unknown ID
// or code keeps seopanel's English.
func wordChecks(l i18n.Localizer, cs []seoCheck) {
	for i := range cs {
		if id, ok := seoCheckNames[cs[i].ID]; ok {
			cs[i].Name = l.T(id)
		}
		cs[i].Message = seoCheckMessage(l, cs[i].Code, cs[i].Args, cs[i].Message)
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
	wordChecks(l, p.SEO)
	wordChecks(l, p.Answer)
	p.SERP.TitleMsg = seoCheckMessage(l, p.SERP.TitleCode, serpArgs(p.SERP.TitleCode, p.SERP.TitleLen), p.SERP.TitleMsg)
	p.SERP.DescMsg = seoCheckMessage(l, p.SERP.DescCode, serpArgs(p.SERP.DescCode, p.SERP.DescLen), p.SERP.DescMsg)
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
