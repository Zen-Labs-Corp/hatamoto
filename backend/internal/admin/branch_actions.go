package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the action block of the Branch page.
var (
	msgBranchSendReview    = i18n.AM("admin.branch.send_review", "Send for review")
	msgBranchApprove       = i18n.AM("admin.branch.approve", "Approve")
	msgBranchSendBack      = i18n.AM("admin.branch.send_back", "Send back")
	msgBranchWithdraw      = i18n.AM("admin.branch.withdraw", "Withdraw request")
	msgBranchUndo          = i18n.AM("admin.branch.undo", "Undo merge")
	msgBranchDiscard       = i18n.AM("admin.branch.discard", "Discard branch")
	msgBranchApplyBlocked  = i18n.AM("admin.branch.apply_blocked", "This branch changes {group} that you may not change.")
	msgBranchOwnerOnly     = i18n.AM("admin.branch.owner_only", "Only an owner can merge this branch")
	msgBranchNoteUndoable  = i18n.AM("admin.branch.note_undoable", "You can undo the merge until {date}.")
	msgBranchNoteUndone    = i18n.AM("admin.branch.note_undone", "The merge was undone {date}.")
	msgBranchNoteDiscarded = i18n.AM("admin.branch.note_discarded", "This branch was discarded.")
	msgBranchNoteSentBack  = i18n.AM("admin.branch.note_sent_back", "Sent back: {note}")
	msgBranchNoteInReview  = i18n.AM("admin.branch.note_in_review", "In review: stage {n} of {total} ({name})")

	msgBranchDlgMergeTitle   = i18n.AM("admin.branch.dlg_merge_title", "Merge {name} into live?")
	msgBranchDlgMergeLead    = i18n.AM("admin.branch.dlg_merge_lead", "Branch {name} changes live:")
	msgBranchDlgAlso         = i18n.AM("admin.branch.dlg_also_pages", "Pages that use changed entries also change: {n}")
	msgBranchDlgUndoDays     = i18n.AM("admin.branch.dlg_undo_days", "You can undo this for 30 days.")
	msgBranchDlgReviewTitle  = i18n.AM("admin.branch.dlg_review_title", "Send {name} for review?")
	msgBranchDlgReviewCount  = i18n.AP("admin.branch.dlg_review_count", "Review is on for {n} pages in this branch.", "one", "Review is on for {n} page in this branch.")
	msgBranchDlgReviewOne    = i18n.AM("admin.branch.dlg_review_one", "This sends one review request for the whole branch.")
	msgBranchDlgReviewMerges = i18n.AM("admin.branch.dlg_review_merges", "It merges when it is approved.")
	msgBranchDlgApproveTitle = i18n.AM("admin.branch.dlg_approve_title", "Approve {name}?")
	msgBranchDlgApproveLast  = i18n.AM("admin.branch.dlg_approve_last", "This is the last stage. Approving merges the branch into live.")
	msgBranchDlgApproveMore  = i18n.AM("admin.branch.dlg_approve_more", "Approving passes the request to the next stage.")
	msgBranchDlgBackTitle    = i18n.AM("admin.branch.dlg_back_title", "Send {name} back?")
	msgBranchDlgBackBody     = i18n.AM("admin.branch.dlg_back_body", "The branch opens again for its owner, with your comment. Say what has to change.")
	msgBranchDlgWithdrawBody = i18n.AM("admin.branch.dlg_withdraw_body", "The branch opens again. The stages and decisions so far are cleared.")
	msgBranchDlgWithdrawHead = i18n.AM("admin.branch.dlg_withdraw_title", "Withdraw the request for {name}?")
	msgBranchDlgUndoTitle    = i18n.AM("admin.branch.dlg_undo_title", "Undo the merge of {name}?")
	msgBranchDlgUndoBody     = i18n.AM("admin.branch.dlg_undo_body", "The merged changes come off the live site.")
	msgBranchDlgUndoKept     = i18n.AP("admin.branch.dlg_undo_kept", "{kept} changes made on live since the merge stay as they are.", "one", "{kept} change made on live since the merge stays as it is.")
	msgBranchDlgDiscardTitle = i18n.AM("admin.branch.dlg_discard_title", "Discard this branch?")
	msgBranchDlgDiscardBody  = i18n.AP("admin.branch.dlg_discard_body", "Discard branch {name}? Its {n} changes are deleted. The audit record stays.", "one", "Discard branch {name}? Its {n} change is deleted. The audit record stays.")

	msgBranchCountPages     = i18n.AP("admin.branch.count_pages", "{n} pages", "one", "{n} page")
	msgBranchCountMenus     = i18n.AP("admin.branch.count_menus", "{n} menus", "one", "{n} menu")
	msgBranchCountTerms     = i18n.AP("admin.branch.count_terms", "{n} terms", "one", "{n} term")
	msgBranchCountRedirects = i18n.AP("admin.branch.count_redirects", "{n} redirects", "one", "{n} redirect")
	msgBranchCountMedia     = i18n.AP("admin.branch.count_media", "{n} media files", "one", "{n} media file")
	msgBranchCountTheme     = i18n.AP("admin.branch.count_theme_settings", "{n} theme settings", "one", "{n} theme setting")
	msgBranchCountSite      = i18n.AP("admin.branch.count_site_settings", "{n} site settings", "one", "{n} site setting")
)

