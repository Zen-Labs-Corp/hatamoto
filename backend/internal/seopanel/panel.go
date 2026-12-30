package seopanel

import (
	"maps"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/seo"
)

// The shared SEO panel (blog editor, entity form): a port of the React seo-analysis-panel
// (length checks, focus keyword, headings, images, links, readability) plus the
// answerability checks that make a post easy for an assistant to quote.
// It is pure: the handler feeds it the draft as posted and renders the result,
// so the panel on first load, after a save and after each background refresh is
// the same code.

// The statuses of a check.
const (
	CheckPass = "pass"
	CheckWarn = "warn"
	CheckFail = "fail"
)

// Check is one line of the panel.
//
// Code names the message ("<check ID>.<variant>", a key of MessageTemplates)
// and Args holds the numbers it shows, by placeholder name, so a caller can
// word the line in its own language. Message is the English text (MCP and logs
// read it) and equals the template filled with Args.
type Check struct {
	ID, Name, Status, Message string
	Code                      string
	Args                      map[string]int
}

// PanelMode says what the panel analyses.
type PanelMode int

const (
	// ModeBody runs every check, including the ones that read the body.
	ModeBody PanelMode = iota
	// ModeMetaOnly runs the search-result length checks and the keyword checks
	// on the title, description and address only. For content with no body
	// (taxonomy terms, entries without a text field).
	ModeMetaOnly
)

// Input is the draft as the panel sees it.
type Input struct {
	Title, MetaTitle, MetaDescription, Slug, Excerpt, Content string
	Keyword                                                   string
	// MetaTitleExact: MetaTitle is the whole <title>, without the site suffix.
	MetaTitleExact           bool
	Canonical, BaseURL, Path string
	// OGTitle, OGDescription and OGImage are the hand-written social values;
	// Social asks for the share card (entries do, terms do not).
	OGTitle, OGDescription, OGImage string
	Social                          bool
	InLLMs, Published               bool
	Mode                            PanelMode
	// NoKeyword and NoLLMs leave out the focus-keyword and llms.txt checks for
	// a form that has no such field to act on.
	NoKeyword, NoLLMs bool

	// SEO, when set, resolves the preview title and description with the same
	// function the public head uses, so the preview matches the live page.
	// SchemaSlug picks the type's templates.
	SEO                           *seo.Settings
	SchemaSlug, SiteName, Tagline string
	// LogoURL is the site logo, the share card image when nothing else is set.
	LogoURL string

	// Kind picks the template the preview resolves with; the zero value is
	// KindSingle, an entry. A term sets KindTaxonomy with TermKind (the
	// taxonomy slug) and Term (its name). Home previews the Home template and
	// wins over Kind.
	Kind     seo.Kind
	TermKind string
	Term     string
	Home     bool

	// SchemaType and CustomJSONLD are the entry's Schema tab values; only the
	// forms that show the tab (entity form, blog editor) set them.
	SchemaType, CustomJSONLD string
	// JSONLDWebPage and JSONLDBreadcrumb are the entry's node switches
	// ("", "on", "off"), shown on the same tab.
	JSONLDWebPage, JSONLDBreadcrumb string
}

type serpPreview struct {
	Title, URL, Description string
	TitleLen, DescLen       int
	TitleStatus, DescStatus string
	TitleMsg, DescMsg       string
	// TitleCode and DescCode name the length messages (keys of
	// MessageTemplates); their {n} is TitleLen / DescLen.
	TitleCode, DescCode string
}

// socialCard is the share card as the public head will carry it: the social
// title, description and image, each resolved hand-written > template or meta
// description > default. Show is false for forms with no social fields.
type socialCard struct {
	Show                            bool
	Title, Description, Image, Site string
}

