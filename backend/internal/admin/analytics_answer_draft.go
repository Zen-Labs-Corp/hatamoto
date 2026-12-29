package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seopanel"
	"hatamoto.dev/sdk"
)

// AnswerDrafter is the rewrite source behind "Make a draft" on the Answers page
// detail (ADR 0019). Nil means no source: reviewers see the hint and the POST
// is refused.
type AnswerDrafter interface {
	// Source names the one rewrite plugin; plugin is valid only when n == 1.
	Source() (plugin string, n int)
	// Ungranted names an installed rewrite plugin that has not been granted
	// answers.rewrite yet, "" for none.
	Ungranted() string
	// OpenDraft is the plugin's open suggestion on the entry, if any.
	OpenDraft(ctx context.Context, plugin string, entry uuid.UUID) (AnswerOpenDraft, bool, error)
	// Rewrite asks the plugin for better wording. Its errors are the ErrAnswerRewrite* values.
	Rewrite(ctx context.Context, plugin string, in sdk.AnswersRewriteValue) ([]sdk.RewriteText, error)
	// StageDraft stages body as the plugin's suggested edit of attr on the entity.
	// Its errors include ErrAnswerDraftOpen and ErrAnswerDraftOwn.
	StageDraft(ctx context.Context, plugin string, e *entity.Entity, attr, body string) (changesetID int64, err error)
	// Begin takes the per-process, per-entry press lock; ok is false when it is held.
	Begin(entry uuid.UUID) (release func(), ok bool)
}

// AnswerOpenDraft is a staged changeset holding an open suggestion.
type AnswerOpenDraft struct {
	ChangesetID int64
	ExpiresAt   time.Time
}

// The errors an AnswerDrafter returns, so this package never imports the plugin host.
var (
	ErrAnswerNoSource       = errors.New("admin: no rewrite plugin")
	ErrAnswerRewriteTimeout = errors.New("admin: the rewrite plugin timed out")
	ErrAnswerRewriteBusy    = errors.New("admin: the rewrite plugin is busy")
	ErrAnswerRewritePaused  = errors.New("admin: the rewrite plugin is paused")
	ErrAnswerRewriteFailed  = errors.New("admin: the rewrite plugin failed")
	ErrAnswerDraftOpen      = errors.New("admin: the plugin has an open suggestion on this page")
	ErrAnswerDraftOwn       = errors.New("admin: the plugin made this page")
)

// answerCandidate is one skipped sentence that can be sent for a rewrite.
type answerCandidate struct{ ID, Text, Reason, Phrase string }

// answerCandidates are the skipped sentences that fit the plugin's input limit and
// can be placed in the body, the first sdk.MaxRewriteSentences in page order. Ids are
// "s<index in qa.Sentences>". skipped counts every skipped sentence.
func answerCandidates(qa seopanel.Quotability, body string) (c []answerCandidate, skipped int) {
	var idx []int
	var texts []string
	for i, s := range qa.Sentences {
		if s.Quotable {
			continue
		}
		skipped++
		if len(s.Text) <= sdk.MaxRewriteSentenceBytes {
			idx, texts = append(idx, i), append(texts, s.Text)
		}
	}
	spots := seopanel.RewriteSpots(body, texts)
	for k, i := range idx {
		if !spots[k] {
			continue
		}
		if len(c) == sdk.MaxRewriteSentences {
			break
		}
		s := qa.Sentences[i]
		c = append(c, answerCandidate{ID: "s" + strconv.Itoa(i), Text: s.Text, Reason: s.Reason, Phrase: s.Phrase})
	}
	return c, skipped
}

// candidateSum fingerprints what is sent, so the press can tell that the page
// changed since it was shown.
func candidateSum(c []answerCandidate) string {
	texts := make([]string, len(c))
	for i, x := range c {
		texts[i] = x.Text
	}
	sum := sha256.Sum256([]byte(strings.Join(texts, "\x00")))
	return hex.EncodeToString(sum[:])[:16]
}

// answerDraftView is the "Make a draft" part of the Fixes card.
type answerDraftView struct {
	Show              bool // the viewer holds plugin.changeset.review
	CanPress          bool
	Action, Page, Sum string
	ReviewHref        string
	Line              string // the one line shown with the buttons, "" for none
}

// answerDraftView says what the Fixes card offers a reviewer. Everything here
// only reads: nothing is sent to a plugin and nothing is staged.
func (a *Admin) answerDraftView(ctx context.Context, e *entity.Entity, qa seopanel.Quotability, body string) *answerDraftView {
	v := &answerDraftView{}
	if !a.can(ctx, authz.ActionPluginChangesetReview) {
		return v
	}
	v.Show = true
	if qa.Total == qa.Quotable { // nothing was skipped
		return v
	}
	var plugin string
	n := 0
	drafter := a.deps.Growth.AnswerDrafts
	if drafter != nil {
		plugin, n = drafter.Source()
	}
	switch {
	case n == 0:
		v.Line = "Better wording needs a rewrite plugin. Install one under Plugins."
		if drafter != nil {
			if name := drafter.Ungranted(); name != "" {
				v.Line = "“" + a.pluginTitle(name) + "” can give better wording once it is allowed to. Turn on answers.rewrite on its Permissions tab under Plugins."
			}
		}
		return v
	case n > 1:
		v.Line = "More than one plugin offers better wording, so Make a draft is off. Keep one under Plugins."
		return v
	}
	title := "“" + a.pluginTitle(plugin) + "”"
	open, ok, err := drafter.OpenDraft(ctx, plugin, e.ID)
	switch {
	case err != nil:
		a.logger().Warn("answers: draft status read failed", "entity", e.ID.String(), "err", err)
		v.Line = "The draft status could not be read."
		return v
	case ok:
		v.ReviewHref = a.changesetURL(plugin, open.ChangesetID, "")
		v.Line = title + " has a suggestion waiting for review on this page. It is deleted on " + fmtDateTime(open.ExpiresAt) + " if nobody decides."
		return v
	}
	cands, skipped := answerCandidates(qa, body)
	switch {
	case len(cands) == 0:
		v.Line = "None of the " + strconv.Itoa(skipped) + " skipped sentences can be changed in place: each crosses a link or formatting, or appears more than once."
		if skipped == 1 {
			v.Line = "The skipped sentence cannot be changed in place: it crosses a link or formatting, or appears more than once."
		}
		return v
	case len(cands) == skipped:
		v.Line = "Make a draft sends " + countSentences(skipped, "the ") + " to " + title + "."
	default:
		v.Line = "Make a draft sends " + strconv.Itoa(len(cands)) + " of the " + strconv.Itoa(skipped) + " skipped sentences to " + title + "; the others cross a link or formatting, or appear more than once."
	}
	v.Line += " Nothing is published until you approve it."
	v.CanPress, v.Page, v.Sum = true, e.ID.String(), candidateSum(cands)
	v.Action = a.adminPath + "/analytics/answers/draft"
	return v
}

// countSentences is "the 3 skipped sentences" or "the skipped sentence".
func countSentences(n int, the string) string {
	if n == 1 {
		return the + "skipped sentence"
	}
	return the + strconv.Itoa(n) + " skipped sentences"
}
