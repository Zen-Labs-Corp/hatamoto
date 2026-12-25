package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seopanel"
)

// maxAnswerFixes caps the Fixes list of the page detail.
const maxAnswerFixes = 8

// maxVaguePhrases is how many distinct vague phrases get their own fix line.
const maxVaguePhrases = 3

// answerSentence is one scored sentence of the page detail. Kind and Label are
// the hm/badge fields, so the estimate is never colour alone.
type answerSentence struct {
	Kind, Label string
	Text, Why   string
}

// answerPara is one paragraph of the page text.
type answerPara struct{ Sentences []answerSentence }

// answerDetail is the body of the Answers page detail.
type answerDetail struct {
	Name, Path string
	Stats      []ui.Stat // 30d fetches, 7d fetches, quotable facts
	State      string    // "" scored, "english", "blocks", "notext"
	Note       string    // the sentence shown for State, and "Not published: ..." for drafts
	Paras      []answerPara
	Fixes      []string
	EditHref   string // "" when the viewer cannot edit
	Draft      *answerDraftView
	Back       string
}

// answerParas groups the scored sentences by source paragraph, in body order.
func answerParas(qa seopanel.Quotability) []answerPara {
	var out []answerPara
	last := -1
	for _, s := range qa.Sentences {
		if len(out) == 0 || s.Para != last {
			out = append(out, answerPara{})
			last = s.Para
		}
		kind, label := "warning", "Likely skipped"
		if s.Quotable {
			kind, label = "success", "Likely quoted"
		}
		p := &out[len(out)-1]
		p.Sentences = append(p.Sentences, answerSentence{Kind: kind, Label: label, Text: s.Text, Why: reasonText(s)})
	}
	return out
}

// reasonText says in plain words why a sentence was scored the way it was.
func reasonText(s seopanel.Sentence) string {
	switch s.Reason {
	case seopanel.ReasonNumber:
		return "Has a number"
	case seopanel.ReasonDate:
		return "Has a date"
	case seopanel.ReasonNamed:
		return "Names someone or something"
	case seopanel.ReasonDefinition:
		return "Defines a term"
	case seopanel.ReasonVague:
		return "Vague: \"" + s.Phrase + "\""
	case seopanel.ReasonTooShort:
		return "Too short to quote on its own"
	case seopanel.ReasonTooLong:
		return "Too long to quote whole"
	case seopanel.ReasonNoFact:
		return "No number, date or name"
	}
	return ""
}

// sentenceCount is "1 sentence" or "N sentences".
func sentenceCount(n int) string {
	if n == 1 {
		return "1 sentence"
	}
	return strconv.Itoa(n) + " sentences"
}

// answerFixes derives the rule-based fixes: one line per vague phrase (the
// first few), one per other skip reason, then the failing page-level answer
// checks (question headings, short direct answers, opening summary).
func answerFixes(qa seopanel.Quotability, body string) []string {
	if !qa.HasText() {
		return nil
	}
	var phrases []string
	vague := map[string]int{}
	var tooLong, noFact, tooShort int
	for _, s := range qa.Sentences {
		switch s.Reason {
		case seopanel.ReasonVague:
			if vague[s.Phrase] == 0 {
				phrases = append(phrases, s.Phrase)
			}
			vague[s.Phrase]++
		case seopanel.ReasonTooLong:
			tooLong++
		case seopanel.ReasonNoFact:
			noFact++
		case seopanel.ReasonTooShort:
			tooShort++
		}
	}
	var out []string
	for i, p := range phrases {
		if i == maxVaguePhrases {
			break
		}
		out = append(out, "Replace \""+p+"\" with a number, a date or a name ("+sentenceCount(vague[p])+").")
	}
	if tooLong > 0 {
		out = append(out, "Split "+strconv.Itoa(tooLong)+" long "+plural(tooLong, "sentence", "sentences")+" into shorter ones, one fact each.")
	}
	if noFact > 0 {
		out = append(out, "Add a number, a date or a name to "+sentenceCount(noFact)+" that "+plural(noFact, "states", "state")+" no fact.")
	}
	if tooShort > 0 {
		out = append(out, "Expand "+strconv.Itoa(tooShort)+" very short "+plural(tooShort, "sentence", "sentences")+" into full statements.")
	}
	panel := seopanel.Build(seopanel.Input{Content: body, Mode: seopanel.ModeBody, NoKeyword: true, NoLLMs: true})
	for _, c := range panel.Answer {
		if c.Status == seopanel.CheckPass {
			continue
		}
		switch c.ID {
		case "question-headings", "direct-answers", "lead":
			out = append(out, c.Message)
		}
	}
	if len(out) > maxAnswerFixes {
		out = out[:maxAnswerFixes]
	}
	return out
}

