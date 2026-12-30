package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of merging, reviewing, undoing and discarding a branch.
var (
	msgBranchMergeDone      = i18n.AM("admin.branch.merge_done", "Branch {name} is live.")
	msgBranchReviewSent     = i18n.AM("admin.branch.review_sent", "Sent for review.")
	msgBranchApprovedMerged = i18n.AM("admin.branch.approved_merged", "Approved and merged.")
	msgBranchApprovedLeft   = i18n.AP("admin.branch.approved_left", "Approved. {n} stages left.", "one", "Approved. {n} stage left.")
	msgBranchSentBack       = i18n.AM("admin.branch.sent_back", "Sent back.")
	msgBranchWithdrawn      = i18n.AM("admin.branch.withdrawn", "Withdrawn.")
	msgBranchUndoneDone     = i18n.AM("admin.branch.undone", "Merge undone.")
	msgBranchUndoneKept     = i18n.AP("admin.branch.undone_kept", "Merge undone. {kept} changes made on live since stay as they are.", "one", "Merge undone. {kept} change made on live since stays as it is.")
	msgBranchDiscardedDone  = i18n.AM("admin.branch.discarded", "Branch {name} discarded.")

	msgBranchMergeRefused   = i18n.AM("admin.branch.merge_refused", "You may not merge this branch: it changes {group}.")
	msgBranchApproveRefused = i18n.AM("admin.branch.approve_refused", "You may not approve this branch: it changes {group}.")
	msgBranchUndoRefused    = i18n.AM("admin.branch.undo_refused", "You may not undo this merge: it changes {group}.")

	msgBranchErrConflicts   = i18n.AM("admin.branch.err_conflicts", "Resolve the conflicts with live first.")
	msgBranchErrStale       = i18n.AM("admin.branch.err_stale", "Live changed after this branch was sent for review. Send it back so its owner can resolve the conflicts.")
	msgBranchErrExpired     = i18n.AM("admin.branch.err_expired", "The merge is older than 30 days and can no longer be undone.")
	msgBranchErrNotInReview = i18n.AM("admin.branch.err_not_in_review", "That branch is not waiting for review.")
	msgBranchErrReviewReq   = i18n.AM("admin.branch.err_review_required", "This branch needs review before it is merged.")
	msgBranchErrNotMerged   = i18n.AM("admin.branch.err_not_merged", "That branch is not merged.")
	msgBranchErrUndone      = i18n.AM("admin.branch.err_already_undone", "That merge was already undone.")
	msgBranchErrOwnChanges  = i18n.AM("admin.branch.err_own_changes", "You made changes in this branch, so someone else has to approve it.")
	msgBranchErrNoReview    = i18n.AM("admin.branch.err_no_review", "Nothing in this branch needs review.")
	msgBranchErrComment     = i18n.AM("admin.branch.err_comment", "Write a comment to send the branch back.")
	msgBranchErrNotFound    = i18n.AM("admin.branch.err_not_found", "That branch could not be found.")
)

// branchActionTarget loads the branch the request names and the signed-in person as the store wants them. When it
// answers the request itself it returns ok false.
func (a *Admin) branchActionTarget(w http.ResponseWriter, r *http.Request) (b *branch.Branch, by branch.Actor, ok bool) {
	if !a.branchesOn(w, r) {
		return nil, by, false
	}
	id, valid := uuidParam(r, "id")
	if !valid {
		a.errorT(w, r, http.StatusNotFound, msgBranchTitle, msgBranchErrNotFound)
		return nil, by, false
	}
	uid := actorID(r)
	if uid == nil {
		a.forbidden(w, r)
		return nil, by, false
	}
	by = branch.Actor{ID: *uid, Email: userFrom(r.Context()).Email}
	b, err := a.deps.Branches.Get(r.Context(), id)
	if err != nil {
		a.branchActionFailed(w, r, "", err)
		return nil, by, false
	}
	return b, by, true
}

// branchPageURL is the address of the Branch page of b.
func (a *Admin) branchPageURL(b *branch.Branch) string {
	return a.adminPath + "/branches/" + b.ID.String()
}

