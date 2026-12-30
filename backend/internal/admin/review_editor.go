package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/person"
)

// Admin text of the review banner on the entity editor and of the refusal of a
// held save.
var (
	msgEntitiesReviewStale        = i18n.AM("admin.entities.review_stale", "Your request is out of date: the entry changed after you sent it. Send it again to put it up for review.")
	msgEntitiesReviewSentBack     = i18n.AM("admin.entities.review_sent_back", "Sent back: {comment}")
	msgEntitiesReviewSentBackBy   = i18n.AM("admin.entities.review_sent_back_by", "Sent back by {name}: {comment}")
	msgEntitiesReviewWaitingMine  = i18n.AM("admin.entities.review_waiting_mine", "Waiting for review since {when}. Your change goes live when approved.")
	msgEntitiesReviewWaitingNamed = i18n.AM("admin.entities.review_waiting_named", "{name}'s change to this entry is waiting for review since {when}.")
	msgEntitiesReviewWaitingOther = i18n.AM("admin.entities.review_waiting_other", "Another change to this entry is waiting for review since {when}.")

	msgEntitiesHeldStatus      = i18n.AM("admin.entities.held_status", "the status")
	msgEntitiesHeldPublishDate = i18n.AM("admin.entities.held_publish_date", "the publish date")
	msgEntitiesHeldUnpublish   = i18n.AM("admin.entities.held_unpublish", "the scheduled unpublish")
	msgEntitiesHeldTerms       = i18n.AM("admin.entities.held_terms", "the terms")
	// msgEntitiesReviewSent is what a status change or schedule that was staged adds
	// to the save flash. It is a notice, not a failure: see saveNotes.saveKind.
	msgEntitiesReviewSent = i18n.AM("admin.entities.review_sent", "Sent for review.")
	// msgEntitiesReviewSentFlash is the flash after a save or publish that was staged.
	msgEntitiesReviewSentFlash = i18n.AM("admin.entities.review_sent_flash", "Sent for review. It goes live when a reviewer approves it.")
	// msgEntitiesReviewOwnPending is why a partial edit built from the live row is
	// refused while the viewer has a change of their own waiting for this entry.
	msgEntitiesReviewOwnPending = i18n.AM("admin.entities.review_own_pending", "You have a change waiting for review on this entry. Edit it in the editor, or withdraw it first, so it is not replaced.")

	msgEntitiesHeldExtras = i18n.AM("admin.entities.held_extras", "A change to {what} cannot be sent for review yet. Put it back as it was to send your other changes; what you typed is kept below.")
)

// reviewState is what an editor shows about review for one entry and viewer.
// The zero value is the editor as it is with review off.
type reviewState struct {
	SendsForReview bool         // the viewer's publish or update waits for a reviewer
	Pending        *PendingEdit // a change waiting (or sent back) for this entry
	Mine           bool         // the viewer sent it
	Banner         string       // what the editor says about the pending change
	Kind           string       // callout kind of the banner: info, or warning when sent back
}

// reviewStateFor reads what the editor of e says about review for the signed-in
// viewer. It is the zero value when the site has no review flow or e is new.
func (a *Admin) reviewStateFor(ctx context.Context, e *entity.Entity) reviewState {
	rv := a.deps.Review
	if rv == nil || e == nil {
		return reviewState{}
	}
	st := reviewState{SendsForReview: rv.Plan(ctx, e)}
	p, ok, err := rv.Pending(ctx, e.ID.String())
	if err != nil {
		a.logger().Error("review: read the pending change", "entity", e.ID, "err", err)
		return st
	}
	if !ok {
		return st
	}
	if u := userFrom(ctx); u != nil {
		st.Mine = p.Requester == u.ID
	}
	loc := a.siteLocation(ctx)
	l := a.ctxLocalizer(ctx)
	when := i18n.A("when", fmtWhen(p.Since.In(loc), time.Now().In(loc)))
	switch {
	case st.Mine && p.Stale:
		st.Pending, st.Banner, st.Kind = &p, l.T(msgEntitiesReviewStale), "warning"
	case st.Mine && p.Rejected:
		banner := l.T(msgEntitiesReviewSentBack, i18n.A("comment", p.Comment))
		if p.Reviewer != "" {
			banner = l.T(msgEntitiesReviewSentBackBy, i18n.A("name", p.Reviewer), i18n.A("comment", p.Comment))
		}
		st.Pending, st.Banner, st.Kind = &p, banner, "warning"
	case st.Mine:
		st.Pending, st.Banner, st.Kind = &p, l.T(msgEntitiesReviewWaitingMine, when), "info"
	case !p.Rejected:
		banner := l.T(msgEntitiesReviewWaitingOther, when)
		if p.RequesterName != "" {
			banner = l.T(msgEntitiesReviewWaitingNamed, i18n.A("name", p.RequesterName), when)
		}
		st.Pending, st.Banner, st.Kind = &p, banner, "info"
	}
	return st
}

// fmtWhen is a time as "10:42" on the same day as now, else with the date.
func fmtWhen(t, now time.Time) string {
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return fmtTime(t)
	}
	return fmtDateTime(t)
}

// withPendingChange returns e with the viewer's own pending change (name, slug,
// attributes) applied, for editing. Any other state returns e itself, and so does
// a change that is out of date: laid over the newer row it would revert it.
func withPendingChange(e *entity.Entity, st reviewState) *entity.Entity {
	if !st.Mine || st.Pending == nil || st.Pending.Payload == nil || st.Pending.Stale {
		return e
	}
	c := *e
	pl := st.Pending.Payload
	c.Name, c.Slug = pl.Name, pl.Slug
	if len(pl.Attributes) > 0 {
		c.Attributes = pl.Attributes
	}
	return &c
}