// Panel is the analysis of one draft.
type Panel struct {
	SERP           serpPreview
	Card           socialCard
	SEO, Answer    []Check
	Words          int
	ReadingMinutes int
	FAQ            int
	// Pass, Warn, Fail and Total count every check the panel shows (the two
	// search-result length checks, the search checks and the answer checks).
	// Score turns the counts into one number.
	Pass, Warn, Fail, Total int
	// JSONLD is the structured data the published page will carry (pretty
	// printed), JSONLDType its type(s); empty when it cannot be built.
	JSONLD, JSONLDType string
	// JSONLDNote replaces the "no name" message when no preview is built.
	JSONLDNote string
	// CustomJSONLD is the value of the entry's custom JSON-LD box.
	CustomJSONLD string
}

type heading struct {
	Level int
	Text  string
}

// docStats is what the checks read out of the body's HTML.
type docStats struct {
	Text       string
	Words      int
	Headings   []heading
	Paragraphs []string // top-level paragraphs in order
	// AfterHeading[i] is the first paragraph after Headings[i] ("" when none).
	AfterHeading []string
	Images       int
	NoAlt        int
	Internal     int
	External     int
	FAQ          int
}

// countWords counts the words of plain text.
func countWords(s string) int { return len(strings.Fields(s)) }

// readingMinutes is the reading time at 200 words a minute, at least one.
func readingMinutes(words int) int { return max(1, (words+100)/200) }

func attrOf(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// skippedElement reports an element whose content is not body text: page
// chrome, code and inert markup.
func skippedElement(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "nav", "script", "style", "noscript", "template":
		return true
	}
	return false
}