// branchActionFailed answers a refused branch action with the status of the refusal: 404 for a branch that is gone,
// 403 for a person who may not decide or apply the branch (refusedMsg words the item refusal), 422 for a missing
// comment, 409 for a branch in the wrong state or with conflicts. Anything else is a server error.
func (a *Admin) branchActionFailed(w http.ResponseWriter, r *http.Request, refusedMsg string, err error) {
	status, msg := http.StatusConflict, ""
	var args []i18n.Arg
	var refused *branchItemRefused
	switch {
	case errors.As(err, &refused) && refusedMsg != "":
		status, msg, args = http.StatusForbidden, refusedMsg, []i18n.Arg{{Name: "group", Value: refused.Group}}
	case errors.Is(err, branch.ErrItemNotAllowed), errors.Is(err, branch.ErrNotDecider), errors.Is(err, changeset.ErrSelfDecision):
		a.forbidden(w, r)
		return
	case errors.Is(err, branch.ErrOwnChanges):
		status, msg = http.StatusForbidden, msgBranchErrOwnChanges
	case errors.Is(err, branch.ErrNotFound):
		status, msg = http.StatusNotFound, msgBranchErrNotFound
	case errors.Is(err, branch.ErrCommentNeeded):
		status, msg = http.StatusUnprocessableEntity, msgBranchErrComment
	case errors.Is(err, branch.ErrConflictsOpen):
		msg = msgBranchErrConflicts
	case errors.Is(err, branch.ErrReviewStale):
		msg = msgBranchErrStale
	case errors.Is(err, branch.ErrUndoExpired):
		msg = msgBranchErrExpired
	case errors.Is(err, branch.ErrNotOpen), errors.Is(err, changeset.ErrNotStaged):
		msg = msgBranchUnavailable
	case errors.Is(err, branch.ErrNotInReview), errors.Is(err, changeset.ErrStageOrder):
		msg = msgBranchErrNotInReview
	case errors.Is(err, branch.ErrReviewRequired):
		msg = msgBranchErrReviewReq
	case errors.Is(err, branch.ErrNotMerged):
		msg = msgBranchErrNotMerged
	case errors.Is(err, branch.ErrAlreadyUndone):
		msg = msgBranchErrUndone
	case errors.Is(err, branch.ErrReviewNotNeeded):
		msg = msgBranchErrNoReview
	default:
		a.serverError(w, r, "The branch action failed", err)
		return
	}
	if fetchMode(r) {
		a.writeJSON(w, status, map[string]string{"code": "conflict", "error": a.T(r, msg, args...)})
		return
	}
	a.errorT(w, r, status, msgBranchTitle, msg, args...)
}

// branchDone flashes message and returns to the Branch page of b.
func (a *Admin) branchDone(w http.ResponseWriter, r *http.Request, b *branch.Branch, id string, args ...i18n.Arg) {
	a.flashT(w, r, "success", id, args...)
	Redirect(w, r, a.branchPageURL(b))
}

// handleBranchMerge merges the branch into live; it needs branch.merge and the password again.
func (a *Admin) handleBranchMerge(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	if _, err := a.deps.Branches.Merge(r.Context(), b.ID, by, a.branchItemCheck()); err != nil {
		a.branchActionFailed(w, r, msgBranchMergeRefused, err)
		return
	}
	a.leaveBranch(r, b)
	a.branchDone(w, r, b, msgBranchMergeDone, i18n.Arg{Name: "name", Value: b.Name})
}

// handleBranchUndo undoes the merge within the undo window; it needs branch.merge and the password again.
func (a *Admin) handleBranchUndo(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	res, err := a.deps.Branches.Undo(r.Context(), b.ID, by, a.branchItemCheck())
	if err != nil {
		a.branchActionFailed(w, r, msgBranchUndoRefused, err)
		return
	}
	if kept := len(res.Kept); kept > 0 {
		a.flashT(w, r, "success", a.requestLocalizer(r).Plural(msgBranchUndoneKept, kept, i18n.Arg{Name: "kept", Value: strconv.Itoa(kept)}))
		Redirect(w, r, a.branchPageURL(b))
		return
	}
	a.branchDone(w, r, b, msgBranchUndoneDone)
}