// answersPageSelect serves the page detail (?page=<entity id>) of the Answers
// section and the list otherwise.
func (a *Admin) answersPageSelect(list http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("page") {
			a.handleAnswerPage(w, r)
			return
		}
		list(w, r)
	}
}

// handleAnswerPage shows one page's text sentence by sentence, with the fixes
// and the AI fetch counts. A page the viewer may not read is a 404.
func (a *Admin) handleAnswerPage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	stats, ok := a.agentStats()
	store := a.deps.Content.Entities
	if !ok || store == nil {
		a.unavailable(w, r, "Analytics")
		return
	}
	back := sectionHref(a.adminPath+"/analytics/answers", q)
	id, err := uuid.Parse(q.Get("page"))
	if err != nil {
		a.notFound(w, r, "Page", back, "Back to Answers")
		return
	}
	e, err := store.GetEntity(ctx, id)
	switch {
	case errors.Is(err, entity.ErrEntityNotFound) || (err == nil && (e == nil || !a.canEntity(ctx, authz.ActionEntityRead, e))):
		a.notFound(w, r, "Page", back, "Back to Answers")
		return
	case err != nil:
		a.serverError(w, r, "answers: page read failed", err)
		return
	}
	d7, d30, ferr := stats.EntityAIFetches(ctx, id, today())
	body := a.answerDetail(ctx, e, d7, d30, ferr)
	body.Back = back
	v := a.NewView(w, r, body.Name)
	v.Crumbs = a.areaCrumbs("ai-answers", Crumb{Label: body.Name})
	for i, c := range v.Crumbs {
		if c.Href == a.adminPath+"/analytics/answers" { // back to the list keeps the range
			v.Crumbs[i].Href = back
		}
	}
	v.AreaCarry = analyticsViewCarry(q)
	v.Data = &sectionPage{Title: body.Name, Lede: body.lede(), Body: body}
	a.Render(w, r, http.StatusOK, "analytics/answer", v)
}

func (d *answerDetail) lede() string {
	return d.Path + ". Each sentence is marked as likely quoted or likely skipped. A rule-based estimate for English text, not a prediction of what an AI tool will quote."
}

// answerDetail scores one page and gathers what the detail shows. A fetch
// count error shows "Not available" and leaves the rest of the page intact.
func (a *Admin) answerDetail(ctx context.Context, e *entity.Entity, d7, d30 int64, ferr error) *answerDetail {
	out := &answerDetail{Name: e.Name, Path: "/" + e.Slug}
	sc := e.Schema // GetEntity joined it
	if sc == nil {
		if store := a.deps.Content.Entities; store != nil {
			var err error
			if sc, err = store.GetSchema(ctx, e.SchemaID); err != nil {
				a.logger().Warn("answers: schema read failed", "entity", e.ID.String(), "err", err)
				sc = nil
			}
		}
		e.Schema = sc
	}
	if pp := a.deps.Content.PublicPath; pp != nil {
		if p := pp(ctx, e); p != "" {
			out.Path = p
		}
	}
	if out.Name == "" {
		out.Name = out.Path
	}
	fetch30, fetch7 := fmtNum(d30), fmtNum(d7)
	if ferr != nil {
		a.logger().Warn("answers: fetch counts failed", "entity", e.ID.String(), "err", ferr)
		fetch30, fetch7 = "Not available", "Not available"
	}
	facts := ui.Stat{Label: "Quotable facts", Value: "Not scored"}
	var scored *seopanel.Quotability
	body, blocks := entityBody(e)
	qa := seopanel.PageQuotability(body, e.Locale)
	switch {
	case blocks:
		out.State, out.Note = "blocks", "Built with blocks: this page is not scored yet."
	case !qa.Supported:
		out.State, out.Note = "english", "Quotability is checked for English text only."
	case !qa.HasText():
		out.State, out.Note = "notext", "This page has no paragraph text to score."
	default:
		out.Paras, out.Fixes = answerParas(qa), answerFixes(qa, body)
		scored = &qa
		pct, _ := qa.Percent()
		facts = ui.Stat{Label: "Quotable facts", Value: strconv.Itoa(qa.Quotable) + " of " + strconv.Itoa(qa.Total), Note: strconv.Itoa(pct) + "%"}
	}
	if e.Status != entity.StatusPublished {
		out.Note = strings.TrimSpace("Not published: AI agents cannot fetch this page. " + out.Note)
	}
	out.Stats = []ui.Stat{{Label: "AI fetches, last 30 days", Value: fetch30}, {Label: "AI fetches, last 7 days", Value: fetch7}, facts}
	if a.canEntity(ctx, authz.ActionEntityUpdate, e) {
		out.EditHref = a.entityEditHref(usesVisualEditor(sc, e), e.ID.String())
	}
	if scored != nil {
		out.Draft = a.answerDraftView(ctx, e, *scored, body)
	}
	return out
}