// textOf returns the text of n. It leaves out skippedElement subtrees when skip is set.
func textOf(n *html.Node, skip bool) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if skip && skippedElement(n) {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && (n.Data == "br" || n.Data == "p" || n.Data == "li") {
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && n.Data != "span" && n.Data != "a" && n.Data != "strong" && n.Data != "em" {
			b.WriteByte(' ')
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// analyzeBody reads the body HTML. siteHost is the host that makes an absolute
// link internal.
func analyzeBody(content, siteHost string) docStats {
	return scanBody(content, siteHost, false)
}

// scanBody is analyzeBody. With skipChrome set, nav, script, style, noscript
// and template subtrees are ignored; the SEO checks do not set it, so their
// counts (links, images) still include navigation.
func scanBody(content, siteHost string, skipChrome bool) docStats {
	var st docStats
	text := func(n *html.Node) string { return textOf(n, skipChrome) }
	root, err := html.Parse(strings.NewReader(content))
	if err != nil {
		return st
	}
	st.Text = text(root)
	st.Words = countWords(st.Text)
	st.FAQ = len(entity.ExtractFAQItems(content))
	pendingHeading := -1
	inFAQ := false // a FAQ block's questions and answers are not outline headings or body paragraphs
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if skipChrome && skippedElement(n) {
			return
		}
		if n.Type == html.ElementNode && n.Data == "div" && strings.Contains(" "+attrOf(n, "class")+" ", " faq ") && !inFAQ {
			inFAQ = true
			defer func() { inFAQ = false }()
		}
		if n.Type == html.ElementNode && !inFAQ {
			switch n.Data {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				st.Headings = append(st.Headings, heading{Level: int(n.Data[1] - '0'), Text: text(n)})
				st.AfterHeading = append(st.AfterHeading, "")
				pendingHeading = len(st.Headings) - 1
			case "p":
				if t := text(n); t != "" {
					st.Paragraphs = append(st.Paragraphs, t)
					if pendingHeading >= 0 {
						st.AfterHeading[pendingHeading] = t
						pendingHeading = -1
					}
				}
			case "ul", "ol", "table", "blockquote":
				pendingHeading = -1
			}
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "img":
				st.Images++
				if strings.TrimSpace(attrOf(n, "alt")) == "" {
					st.NoAlt++
				}
			case "a":
				href := strings.TrimSpace(attrOf(n, "href"))
				switch {
				case href == "":
				case strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//"), strings.HasPrefix(href, "#"):
					st.Internal++
				default:
					if u, err := url.Parse(href); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
						if siteHost != "" && strings.EqualFold(u.Hostname(), siteHost) {
							st.Internal++
						} else {
							st.External++
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return st
}

// fleschReadingEase is the simplified Flesch score (0..100, higher is easier).
func fleschReadingEase(text string) int {
	words := countWords(text)
	sentences := 0
	for _, s := range strings.FieldsFunc(text, func(r rune) bool { return r == '.' || r == '!' || r == '?' }) {
		if strings.TrimSpace(s) != "" {
			sentences++
		}
	}
	if sentences == 0 || words == 0 {
		return 0
	}
	score := 206.835 - 1.015*float64(words)/float64(sentences) - 84.6*float64(syllables(text))/float64(words)
	return int(max(0, min(100, score+0.5)))
}

func syllables(text string) int {
	total := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		groups, inVowel := 0, false
		for _, r := range w {
			v := strings.ContainsRune("aeiouy", r)
			if v && !inVowel {
				groups++
			}
			inVowel = v
		}
		if strings.HasSuffix(w, "e") && groups > 1 {
			groups--
		}
		total += max(1, groups)
	}
	return total
}

func containsFold(text, needle string) bool {
	return needle != "" && strings.Contains(strings.ToLower(text), strings.ToLower(needle))
}

// questionHeading reports whether a heading is phrased as a question.
func questionHeading(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "?") {
		return true
	}
	first, _, _ := strings.Cut(strings.ToLower(s), " ")
	switch first {
	case "who", "what", "why", "how", "when", "where", "which", "can", "does", "do", "is", "are", "should", "will":
		return true
	}
	return false
}

func slugWords(s string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), "-"))
}

// messages are the English check messages by Code. {name} placeholders are
// filled from Check.Args; {n} is the count a message agrees with.
var messages = map[string]string{
	"title.empty":  "Add a title.",
	"title.short":  "Title is too short ({n} characters). Aim for 50 to 60.",
	"title.longer": "Title could be longer ({n} characters). Aim for 50 to 60.",
	"title.long":   "Title may be cut off in results ({n} characters). Keep it under 60.",
	"title.ok":     "Title is {n} characters: a good length.",

	"description.empty": "No description. Write one of 120 to 160 characters.",
	"description.short": "Description is short ({n} characters). Aim for 120 to 160.",
	"description.long":  "Description may be cut off ({n} characters). Keep it under 160.",
	"description.ok":    "Description is {n} characters: a good length.",

	"keyword.none":             "No focus keyword set. Enter the phrase this entry should rank for.",
	"keyword-title.pass":       "The keyword is in the title.",
	"keyword-title.fail":       "The keyword is not in the title.",
	"keyword-intro.pass":       "The keyword is in the first paragraph.",
	"keyword-intro.fail":       "The keyword is not in the first paragraph.",
	"keyword-description.pass": "The keyword is in the description.",
	"keyword-description.fail": "The keyword is not in the description.",
	"keyword-slug.pass":        "The keyword is in the address.",
	"keyword-slug.fail":        "The keyword is not in the address.",
	"keyword-heading.pass":     "The keyword is in a subheading.",
	"keyword-heading.fail":     "The keyword is not in any subheading.",
	"keyword-density.none":     "The keyword does not appear in the text.",
	"keyword-density.stuffing": "The keyword appears {n} times: that reads as stuffing. Use it naturally.",
	"keyword-density.ok":       "The keyword appears {n} times.",

	"headings.none":  "No subheadings. Break a long entry up with H2 headings.",
	"headings.short": "A short entry needs no subheadings.",
	"headings.h1":    "The body has an H1. The title is already the page's H1: use H2 and below.",
	"headings.skip":  "A heading jumps from H{from} to H{to}. Do not skip levels.",
	"headings.ok":    "{n} subheadings in order.",

	"image-alt.none":    "No images. A picture helps readers and search results.",
	"image-alt.missing": "{missing} of {n} images have no description (alt text).",
	"image-alt.ok":      "All {n} images have a description.",

	"links-internal.none": "No links to other pages of your site.",
	"links-internal.ok":   "{n} links to your own pages.",
	"links-external.none": "No links to other sites. Cite a source where you can.",
	"links-external.ok":   "{n} links to other sites.",

	"length.short":  "{n} words. Entries under 300 words rarely rank.",
	"length.medium": "{n} words. 600 or more covers a topic better.",
	"length.ok":     "{n} words (about {minutes} minutes to read).",

	"readability.hard": "Reading ease {score}: hard going. Use shorter sentences and words.",
	"readability.fair": "Reading ease {score}: fairly difficult.",
	"readability.easy": "Reading ease {score}: easy to read.",

	"question-headings.none": "No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
	"question-headings.ok":   "{n} subheadings are questions.",
	"direct-answers.none":    "Add a question heading, then answer it in a sentence or two.",
	"direct-answers.ok":      "Every question is answered in a short paragraph (60 words or fewer) right under it.",
	"direct-answers.missing": "{missing} of {n} questions are not followed by a short paragraph (60 words or fewer).",
	"lead.short":             "The first paragraph is very short. Open with a one or two sentence summary.",
	"lead.long":              "The first paragraph is {n} words. Open with a summary of 60 words or fewer.",
	"lead.ok":                "The entry opens with a short summary.",
	"faq.ok":                 "{n} questions in FAQ blocks are published as FAQPage structured data.",
	"faq.none":               "No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
	"llms.excluded":          "This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	"llms.listed":            "This entry is listed in /llms.txt.",
	"llms.pending":           "This entry will be listed in /llms.txt once it is published.",
}

// MessageTemplates returns a copy of the message table (Code -> English
// template).
func MessageTemplates() map[string]string { return maps.Clone(messages) }

// fill puts args into a template: "{name}" becomes the number.
func fill(tmpl string, args map[string]int) string {
	for k, v := range args {
		tmpl = strings.ReplaceAll(tmpl, "{"+k+"}", strconv.Itoa(v))
	}
	return tmpl
}

func check(id, name, status, variant string, args map[string]int) Check {
	code := id + "." + variant
	return Check{ID: id, Name: name, Status: status, Code: code, Args: args, Message: fill(messages[code], args)}
}

// Build runs every check on the draft.
func Build(in Input) Panel {
	host := ""
	if u, err := url.Parse(in.BaseURL); err == nil {
		host = u.Hostname()
	}
	st := analyzeBody(in.Content, host)
	title := strings.TrimSpace(in.MetaTitle)
	if title == "" {
		title = strings.TrimSpace(in.Title)
	}
	desc := strings.TrimSpace(in.MetaDescription)
	if desc == "" {
		desc = strings.TrimSpace(in.Excerpt)
	}
	// The length and keyword checks measure what the author typed; the
	// preview shows what the page head will carry, site suffix included.
	checked := title
	if in.SEO != nil {
		r := seo.Resolve(in.SEO, in.ResolverInput())
		title = strings.TrimSpace(r.Title)
		if r.Description != "" {
			desc = strings.TrimSpace(r.Description)
		}
	}
	meta := in.Mode == ModeMetaOnly
	p := Panel{Words: st.Words, ReadingMinutes: readingMinutes(st.Words), FAQ: st.FAQ}

	// Search-result preview and its length checks.
	addr := strings.TrimRight(in.BaseURL, "/") + in.Path
	if in.Canonical != "" {
		addr = in.Canonical
	}
	tl, dl := len([]rune(checked)), len([]rune(desc))
	p.SERP = serpPreview{Title: title, URL: addr, Description: desc, TitleLen: tl, DescLen: dl}
	switch {
	case tl == 0:
		p.SERP.TitleStatus, p.SERP.TitleCode = CheckFail, "title.empty"
	case tl < 30:
		p.SERP.TitleStatus, p.SERP.TitleCode = CheckFail, "title.short"
	case tl < 50:
		p.SERP.TitleStatus, p.SERP.TitleCode = CheckWarn, "title.longer"
	case tl > 60:
		p.SERP.TitleStatus, p.SERP.TitleCode = CheckWarn, "title.long"
	default:
		p.SERP.TitleStatus, p.SERP.TitleCode = CheckPass, "title.ok"
	}
	switch {
	case dl == 0:
		p.SERP.DescStatus, p.SERP.DescCode = CheckFail, "description.empty"
	case dl < 120:
		p.SERP.DescStatus, p.SERP.DescCode = CheckWarn, "description.short"
	case dl > 160:
		p.SERP.DescStatus, p.SERP.DescCode = CheckWarn, "description.long"
	default:
		p.SERP.DescStatus, p.SERP.DescCode = CheckPass, "description.ok"
	}
	p.SERP.TitleMsg = fill(messages[p.SERP.TitleCode], map[string]int{"n": tl})
	p.SERP.DescMsg = fill(messages[p.SERP.DescCode], map[string]int{"n": dl})

	if in.Social {
		p.Card = in.socialCard(title, desc)
	}

	// Focus keyword.
	kw := strings.TrimSpace(in.Keyword)
	if kw == "" {
		if !in.NoKeyword {
			p.SEO = append(p.SEO, check("keyword", "Focus keyword", CheckWarn, "none", nil))
		}
	} else {
		first := ""
		if len(st.Paragraphs) > 0 {
			first = st.Paragraphs[0]
		}
		yes := func(ok bool) (string, string) {
			if ok {
				return CheckPass, "pass"
			}
			return CheckFail, "fail"
		}
		s, m := yes(containsFold(checked, kw))
		p.SEO = append(p.SEO, check("keyword-title", "Keyword in title", s, m, nil))
		if !meta {
			s, m = yes(containsFold(first, kw))
			p.SEO = append(p.SEO, check("keyword-intro", "Keyword in first paragraph", s, m, nil))
		}
		s, m = yes(containsFold(desc, kw))
		p.SEO = append(p.SEO, check("keyword-description", "Keyword in description", s, m, nil))
		s, m = yes(strings.Contains(in.Slug, slugWords(kw)))
		p.SEO = append(p.SEO, check("keyword-slug", "Keyword in address", s, m, nil))
		if !meta {
			inHead := false
			for _, h := range st.Headings {
				inHead = inHead || containsFold(h.Text, kw)
			}
			s, m = yes(inHead)
			p.SEO = append(p.SEO, check("keyword-heading", "Keyword in a subheading", s, m, nil))
			n := strings.Count(strings.ToLower(st.Text), strings.ToLower(kw))
			switch {
			case n == 0:
				p.SEO = append(p.SEO, check("keyword-density", "Keyword use", CheckWarn, "none", nil))
			case st.Words > 0 && float64(n*countWords(kw))/float64(st.Words) > 0.03:
				p.SEO = append(p.SEO, check("keyword-density", "Keyword use", CheckWarn, "stuffing", map[string]int{"n": n}))
			default:
				p.SEO = append(p.SEO, check("keyword-density", "Keyword use", CheckPass, "ok", map[string]int{"n": n}))
			}
		}
	}

	if !meta {
		// Structure and content.
		p.SEO = append(p.SEO, headingCheck(st))
		switch {
		case st.Images == 0:
			p.SEO = append(p.SEO, check("image-alt", "Image descriptions", CheckWarn, "none", nil))
		case st.NoAlt > 0:
			p.SEO = append(p.SEO, check("image-alt", "Image descriptions", CheckFail, "missing", map[string]int{"missing": st.NoAlt, "n": st.Images}))
		default:
			p.SEO = append(p.SEO, check("image-alt", "Image descriptions", CheckPass, "ok", map[string]int{"n": st.Images}))
		}
		if st.Internal == 0 {
			p.SEO = append(p.SEO, check("links-internal", "Internal links", CheckWarn, "none", nil))
		} else {
			p.SEO = append(p.SEO, check("links-internal", "Internal links", CheckPass, "ok", map[string]int{"n": st.Internal}))
		}
		if st.External == 0 {
			p.SEO = append(p.SEO, check("links-external", "External links", CheckWarn, "none", nil))
		} else {
			p.SEO = append(p.SEO, check("links-external", "External links", CheckPass, "ok", map[string]int{"n": st.External}))
		}
		switch {
		case st.Words < 300:
			p.SEO = append(p.SEO, check("length", "Length", CheckFail, "short", map[string]int{"n": st.Words}))
		case st.Words < 600:
			p.SEO = append(p.SEO, check("length", "Length", CheckWarn, "medium", map[string]int{"n": st.Words}))
		default:
			p.SEO = append(p.SEO, check("length", "Length", CheckPass, "ok", map[string]int{"n": st.Words, "minutes": p.ReadingMinutes}))
		}
		if st.Words >= 30 {
			switch score := fleschReadingEase(st.Text); {
			case score < 30:
				p.SEO = append(p.SEO, check("readability", "Readability", CheckFail, "hard", map[string]int{"score": score}))
			case score < 50:
				p.SEO = append(p.SEO, check("readability", "Readability", CheckWarn, "fair", map[string]int{"score": score}))
			default:
				p.SEO = append(p.SEO, check("readability", "Readability", CheckPass, "easy", map[string]int{"score": score}))
			}
		}

		p.Answer = answerChecks(st, in)
	}
	p.tally()
	return p
}

// tally counts the statuses of every check on the panel.
func (p *Panel) tally() {
	p.Pass, p.Warn, p.Fail = 0, 0, 0
	count := func(status string) {
		switch status {
		case CheckPass:
			p.Pass++
		case CheckWarn:
			p.Warn++
		case CheckFail:
			p.Fail++
		}
	}
	count(p.SERP.TitleStatus)
	count(p.SERP.DescStatus)
	for _, c := range p.SEO {
		count(c.Status)
	}
	for _, c := range p.Answer {
		count(c.Status)
	}
	p.Total = p.Pass + p.Warn + p.Fail
}

// Score is a 0 to 100 summary of the checks: a pass counts 1, a warning 0.5 and
// a failure 0 of the Total, rounded to the nearest whole number. A panel with
// no checks scores 0. The counts stay the source of truth; the score only
// summarises them.
func (p Panel) Score() int {
	if p.Total == 0 {
		return 0
	}
	return (200*p.Pass + 100*p.Warn + p.Total) / (2 * p.Total)
}

// ScoreTone is the colour band of the score: "pass" from 80, "warn" from 50,
// else "fail"; "" when there are no checks.
func (p Panel) ScoreTone() string {
	switch s := p.Score(); {
	case p.Total == 0:
		return ""
	case s >= 80:
		return CheckPass
	case s >= 50:
		return CheckWarn
	}
	return CheckFail
}

// ToFix is how many checks are not passing.
func (p Panel) ToFix() int { return p.Warn + p.Fail }

func headingCheck(st docStats) Check {
	if len(st.Headings) == 0 {
		if st.Words > 300 {
			return check("headings", "Headings", CheckWarn, "none", nil)
		}
		return check("headings", "Headings", CheckPass, "short", nil)
	}
	prev := 1 // the title is the H1
	for _, h := range st.Headings {
		if h.Level == 1 {
			return check("headings", "Headings", CheckWarn, "h1", nil)
		}
		if h.Level > prev+1 {
			return check("headings", "Headings", CheckWarn, "skip", map[string]int{"from": prev, "to": h.Level})
		}
		prev = h.Level
	}
	return check("headings", "Headings", CheckPass, "ok", map[string]int{"n": len(st.Headings)})
}

// answerChecks are the answerability (AEO) checks.
func answerChecks(st docStats, in Input) []Check {
	var out []Check
	var questions, direct int
	for i, h := range st.Headings {
		if h.Level < 2 || !questionHeading(h.Text) {
			continue
		}
		questions++
		if a := st.AfterHeading[i]; a != "" && countWords(a) <= 60 {
			direct++
		}
	}
	if questions == 0 {
		out = append(out,
			check("question-headings", "Question headings", CheckWarn, "none", nil),
			check("direct-answers", "Short direct answers", CheckWarn, "none", nil))
	} else {
		out = append(out, check("question-headings", "Question headings", CheckPass, "ok", map[string]int{"n": questions}))
		if direct == questions {
			out = append(out, check("direct-answers", "Short direct answers", CheckPass, "ok", nil))
		} else {
			out = append(out, check("direct-answers", "Short direct answers", CheckWarn, "missing", map[string]int{"missing": questions - direct, "n": questions}))
		}
	}
	if n := len(st.Paragraphs); n > 0 {
		switch w := countWords(st.Paragraphs[0]); {
		case w < 10:
			out = append(out, check("lead", "Opening summary", CheckWarn, "short", nil))
		case w > 60:
			out = append(out, check("lead", "Opening summary", CheckWarn, "long", map[string]int{"n": w}))
		default:
			out = append(out, check("lead", "Opening summary", CheckPass, "ok", nil))
		}
	}
	if st.FAQ > 0 {
		out = append(out, check("faq", "FAQ block", CheckPass, "ok", map[string]int{"n": st.FAQ}))
	} else {
		out = append(out, check("faq", "FAQ block", CheckWarn, "none", nil))
	}
	switch {
	case in.NoLLMs:
	case !in.InLLMs:
		out = append(out, check("llms", "llms.txt", CheckWarn, "excluded", nil))
	case in.Published:
		out = append(out, check("llms", "llms.txt", CheckPass, "listed", nil))
	default:
		out = append(out, check("llms", "llms.txt", CheckPass, "pending", nil))
	}
	return out
}

// ResolverInput describes the page for the template resolver. Unless the input
// says otherwise the entry is a single page: the same kind the public head
// resolves it as.
func (in Input) ResolverInput() seo.Input {
	kind := in.Kind
	switch {
	case in.Home:
		kind = seo.KindHome
	case kind == "":
		kind = seo.KindSingle
	}
	vars := seo.Vars{Title: strings.TrimSpace(in.Title), SiteName: in.SiteName, Tagline: in.Tagline, Excerpt: in.Excerpt, Term: in.Term}
	if kind == seo.KindTaxonomy {
		vars.Archive = in.Term
	}
	return seo.Input{
		Kind:            kind,
		TermKind:        in.TermKind,
		SchemaSlug:      in.SchemaSlug,
		HandTitle:       strings.TrimSpace(in.MetaTitle),
		HandDescription: strings.TrimSpace(in.MetaDescription),
		TitleSet:        strings.TrimSpace(in.MetaTitle) != "",
		TitleExact:      in.MetaTitleExact,
		DescriptionSet:  strings.TrimSpace(in.MetaDescription) != "",
		Vars:            vars,
	}
}

// socialCard resolves the share card the way the public head does: a
// hand-written value wins, then the type or taxonomy social title template (not
// site-suffixed), then the resolved page title; the image is the entry's, then
// the type's default, the site default, then the site logo. A relative image is
// shown on the site address.
func (in Input) socialCard(title, desc string) socialCard {
	c := socialCard{Show: true, Title: strings.TrimSpace(in.OGTitle), Description: strings.TrimSpace(in.OGDescription), Image: strings.TrimSpace(in.OGImage), Site: in.SiteName}
	if in.SEO != nil && !in.SEO.Social.IsZero() {
		ri := in.ResolverInput()
		if c.Title == "" {
			c.Title = strings.TrimSpace(seo.SocialTitle(in.SEO, ri))
		}
		if c.Image == "" {
			c.Image = seo.SocialImage(in.SEO, ri)
		}
		if c.Image == "" {
			c.Image = in.SEO.Social.Image
		}
	}
	if c.Title == "" {
		c.Title = title
	}
	if c.Description == "" {
		c.Description = desc
	}
	if c.Image == "" {
		c.Image = render.ShareLogo(in.BaseURL, in.LogoURL)
	}
	if strings.HasPrefix(c.Image, "/") && !strings.HasPrefix(c.Image, "//") {
		c.Image = strings.TrimRight(in.BaseURL, "/") + c.Image
	}
	return c
}