// sentForReview answers a save that was staged instead of written: a flash and a
// redirect to the entry's form. It reports whether it answered. A refusal
// (another person's change is waiting, ...) is not answered here: the form is
// re-rendered with what the user typed (entityFormError).
func (a *Admin) sentForReview(w http.ResponseWriter, r *http.Request, e *entity.Entity, err error) bool {
	return a.sentForReviewAt(w, r, a.adminPath+"/entities/"+e.ID.String(), err)
}

// sentForReviewAt is sentForReview for an editor that lives at another address.
func (a *Admin) sentForReviewAt(w http.ResponseWriter, r *http.Request, to string, err error) bool {
	switch {
	case errors.Is(err, entity.ErrSentForReview):
		a.flashT(w, r, "success", msgEntitiesReviewSentFlash)
	default:
		return false
	}
	Redirect(w, r, to)
	return true
}

// ownPendingBlocks reports whether a save of e built from the live row would
// replace a change the viewer has pending (waiting, sent back or out of date):
// the save would be held, and sending it supersedes that change.
func (a *Admin) ownPendingBlocks(ctx context.Context, e *entity.Entity) bool {
	rv, u := a.deps.Review, userFrom(ctx)
	if rv == nil || u == nil || !rv.Plan(ctx, e) {
		return false
	}
	p, ok, err := rv.Pending(ctx, e.ID.String())
	return err == nil && ok && p.Requester == u.ID
}

// heldExtras names what a posted save of a published entry would change that a
// review request does not carry: terms, a status change, the schedule and the
// scheduled unpublish. "" when the save is not held or carries nothing extra.
// The save is refused before anything is written, so nothing is dropped
// silently and nothing goes live without a reviewer.
func (a *Admin) heldExtras(r *http.Request, p *posted, e *entity.Entity, sc *entity.EntitySchema) string {
	rv := a.deps.Review
	if rv == nil || (e.Status != entity.StatusPublished && e.Status != entity.StatusScheduled) || !rv.Plan(r.Context(), e) {
		return ""
	}
	ctx := r.Context()
	l := a.requestLocalizer(r)
	var what []string
	want := entity.EntityStatus(p.f.Status)
	if sc.Slug != person.SchemaSlug && want != e.Status && entity.ValidStatus(want) {
		what = append(what, l.T(msgEntitiesHeldStatus))
	} else if want == entity.StatusScheduled {
		if at, err := time.ParseInLocation(scheduleLayout, p.f.Schedule, a.siteLocation(ctx)); err == nil && (e.PublishedAt == nil || !e.PublishedAt.Truncate(time.Minute).Equal(at.Truncate(time.Minute))) {
			what = append(what, l.T(msgEntitiesHeldPublishDate))
		}
	}
	if st := a.deps.Content.Unpublish; st != nil && p.f.UnpublishPosted {
		stored, _ := st.UnpublishFor(ctx, e.ID)
		at, err := time.ParseInLocation(scheduleLayout, p.f.UnpublishAt, a.siteLocation(ctx))
		switch {
		case p.f.UnpublishAt == "" && stored != nil:
			what = append(what, l.T(msgEntitiesHeldUnpublish))
		case p.f.UnpublishAt != "" && err == nil && (stored == nil || !stored.At.Truncate(time.Minute).Equal(at.Truncate(time.Minute)) || stored.RedirectTarget != p.f.UnpublishRedirect):
			what = append(what, l.T(msgEntitiesHeldUnpublish))
		}
	}
	if c := a.deps.Content; c.Terms != nil && p.termsSet && (len(p.f.NewTerms) > 0 || p.f.NewTermName != "" || a.termsChanged(ctx, e, p.picked)) {
		what = append(what, l.T(msgEntitiesHeldTerms))
	}
	if len(what) == 0 {
		return ""
	}
	return l.T(msgEntitiesHeldExtras, i18n.A("what", strings.Join(what, ", ")))
}

// termsChanged reports whether picked differs from the terms e has now.
func (a *Admin) termsChanged(ctx context.Context, e *entity.Entity, picked map[string]bool) bool {
	ts, err := a.deps.Content.Terms.ListTermsForEntity(ctx, e.ID)
	if err != nil {
		return true
	}
	if len(ts) != len(picked) {
		return true
	}
	for _, t := range ts {
		if !picked[t.ID.String()] {
			return true
		}
	}
	return false
}

// isReviewRefusal reports whether err is a refusal of the review gate that is an
// ordinary outcome, not a server fault: another person's change waits, the change
// or the change cannot be staged. ErrReviewHold is a policy, database or
// authorizer failure: it stays on the logged server-error path.
func isReviewRefusal(err error) bool {
	return errors.Is(err, entity.ErrReviewPending) || errors.Is(err, entity.ErrReviewUnsupported)
}

// saveNote is one sentence a save adds to its flash. sent marks the notice that a
// change was staged for review; failed marks a step that could not be done. The
// flash kind follows the flags, never the wording.
type saveNote struct {
	text         string
	sent, failed bool
}

// saveNotes are the notes of one save, in order.
type saveNotes []saveNote

// String joins the notes with spaces: the flash text after "Saved." or
// "Entity created.".
func (n saveNotes) String() string {
	parts := make([]string, len(n))
	for i, x := range n {
		parts[i] = x.text
	}
	return strings.Join(parts, " ")
}

// saveKind is the flash kind after a save: a notice that a change was sent for
// review alone is a success, any other note an error.
func (n saveNotes) saveKind() string {
	for _, x := range n {
		if !x.sent {
			return "error"
		}
	}
	return "success"
}

// createKind is the flash kind after a create: an error when a step failed.
func (n saveNotes) createKind() string {
	for _, x := range n {
		if x.failed {
			return "error"
		}
	}
	return "success"
}
