package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
)

// branchURL is the address of an action on branch b.
func branchURL(b *branch.Branch, action string) string {
	return "/admin/branches/" + b.ID.String() + "/" + action
}

func TestBranchMergeRouteOwnerOnly(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	if rec := c.do(http.MethodPost, branchURL(b, "merge"), "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor merge = %d, want 403", rec.Code)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("a refused merge still called the store: %v", fake.calls)
	}
	grantSudo(c.rig)
	rec := c.do(http.MethodPost, branchURL(b, "merge"), "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/branches/"+b.ID.String() {
		t.Fatalf("owner merge = %d to %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if len(fake.calls) != 1 || fake.calls[0] != "merge" || !fake.merged[b.ID] || fake.lastCheck == nil {
		t.Errorf("calls = %v, merged = %v, check = %v; want one merge with an item check", fake.calls, fake.merged[b.ID], fake.lastCheck != nil)
	}
	if got := flashText(t, rec); got != "Branch QA branch is live." {
		t.Errorf("flash = %q", got)
	}
}

func TestBranchMergeConflict409(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	grantSudo(c.rig)
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String()}}
	rec := c.do(http.MethodPost, branchURL(b, "merge"), "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Resolve the conflicts with live first.") {
		t.Fatalf("merge with conflicts = %d: %s", rec.Code, rec.Body.String())
	}
	if fake.merged[b.ID] {
		t.Error("the branch merged despite the conflict")
	}
}

// Not parallel: it installs a process-wide authorizer.
func TestBranchMergeItemNotAllowed403(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	authzstate.Set(denyAction{authz.ActionThemeManage})
	t.Cleanup(authzstate.Reset)
	grantSudo(c.rig)
	rec := c.do(http.MethodPost, branchURL(b, "merge"), "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "it changes Theme settings.") {
		t.Fatalf("merge = %d: %s", rec.Code, rec.Body.String())
	}
	if fake.merged[b.ID] {
		t.Error("the branch merged although the owner may not change theme settings")
	}
}

func TestBranchApproveItemNotAllowed403(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	inReview(fake, b, c.owner)
	fake.reviewState.Approvals = 1
	c.sessions.byToken["editor-token"].BranchID = nil
	rec := c.do(http.MethodPost, branchURL(b, "review/approve"), "editor-token", url.Values{}, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "You may not approve this branch") {
		t.Fatalf("editor approve of the last stage = %d: %s", rec.Code, rec.Body.String())
	}
	if fake.merged[b.ID] {
		t.Error("the branch merged through an approval the editor may not make")
	}
}

func TestBranchUndoAfterWindow409(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	old := time.Now().Add(-31 * 24 * time.Hour)
	fake.branches[b.ID].Status, fake.branches[b.ID].MergedAt = branch.StatusMerged, &old
	c.sessions.byToken["owner-token"].BranchID = nil
	grantSudo(c.rig)
	rec := c.do(http.MethodPost, branchURL(b, "undo"), "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusConflict || fake.undone[b.ID] {
		t.Fatalf("undo after the window = %d (undone %v): %s", rec.Code, fake.undone[b.ID], rec.Body.String())
	}
	recent := time.Now().Add(-time.Hour)
	fake.branches[b.ID].MergedAt = &recent
	rec = c.do(http.MethodPost, branchURL(b, "undo"), "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || !fake.undone[b.ID] {
		t.Fatalf("undo inside the window = %d (undone %v)", rec.Code, fake.undone[b.ID])
	}
}

func TestBranchDiscardOwnerOfBranch(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	// An editor who does not own the branch may not discard it.
	other := fid(1)
	fake.branches[b.ID].OwnerID = &other
	if rec := c.do(http.MethodPost, branchURL(b, "discard"), "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden || fake.discarded[b.ID] {
		t.Fatalf("editor discarding another person's branch = %d (discarded %v), want 403", rec.Code, fake.discarded[b.ID])
	}
	fake.branches[b.ID].OwnerID = &c.editor.ID
	rec := c.do(http.MethodPost, branchURL(b, "discard"), "editor-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || !fake.discarded[b.ID] {
		t.Fatalf("editor discarding their branch = %d (discarded %v)", rec.Code, fake.discarded[b.ID])
	}
}

func TestBranchReviewRoutes(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	fake.reviewPlan = []changeset.StageSpec{{Name: "Review", Group: "reviewers"}}
	c.sessions.byToken["owner-token"].BranchID, c.sessions.byToken["editor-token"].BranchID = nil, nil
	rec := c.do(http.MethodPost, branchURL(b, "review"), "editor-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || fake.branches[b.ID].Status != branch.StatusInReview {
		t.Fatalf("send for review = %d (status %s)", rec.Code, fake.branches[b.ID].Status)
	}
	if rec := c.do(http.MethodPost, branchURL(b, "review"), "editor-token", url.Values{}, nil); rec.Code != http.StatusConflict {
		t.Errorf("send for review twice = %d, want 409", rec.Code)
	}
	// The requester cannot decide their own request.
	if rec := c.do(http.MethodPost, branchURL(b, "review/approve"), "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
		t.Errorf("requester approve = %d, want 403", rec.Code)
	}
	if rec := c.do(http.MethodPost, branchURL(b, "review/send-back"), "owner-token", url.Values{"comment": {"  "}}, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("send back without a comment = %d, want 422", rec.Code)
	}
	rec = c.do(http.MethodPost, branchURL(b, "review/send-back"), "owner-token", url.Values{"comment": {"Fix the menu"}}, nil)
	if rec.Code != http.StatusSeeOther || fake.branches[b.ID].Status != branch.StatusOpen || fake.branches[b.ID].ReviewNote != "Fix the menu" {
		t.Fatalf("send back = %d (status %s, note %q)", rec.Code, fake.branches[b.ID].Status, fake.branches[b.ID].ReviewNote)
	}
	// Withdraw: the requester may, a stranger may not.
	c.do(http.MethodPost, branchURL(b, "review"), "editor-token", url.Values{}, nil)
	other := fid(2)
	fake.branches[b.ID].OwnerID = &other
	fake.reviewState.Requester = other.String()
	if rec := c.do(http.MethodPost, branchURL(b, "review/withdraw"), "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
		t.Errorf("withdraw by a stranger = %d, want 403", rec.Code)
	}
	fake.reviewState.Requester = c.editor.ID.String()
	if rec := c.do(http.MethodPost, branchURL(b, "review/withdraw"), "editor-token", url.Values{}, nil); rec.Code != http.StatusSeeOther || fake.branches[b.ID].Status != branch.StatusOpen {
		t.Errorf("withdraw by the requester = %d (status %s)", rec.Code, fake.branches[b.ID].Status)
	}
}

func TestBranchActionsAllowedOnBranchSession(t *testing.T) {
	c, _, b, _ := conflictRig(t)
	for _, action := range []string{"merge", "undo", "discard", "review", "review/approve", "review/send-back", "review/withdraw"} {
		rec := c.do(http.MethodPost, branchURL(b, action), "owner-token", url.Values{}, nil)
		if strings.Contains(rec.Body.String(), "Switch to Live") {
			t.Errorf("%s on a branch session was refused by the guard: %d", action, rec.Code)
		}
	}
}
