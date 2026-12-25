package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/logutil"
	"hatamoto.dev/core/internal/seopanel"
	"hatamoto.dev/sdk"
)

// answerDraftWindow is how long one press may take: the plugin's longest allowed
// call plus the host's own work (ADR 0019 s4).
const answerDraftWindow = time.Duration(sdk.MaxRewriteTimeoutMS)*time.Millisecond + 7*time.Second

// answerStageBudget is the time staging gets once the plugin has answered. It
// does not depend on how long the plugin took.
const answerStageBudget = 5 * time.Second

// answerDraftOutcome is how one press ended: the audit word and the flash.
type answerDraftOutcome struct{ result, kind, message string }

// handleAnswerDraft asks the rewrite plugin for better wording of a page's
// skipped sentences and stages the result as one suggested edit for review.
// Nothing is published (ADR 0019).
func (a *Admin) handleAnswerDraft(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionPluginChangesetReview) {
		return
	}
	store := a.deps.Content.Entities
	if store == nil {
		a.unavailable(w, r, "Analytics")
		return
	}
	list := a.adminPath + "/analytics/answers"
	drafter := a.deps.Growth.AnswerDrafts
	if drafter == nil {
		a.answerDraftDone(w, r, list, answerDraftFlash(ErrAnswerNoSource, ""))
		return
	}
	back := sectionHref(list, r.URL.Query())
	id, err := uuid.Parse(r.PostFormValue("page"))
	if err != nil {
		a.notFound(w, r, "Page", back, "Back to Answers")
		return
	}
	ctx := r.Context()
	e, err := store.GetEntity(ctx, id)
	switch {
	case errors.Is(err, entity.ErrEntityNotFound) || (err == nil && (e == nil || !a.canEntity(ctx, authz.ActionEntityRead, e))):
		a.notFound(w, r, "Page", back, "Back to Answers")
		return
	case err != nil:
		a.serverError(w, r, "answers: page read failed", err)
		return
	}
	page := list + "?page=" + id.String()
	plugin, n := drafter.Source()
	if n != 1 {
		a.answerDraftDone(w, r, page, answerDraftFlash(ErrAnswerNoSource, ""))
		return
	}
	title := a.pluginTitle(plugin)
	release, ok := drafter.Begin(id)
	if !ok {
		a.answerDraftDone(w, r, page, answerDraftOutcome{"", "error", "A draft is being made for this page. Wait for it to finish."})
		return
	}
	defer release()

	sent, applied := 0, 0
	out := a.answerDraftRun(w, r, drafter, plugin, title, e, &sent, &applied)
	a.audit(r, "answers.draft", id.String(), map[string]any{"plugin": plugin, "sent": sent, "applied": applied, "result": out.result})
	a.answerDraftDone(w, r, page, out)
}

