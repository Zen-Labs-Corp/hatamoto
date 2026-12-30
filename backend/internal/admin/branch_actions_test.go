package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/user"
)

// actionsReq is a request signed in as u.
func actionsReq(u *user.User) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/admin/branches/x", nil)
	return r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{ID: u.ID.String(), Name: u.Email, Email: u.Email, Role: string(u.Role)}))
}

// actionsFor builds the action block of b for u over the fake's items.
func actionsFor(t *testing.T, c *contentRig, fake *fakeBranches, b *branch.Branch, u *user.User, conflicts int) *branchActions {
	t.Helper()
	items := fake.items[b.ID]
	r := actionsReq(u)
	groups, _, err := c.a.branchPage(r, b, items)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.a.branchActions(r, fake.branches[b.ID], items, groups, conflicts)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// actionDialog returns the dialog with id, failing when there is none.
func actionDialog(t *testing.T, a *branchActions, id string) branchDialog {
	t.Helper()
	for _, d := range a.Dialogs {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("no dialog %q in %+v", id, a.Dialogs)
	return branchDialog{}
}

func TestBranchItemCheck(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	items := fake.items[b.ID]
	check := c.a.branchItemCheck()
	ed := context.WithValue(context.Background(), userKey, &CurrentUser{ID: c.editor.ID.String(), Role: string(c.editor.Role)})
	ow := context.WithValue(context.Background(), userKey, &CurrentUser{ID: c.owner.ID.String(), Role: string(c.owner.Role)})
	if err := check(ed, items[:1]); err != nil {
		t.Errorf("editor, page only = %v, want ok", err)
	}
	if err := check(ed, items[3:4]); !errors.Is(err, branch.ErrItemNotAllowed) || !strings.Contains(err.Error(), "Theme settings") {
		t.Errorf("editor, theme item = %v, want ErrItemNotAllowed naming Theme settings", err)
	}
	if err := check(ed, items[2:3]); !errors.Is(err, branch.ErrItemNotAllowed) {
		t.Errorf("editor, company_name = %v, want ErrItemNotAllowed (settings.manage)", err)
	}
	if err := check(ow, items); err != nil {
		t.Errorf("owner, every item = %v, want ok", err)
	}
}

func TestBranchAlsoPagesDedup(t *testing.T) {
	groups := []branchGroup{{Items: []branchItemView{
		{Also: &usagePanel{LivePaths: []string{"/a", "/b"}, PageCount: 2}},
		{Also: &usagePanel{LivePaths: []string{"/b", "/c"}, PageCount: 2}},
		{},
	}}}
	if n := branchAlsoPages(groups); n != 3 {
		t.Errorf("branchAlsoPages = %d, want 3 distinct pages", n)
	}
}

func TestBranchActionsOwnerOpen(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	got := actionsFor(t, c, fake, b, c.owner, 0)
	if got.Merge == nil || got.Merge.Disabled || got.Review != nil || got.Discard == nil {
		t.Fatalf("actions = %+v, want an enabled Merge and Discard, no review", got)
	}
	d := actionDialog(t, got, got.Merge.DialogID)
	lines := strings.Join(d.Lines, "\n")
	for _, want := range []string{"Branch " + b.Name + " changes live:", "2 pages, 1 menu, 1 redirect, 1 theme setting, 1 site setting", "You can undo this for 30 days."} {
		if !strings.Contains(lines, want) {
			t.Errorf("merge dialog %q lacks %q", lines, want)
		}
	}
	if d.Action != "/admin/branches/"+b.ID.String()+"/merge" {
		t.Errorf("merge action = %q", d.Action)
	}
	if strings.Contains(lines, "also change") {
		t.Errorf("merge dialog %q names also-changes without any", lines)
	}
}

func TestBranchActionsConflictsDisable(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	got := actionsFor(t, c, fake, b, c.owner, 2)
	if got.Merge == nil || !got.Merge.Disabled || got.Merge.Reason != "Resolve 2 conflicts first" {
		t.Fatalf("merge = %+v, want disabled with the conflicts reason", got.Merge)
	}
}

func TestBranchActionsEditorNoReview(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	got := actionsFor(t, c, fake, b, c.editor, 0)
	if got.Merge != nil || got.Review != nil || got.Note != "Only an owner can merge this branch" {
		t.Fatalf("actions = %+v, want no Merge and the owner note", got)
	}
}

func TestBranchActionsEditorReview(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	fake.reviewPlan = []changeset.StageSpec{{Name: "Review", Group: "reviewers"}}
	fake.reviewGated = 3
	got := actionsFor(t, c, fake, b, c.editor, 0)
	if got.Review == nil || got.Review.Label != "Send for review" || got.Review.Disabled || got.Merge != nil {
		t.Fatalf("actions = %+v, want Send for review and no Merge", got)
	}
	want := []string{"Review is on for 3 pages in this branch.", "This sends one review request for the whole branch.", "It merges when it is approved."}
	if d := actionDialog(t, got, got.Review.DialogID); !slices.Equal(d.Lines, want) {
		t.Errorf("review dialog lines = %q, want %q", d.Lines, want)
	}
}

// inReview puts the rig's branch in review by requester with two stages.
func inReview(fake *fakeBranches, b *branch.Branch, requester *user.User) {
	fake.branches[b.ID].Status = branch.StatusInReview
	fake.reviewState = changeset.BranchReviewRow{Requester: requester.ID.String(), Stages: []changeset.StageSpec{{Name: "Review", Group: "reviewers"}, {Name: "Sign-off", Group: "reviewers"}}}
}

func TestBranchActionsInReviewDecider(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	inReview(fake, b, c.editor)
	got := actionsFor(t, c, fake, b, c.owner, 0)
	if got.Decide == nil || got.Decide.Approve.Disabled || got.Note != "In review: stage 1 of 2 (Review)" {
		t.Fatalf("actions = %+v, want Approve and the stage note", got)
	}
	if d := actionDialog(t, got, got.Decide.SendBack.DialogID); !d.Comment || !d.CommentRequired {
		t.Errorf("send back dialog = %+v, want a required comment", d)
	}
	if d := actionDialog(t, got, got.Decide.Approve.DialogID); !d.Comment || d.CommentRequired {
		t.Errorf("approve dialog = %+v, want an optional comment", d)
	}
}

func TestBranchActionsInReviewRequester(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	inReview(fake, b, c.editor)
	got := actionsFor(t, c, fake, b, c.editor, 0)
	if got.Decide != nil || got.Withdraw == nil {
		t.Fatalf("actions = %+v, want Withdraw and no Decide for the requester", got)
	}
}

func TestBranchActionsMergedUndoWindow(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	merged := time.Now().Add(-24 * time.Hour)
	fake.branches[b.ID].Status, fake.branches[b.ID].MergedAt, fake.branches[b.ID].MergedByName = branch.StatusMerged, &merged, "Ana"
	fake.undoKept = 2
	got := actionsFor(t, c, fake, b, c.owner, 0)
	if got.Undo == nil || got.Undo.Disabled || got.Merge != nil || got.Discard != nil {
		t.Fatalf("actions = %+v, want only Undo", got)
	}
	if !strings.Contains(got.Note, "You can undo the merge until "+merged.Add(branch.UndoWindow).UTC().Format("2 Jan 2006")) {
		t.Errorf("note = %q", got.Note)
	}
	if lines := strings.Join(actionDialog(t, got, got.Undo.DialogID).Lines, "\n"); !strings.Contains(lines, "2 changes made on live since the merge stay as they are.") {
		t.Errorf("undo dialog = %q, want the kept count", lines)
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	fake.branches[b.ID].MergedAt = &old
	if got := actionsFor(t, c, fake, b, c.owner, 0); got.Undo != nil {
		t.Errorf("Undo after the window = %+v, want none", got.Undo)
	}
}

func TestBranchActionsSettingsNeedOwner(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	fake.branches[b.ID].OwnerID = ptr(uuid.New())
	inReview(fake, b, c.owner)
	fake.reviewState.Approvals = 1
	got := actionsFor(t, c, fake, b, c.editor, 0)
	if got.Decide == nil || !got.Decide.Approve.Disabled || got.Decide.Approve.Reason != "This branch changes Theme settings that you may not change." {
		t.Fatalf("decide = %+v, want Approve disabled for the theme item", got.Decide)
	}
	fake.reviewState.Approvals = 0
	if got := actionsFor(t, c, fake, b, c.editor, 0); got.Decide == nil || got.Decide.Approve.Disabled {
		t.Errorf("an earlier stage applies nothing, so Approve = %+v, want enabled", got.Decide)
	}
}