// branchActions is the action block of the Branch page; nil members are not shown.
type branchActions struct {
	// Merge is for an owner on an open branch that needs no review; disabled while conflicts are open.
	Merge *branchActionButton
	// Review is "Send for review", for an open branch that needs review.
	Review *branchActionButton
	// Decide is Approve and Send back, for a person who may decide the review.
	Decide *branchDecision
	// Withdraw ends the review: the requester, the branch owner or an owner.
	Withdraw *branchActionButton
	// Undo is for a merged branch inside the undo window.
	Undo *branchActionButton
	// Discard is for an open or in-review branch: its owner or an owner.
	Discard *branchActionButton
	// Note is the read-only line: who merged, who sent it back, the review stage, why Merge is missing.
	Note string
	// Dialogs are the confirmations the buttons open.
	Dialogs []branchDialog
}

// branchActionButton is one button of the action block; a disabled one carries the Reason it is disabled.
type branchActionButton struct {
	Label, DialogID string
	Disabled        bool
	Reason          string
}

// branchDecision is the two buttons of a reviewer.
type branchDecision struct{ Approve, SendBack branchActionButton }

// branchDialog is one confirmation: its lines, the form it posts and the buttons.
type branchDialog struct {
	ID, Title, Primary, PrimaryVariant, FormID, Action string
	Lines                                              []string
	Danger                                             bool
	// Comment shows a comment box; CommentRequired makes it mandatory.
	Comment, CommentRequired bool
}

// branchKindCounts is the "3 pages, 1 menu" wording of the items by kind, in page order.
func branchKindCounts(l i18n.Localizer, items []changeset.BranchItem) string {
	n := map[changeset.Kind]int{}
	for _, it := range items {
		n[it.Kind]++
	}
	msgs := map[changeset.Kind]string{
		changeset.KindEntity: msgBranchCountPages, changeset.KindMenu: msgBranchCountMenus, changeset.KindTerm: msgBranchCountTerms,
		changeset.KindRedirect: msgBranchCountRedirects, changeset.KindMedia: msgBranchCountMedia,
		changeset.KindThemeSettings: msgBranchCountTheme, changeset.KindSiteSettings: msgBranchCountSite,
	}
	var parts []string
	for _, k := range branchKindOrder {
		if n[k] > 0 {
			parts = append(parts, l.Plural(msgs[k], n[k]))
		}
	}
	return strings.Join(parts, ", ")
}