// handleBranchDiscard discards the branch; its owner or a person with branch.merge may.
func (a *Admin) handleBranchDiscard(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	if !a.ownsBranch(b, by) && !a.can(r.Context(), authz.ActionBranchMerge) {
		a.forbidden(w, r)
		return
	}
	if err := a.deps.Branches.Discard(r.Context(), b.ID, by); err != nil {
		a.branchActionFailed(w, r, "", err)
		return
	}
	a.leaveBranch(r, b)
	a.flashT(w, r, "success", msgBranchDiscardedDone, i18n.Arg{Name: "name", Value: b.Name})
	Redirect(w, r, a.adminPath+"/branches")
}

// leaveBranch takes the signed-in session off b when it works on it, because b is no longer open for saves.
func (a *Admin) leaveBranch(r *http.Request, b *branch.Branch) {
	sess := sessionFrom(r.Context())
	if sess == nil || sess.BranchID == nil || *sess.BranchID != b.ID {
		return
	}
	if err := a.deps.Branches.SetSessionBranch(r.Context(), sess.ID, nil); err != nil {
		a.logger().Warn("failed to clear the session branch", "err", err)
	}
}

// ownsBranch reports whether by is the owner of b.
func (a *Admin) ownsBranch(b *branch.Branch, by branch.Actor) bool {
	return b.OwnerID != nil && *b.OwnerID == by.ID
}

// handleBranchReview sends an open branch to review as one request.
func (a *Admin) handleBranchReview(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	if _, err := a.deps.Branches.SendForReview(r.Context(), b.ID, by); err != nil {
		a.branchActionFailed(w, r, "", err)
		return
	}
	a.leaveBranch(r, b)
	a.branchDone(w, r, b, msgBranchReviewSent)
}

// handleBranchApprove approves the current stage; the last one merges the branch.
func (a *Admin) handleBranchApprove(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	res, err := a.deps.Branches.Approve(r.Context(), b.ID, by, strings.TrimSpace(r.PostFormValue("comment")), a.branchItemCheck())
	if err != nil {
		a.branchActionFailed(w, r, msgBranchApproveRefused, err)
		return
	}
	if !res.Pending {
		a.leaveBranch(r, b)
		a.branchDone(w, r, b, msgBranchApprovedMerged)
		return
	}
	left := 1
	if rv, err := a.deps.Branches.ReviewState(r.Context(), b.ID); err == nil {
		left = max(len(rv.Stages)-rv.Approvals, 1)
	}
	a.flashT(w, r, "success", a.requestLocalizer(r).Plural(msgBranchApprovedLeft, left))
	Redirect(w, r, a.branchPageURL(b))
}

// handleBranchSendBack ends the review and opens the branch again, with the reviewer's comment.
func (a *Admin) handleBranchSendBack(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	if err := a.deps.Branches.SendBack(r.Context(), b.ID, by, strings.TrimSpace(r.PostFormValue("comment"))); err != nil {
		a.branchActionFailed(w, r, "", err)
		return
	}
	a.branchDone(w, r, b, msgBranchSentBack)
}

// handleBranchWithdraw ends the review at the request of the requester, the branch owner or a person with branch.merge.
func (a *Admin) handleBranchWithdraw(w http.ResponseWriter, r *http.Request) {
	b, by, ok := a.branchActionTarget(w, r)
	if !ok {
		return
	}
	rv, err := a.deps.Branches.ReviewState(r.Context(), b.ID)
	if err != nil {
		a.branchActionFailed(w, r, "", err)
		return
	}
	if rv.Requester != by.ID.String() && !a.ownsBranch(b, by) && !a.can(r.Context(), authz.ActionBranchMerge) {
		a.forbidden(w, r)
		return
	}
	if err := a.deps.Branches.Withdraw(r.Context(), b.ID, by); err != nil {
		a.branchActionFailed(w, r, "", err)
		return
	}
	a.branchDone(w, r, b, msgBranchWithdrawn)
}