// answerDraftRun is one press after the source and the lock are settled. It
// reports how many sentences it sent and how many rewrites it placed.
func (a *Admin) answerDraftRun(w http.ResponseWriter, r *http.Request, drafter AnswerDrafter, plugin, title string, e *entity.Entity, sent, applied *int) answerDraftOutcome {
	// A press that was accepted finishes even if the browser leaves (a second
	// click or a proxy abort would otherwise cancel a plugin call already paid for).
	detached := context.WithoutCancel(r.Context())
	ctx, cancel := context.WithTimeout(detached, answerDraftWindow)
	defer cancel()
	changed := answerDraftOutcome{"changed", "error", "The page changed since you opened it. Check the sentences and press again."}

	_, isOpen, err := drafter.OpenDraft(ctx, plugin, e.ID)
	switch {
	case err != nil:
		a.logger().Warn("answers: draft status read failed", "entity", e.ID.String(), "err", err)
		return answerDraftOutcome{"failed", "error", "The draft status could not be read. No draft was made."}
	case isOpen:
		return answerDraftFlash(ErrAnswerDraftOpen, title)
	}
	body, blocks := entityBody(e)
	qa := seopanel.PageQuotability(body, e.Locale)
	if blocks || !qa.HasText() {
		return changed
	}
	cands, skipped := answerCandidates(qa, body)
	if len(cands) == 0 || candidateSum(cands) != r.PostFormValue("sum") {
		return changed
	}

	in := sdk.AnswersRewriteValue{Locale: e.Locale, Sentences: make([]sdk.RewriteSentence, len(cands))}
	for i, c := range cands {
		in.Sentences[i] = sdk.RewriteSentence{ID: c.ID, Text: c.Text, Reason: c.Reason, Phrase: c.Phrase}
	}
	*sent = len(cands)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(answerDraftWindow + 10*time.Second))
	texts, err := drafter.Rewrite(ctx, plugin, in)
	if err != nil {
		return answerDraftFlash(err, title)
	}

	byID := map[string]string{}
	for _, t := range texts {
		if _, seen := byID[t.ID]; !seen {
			byID[t.ID] = t.Text
		}
	}
	var rws []seopanel.Rewrite
	for _, c := range cands {
		if nw, ok := byID[c.ID]; ok {
			rws = append(rws, seopanel.Rewrite{Old: c.Text, New: nw})
		}
	}
	newBody, done := seopanel.ApplyRewrites(body, rws)
	for _, d := range done {
		if d {
			*applied++
		}
	}
	if *applied == 0 {
		return answerDraftOutcome{"none-placed", "error", "The rewrite plugin answered, but none of its rewrites could be placed. No draft was made."}
	}

	attr := "content"
	if str(attrsMap(e.Attributes), attr) == "" {
		attr = "body"
	}
	stageCtx, stageCancel := context.WithTimeout(detached, answerStageBudget)
	defer stageCancel()
	// The suggestion carries the whole body and approving it overwrites the live
	// one, so edits made while the plugin was working must not be lost.
	fresh, err := a.deps.Content.Entities.GetEntity(stageCtx, e.ID)
	switch {
	case errors.Is(err, entity.ErrEntityNotFound):
		return changed
	case err != nil:
		a.logger().Warn("answers: page re-read failed", "entity", e.ID.String(), "plugin", plugin, "err", logutil.Line(err.Error()))
		return answerDraftOutcome{"stage-failed", "error", "The rewrite plugin answered, but the draft could not be saved. No draft was made."}
	}
	if now, nowBlocks := entityBody(fresh); nowBlocks || now != body {
		return changed
	}
	if _, err := drafter.StageDraft(stageCtx, plugin, e, attr, newBody); err != nil {
		if errors.Is(err, ErrAnswerDraftOpen) || errors.Is(err, ErrAnswerDraftOwn) {
			return answerDraftFlash(err, title)
		}
		a.logger().Warn("answers: draft staging failed", "entity", e.ID.String(), "plugin", plugin, "err", logutil.Line(err.Error()))
		return answerDraftOutcome{"stage-failed", "error", "The rewrite plugin answered, but the draft could not be saved. No draft was made."}
	}
	return answerDraftOutcome{"staged", "success", "Draft ready: " + strconv.Itoa(*applied) + " of " + strconv.Itoa(skipped) + " skipped sentences rewritten, " + strconv.Itoa(skipped-*applied) + " left as it was."}
}

// answerDraftFlash maps what a drafter returned onto the audit word and the
// message. The message never carries the error's own text: a plugin's error may
// quote the sentences it was sent.
func answerDraftFlash(err error, title string) answerDraftOutcome {
	switch {
	case errors.Is(err, ErrAnswerNoSource):
		return answerDraftOutcome{"failed", "error", "No rewrite plugin is installed. No draft was made."}
	case errors.Is(err, ErrAnswerRewriteTimeout):
		return answerDraftOutcome{"timeout", "error", "The rewrite plugin did not answer in time. No draft was made."}
	case errors.Is(err, ErrAnswerRewriteBusy):
		return answerDraftOutcome{"busy", "error", "The rewrite plugin is busy. Try again in a moment. No draft was made."}
	case errors.Is(err, ErrAnswerRewritePaused):
		return answerDraftOutcome{"paused", "error", "The rewrite plugin is paused after repeated failures. Try again in a minute. No draft was made."}
	case errors.Is(err, ErrAnswerDraftOpen):
		return answerDraftOutcome{"open", "error", "“" + title + "” already has a suggestion waiting for review on this page. No draft was made."}
	case errors.Is(err, ErrAnswerDraftOwn):
		return answerDraftOutcome{"own", "error", "“" + title + "” made this page, so it does not suggest edits to it. No draft was made."}
	}
	return answerDraftOutcome{"failed", "error", "The rewrite plugin did not answer. No draft was made."}
}

// answerDraftDone sets the flash and sends the reviewer back to the page.
func (a *Admin) answerDraftDone(w http.ResponseWriter, r *http.Request, to string, out answerDraftOutcome) {
	a.SetFlash(w, r, out.kind, out.message)
	http.Redirect(w, r, to, http.StatusSeeOther)
}