// branchActions builds the block for b as the signed-in person sees it. conflicts is branchPage's count; groups
// are its groups.
func (a *Admin) branchActions(r *http.Request, b *branch.Branch, items []changeset.BranchItem, groups []branchGroup, conflicts int) (*branchActions, error) {
	ctx := r.Context()
	u := userFrom(ctx)
	if u == nil {
		return &branchActions{}, nil
	}
	l := a.requestLocalizer(r)
	name := i18n.Arg{Name: "name", Value: b.Name}
	canMerge := a.can(ctx, authz.ActionBranchMerge)
	isOwner := b.OwnerID != nil && b.OwnerID.String() == u.ID
	base := a.adminPath + "/branches/" + b.ID.String()
	out := &branchActions{}
	var notes []string

	dialog := func(id, title, primary, variant, route string, danger bool, lines ...string) *branchDialog {
		out.Dialogs = append(out.Dialogs, branchDialog{ID: id, Title: title, Primary: primary, PrimaryVariant: variant, FormID: id + "-form", Action: base + route, Lines: lines, Danger: danger})
		return &out.Dialogs[len(out.Dialogs)-1]
	}
	mayApply, blocked := a.mayApplyBranch(r, items)
	applyReason := l.T(msgBranchApplyBlocked, i18n.Arg{Name: "group", Value: blocked})
	conflictReason := ""
	if conflicts > 0 {
		conflictReason = l.Plural(msgBranchMergeBlocked, conflicts)
	}
	// button builds a button for dialog id; the first non-empty reason disables it.
	button := func(label, id string, reasons ...string) *branchActionButton {
		btn := &branchActionButton{Label: l.T(label), DialogID: id}
		for _, reason := range reasons {
			if reason != "" {
				btn.Disabled, btn.Reason = true, reason
				break
			}
		}
		return btn
	}
	discard := func() {
		if !isOwner && !canMerge {
			return
		}
		dialog("branch-discard", l.T(msgBranchDlgDiscardTitle), l.T(msgBranchDiscard), "danger", "/discard", true,
			l.Plural(msgBranchDlgDiscardBody, len(items), name))
		out.Discard = button(msgBranchDiscard, "branch-discard")
	}

	switch b.Status {
	case branch.StatusOpen:
		stages, err := a.deps.Branches.ReviewPlan(ctx, b.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to read the review plan of the branch: %w", err)
		}
		switch {
		case len(stages) > 0:
			gated, err := a.deps.Branches.ReviewGated(ctx, b.ID)
			if err != nil {
				return nil, fmt.Errorf("failed to count the gated entries of the branch: %w", err)
			}
			dialog("branch-review", l.T(msgBranchDlgReviewTitle, name), l.T(msgBranchSendReview), "primary", "/review", false,
				l.Plural(msgBranchDlgReviewCount, gated, i18n.Arg{Name: "n", Value: strconv.Itoa(gated)}), l.T(msgBranchDlgReviewOne), l.T(msgBranchDlgReviewMerges))
			out.Review = button(msgBranchSendReview, "branch-review", conflictReason)
		case canMerge:
			lines := []string{l.T(msgBranchDlgMergeLead, name), branchKindCounts(l, items)}
			if n := branchAlsoPages(groups); n > 0 {
				lines = append(lines, l.T(msgBranchDlgAlso, i18n.Arg{Name: "n", Value: strconv.Itoa(n)}))
			}
			lines = append(lines, l.T(msgBranchDlgUndoDays))
			dialog("branch-merge", l.T(msgBranchDlgMergeTitle, name), l.T(msgBranchMergeLabel), "primary", "/merge", false, lines...)
			reason := ""
			if !mayApply {
				reason = applyReason
			}
			out.Merge = button(msgBranchMergeLabel, "branch-merge", conflictReason, reason)
		default:
			notes = append(notes, l.T(msgBranchOwnerOnly))
		}
		if b.ReviewNote != "" {
			notes = append(notes, l.T(msgBranchNoteSentBack, i18n.Arg{Name: "note", Value: b.ReviewNote}))
		}
		discard()
	case branch.StatusInReview:
		rv, err := a.deps.Branches.ReviewState(ctx, b.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to read the review of the branch: %w", err)
		}
		stage := min(rv.Approvals, max(len(rv.Stages)-1, 0))
		last := stage >= len(rv.Stages)-1
		if len(rv.Stages) > 0 {
			notes = append(notes, l.T(msgBranchNoteInReview, i18n.Arg{Name: "n", Value: strconv.Itoa(stage + 1)},
				i18n.Arg{Name: "total", Value: strconv.Itoa(len(rv.Stages))}, i18n.Arg{Name: "name", Value: rv.Stages[stage].Name}))
		}
		requester := rv.Requester == u.ID
		own := false
		if id, perr := uuid.Parse(u.ID); perr == nil {
			own = branch.HasOwnChanges(b, items, id)
		}
		if !requester && !own && a.can(ctx, authz.ActionEntityReviewDecide) {
			lastLine := msgBranchDlgApproveMore
			if last {
				lastLine = msgBranchDlgApproveLast
			}
			ad := dialog("branch-approve", l.T(msgBranchDlgApproveTitle, name), l.T(msgBranchApprove), "primary", "/review/approve", false, l.T(lastLine))
			ad.Comment = true
			sd := dialog("branch-send-back", l.T(msgBranchDlgBackTitle, name), l.T(msgBranchSendBack), "primary", "/review/send-back", false, l.T(msgBranchDlgBackBody))
			sd.Comment, sd.CommentRequired = true, true
			approveReason := ""
			if last && !mayApply {
				approveReason = applyReason
			}
			out.Decide = &branchDecision{
				Approve:  *button(msgBranchApprove, "branch-approve", conflictReason, approveReason),
				SendBack: *button(msgBranchSendBack, "branch-send-back"),
			}
		}
		if requester || isOwner || canMerge {
			dialog("branch-withdraw", l.T(msgBranchDlgWithdrawHead, name), l.T(msgBranchWithdraw), "primary", "/review/withdraw", false, l.T(msgBranchDlgWithdrawBody))
			out.Withdraw = button(msgBranchWithdraw, "branch-withdraw")
		}
		discard()
	case branch.StatusMerged:
		notes = a.mergedNotes(r, b, canMerge)
		if canMerge && b.CanUndo(a.now()) {
			kept, _, err := a.deps.Branches.UndoPreview(ctx, b.ID)
			if err != nil {
				return nil, fmt.Errorf("failed to preview the undo of the branch: %w", err)
			}
			lines := []string{l.T(msgBranchDlgUndoBody)}
			if kept > 0 {
				lines = append(lines, l.Plural(msgBranchDlgUndoKept, kept, i18n.Arg{Name: "kept", Value: strconv.Itoa(kept)}))
			}
			dialog("branch-undo", l.T(msgBranchDlgUndoTitle, name), l.T(msgBranchUndo), "danger", "/undo", true, lines...)
			reason := ""
			if !mayApply {
				reason = applyReason
			}
			out.Undo = button(msgBranchUndo, "branch-undo", reason)
		}
	default:
		notes = append(notes, l.T(msgBranchNoteDiscarded))
	}
	out.Note = strings.Join(notes, " ")
	return out, nil
}

// mergedNotes is the read-only lines of a merged branch: the undo window or the undo.
func (a *Admin) mergedNotes(r *http.Request, b *branch.Branch, canMerge bool) []string {
	l := a.requestLocalizer(r)
	loc := a.siteLocation(r.Context())
	day := func(t time.Time) i18n.Arg { return i18n.Arg{Name: "date", Value: t.In(loc).Format("2 Jan 2006")} }
	var notes []string
	switch {
	case b.UndoneAt != nil:
		notes = append(notes, l.T(msgBranchNoteUndone, day(*b.UndoneAt)))
	case canMerge && b.CanUndo(a.now()):
		notes = append(notes, l.T(msgBranchNoteUndoable, day(b.UndoUntil())))
	}
	return notes
}

// now is the current time, from the clock seam when a test set one.
func (a *Admin) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}
