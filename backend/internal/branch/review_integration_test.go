//go:build integration

package branch

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/database"
)

// fakeReviewer asks for one stage whenever the branch has an entity item.
type fakeReviewer struct{ stages []changeset.StageSpec }

// Stages gives the configured chain when an entity item is present.
func (r fakeReviewer) Stages(_ context.Context, items []changeset.BranchItem) ([]changeset.StageSpec, error) {
	for _, it := range items {
		if it.Kind == changeset.KindEntity {
			return r.stages, nil
		}
	}
	return nil, nil
}

// Gated counts the entity items.
func (r fakeReviewer) Gated(_ context.Context, items []changeset.BranchItem) (int, error) {
	n := 0
	for _, it := range items {
		if it.Kind == changeset.KindEntity {
			n++
		}
	}
	return n, nil
}

// MayDecide lets everyone decide.
func (fakeReviewer) MayDecide(context.Context, string, []changeset.BranchItem) error { return nil }

// reviewFx is a merge fixture with review on and a second user who reviews.
type reviewFx struct {
	*mergeFx
	approver Actor
	apCtx    context.Context
}

// newReviewFx turns review on with one stage and adds an approver.
func newReviewFx(t *testing.T) *reviewFx {
	t.Helper()
	f := newMergeFx(t)
	f.s.Review = fakeReviewer{stages: []changeset.StageSpec{{Name: "Editors", Group: "reviewers"}}}
	id := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, 'rev@example.test', 'owner', 'Rev')`, id); err != nil {
		t.Fatal(err)
	}
	return &reviewFx{mergeFx: f, approver: Actor{ID: id, Email: "rev@example.test"}, apCtx: database.WithUser(context.Background(), id)}
}

// threeItemBranch saves an entity edit, a menu and a redirect on a new branch.
func (f *reviewFx) threeItemBranch(name string) (*Branch, string) {
	f.t.Helper()
	id := f.liveEntity("mg-rv-" + name + "-" + f.slug)
	b := f.newBranch(name)
	f.saveEntity(b, id, "from branch")
	for _, it := range []changeset.Item{
		{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "m1", Payload: mustJSON(map[string]any{"name": "M", "slug": f.slug + "-" + name})},
		{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, SourceKey: "r1", Payload: mustJSON(map[string]any{"source_path": "/" + f.slug + name, "target": "/new"})},
	} {
		if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: it, By: f.owner}); err != nil {
			f.t.Fatal(err)
		}
	}
	return b, id
}

// decisions counts the stage decisions of the branch's changeset.
func (f *reviewFx) decisions(b *Branch) int {
	return f.n(`SELECT count(*) FROM hatamoto_changeset_stage_decisions WHERE changeset_id = $1`, b.ChangesetID)
}

func TestBranchReviewOneRequestForWholeBranch(t *testing.T) {
	f := newReviewFx(t)
	b, _ := f.threeItemBranch("whole")
	before := f.n(`SELECT count(*) FROM hatamoto_changesets`)
	got, err := f.s.SendForReview(f.ctx, b.ID, f.by)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusInReview || got.ReviewRequestedBy == nil || *got.ReviewRequestedBy != f.owner || got.Changes != 3 {
		t.Fatalf("branch = %+v", got)
	}
	rv, err := f.s.ReviewState(f.ctx, b.ID)
	if err != nil || len(rv.Stages) != 1 || rv.Requester != f.owner.String() {
		t.Fatalf("review = %+v (%v)", rv, err)
	}
	if f.audits("branch.review_request", b.ID.String()) != 1 {
		t.Error("want one branch.review_request row")
	}
	if after := f.n(`SELECT count(*) FROM hatamoto_changesets`); after != before {
		t.Errorf("changesets %d -> %d, want no new one", before, after)
	}
	if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: changeset.Item{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "x", Payload: mustJSON(map[string]any{"name": "X", "slug": "x"})}, By: f.owner}); !errors.Is(err, ErrNotOpen) {
		t.Errorf("save while in review = %v, want ErrNotOpen", err)
	}
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrNotOpen) {
		t.Errorf("merge while in review = %v, want ErrNotOpen", err)
	}
}

func TestBranchReviewApproveMerges(t *testing.T) {
	f := newReviewFx(t)
	b, id := f.threeItemBranch("approve")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Approve(f.ctx, b.ID, f.by, "", nil); !errors.Is(err, changeset.ErrSelfDecision) {
		t.Fatalf("self approval = %v, want ErrSelfDecision", err)
	}
	res, err := f.s.Approve(f.apCtx, b.ID, f.approver, "looks good", nil)
	if err != nil || res.Pending || res.Merge.Branch.Status != StatusMerged {
		t.Fatalf("approve = %+v (%v)", res, err)
	}
	if got := f.content(id); got != "from branch" {
		t.Errorf("live content = %q", got)
	}
	if res.Merge.Branch.MergedBy == nil || *res.Merge.Branch.MergedBy != f.approver.ID {
		t.Errorf("merged by %v, want the approver", res.Merge.Branch.MergedBy)
	}
	var by, requester string
	if err := f.pool.QueryRow(f.ctx, `SELECT actor, detail->>'requested_by' FROM hatamoto_admin_audit WHERE action = 'branch.merge' AND target = $1`, b.ID.String()).Scan(&by, &requester); err != nil {
		t.Fatal(err)
	}
	if by != f.approver.Email || requester != f.owner.String() {
		t.Errorf("audit actor %q requested_by %q", by, requester)
	}
}

func TestBranchReviewStaleBlocksApprove(t *testing.T) {
	f := newReviewFx(t)
	b, id := f.threeItemBranch("stale")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	f.moveLive(id)
	if _, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", nil); !errors.Is(err, ErrReviewStale) {
		t.Fatalf("err = %v, want ErrReviewStale", err)
	}
	if n := f.decisions(b); n != 0 {
		t.Errorf("%d stage decisions recorded", n)
	}
}

func TestBranchApproveRefusedWithoutSettingsPermission(t *testing.T) {
	f := newReviewFx(t)
	id := f.liveEntity("mg-rs-" + f.slug)
	b := f.newBranch("settings")
	f.saveEntity(b, id, "from branch")
	f.saveTheme(b)
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	deny := func(_ context.Context, items []changeset.BranchItem) error {
		for _, it := range items {
			if it.Kind == changeset.KindThemeSettings {
				return fmt.Errorf("%w: theme", ErrItemNotAllowed)
			}
		}
		return nil
	}
	if _, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", deny); !errors.Is(err, ErrItemNotAllowed) {
		t.Fatalf("err = %v, want ErrItemNotAllowed", err)
	}
	if n := f.decisions(b); n != 0 {
		t.Errorf("%d stage decisions recorded", n)
	}
	if got, _ := f.s.Get(f.ctx, b.ID); got.Status != StatusInReview {
		t.Errorf("status = %q, want in_review", got.Status)
	}
	if f.content(id) != "live" {
		t.Error("live changed")
	}
}

func TestBranchReviewSendBackReopens(t *testing.T) {
	f := newReviewFx(t)
	b, id := f.threeItemBranch("sendback")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SendBack(f.apCtx, b.ID, f.approver, "  "); !errors.Is(err, ErrCommentNeeded) {
		t.Fatalf("empty comment = %v, want ErrCommentNeeded", err)
	}
	if err := f.s.SendBack(f.apCtx, b.ID, f.approver, "fix the title"); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.Get(f.ctx, b.ID)
	if err != nil || got.Status != StatusOpen || got.ReviewNote != "fix the title" {
		t.Fatalf("branch = %+v (%v)", got, err)
	}
	rv, err := f.s.ReviewState(f.ctx, b.ID)
	if err != nil || len(rv.Stages) != 0 || rv.Rejected || f.decisions(b) != 0 {
		t.Fatalf("review = %+v (%v), decisions %d", rv, err, f.decisions(b))
	}
	if f.audits("branch.review_send_back", b.ID.String()) != 1 {
		t.Error("want one branch.review_send_back row")
	}
	// An owner with the bypass right merges it directly later.
	f.s.Review = nil
	res, err := f.s.Merge(f.ctx, b.ID, f.by, nil)
	if err != nil || res.Branch.Status != StatusMerged || f.content(id) != "from branch" {
		t.Fatalf("merge after send back = %+v (%v)", res, err)
	}
}

func TestBranchReviewWithdrawReopens(t *testing.T) {
	f := newReviewFx(t)
	b, _ := f.threeItemBranch("withdraw")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Withdraw(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Get(f.ctx, b.ID); got.Status != StatusOpen {
		t.Fatalf("status = %q", got.Status)
	}
	if err := f.s.Withdraw(f.ctx, b.ID, f.by); !errors.Is(err, ErrNotInReview) {
		t.Fatalf("second withdraw = %v, want ErrNotInReview", err)
	}
	if f.audits("branch.review_withdraw", b.ID.String()) != 1 {
		t.Error("want one branch.review_withdraw row")
	}
}

// TestBranchApproveRefusedForAuthorOfChanges covers three people: the owner saves, the saver sends, a third approves.
func TestBranchApproveRefusedForAuthorOfChanges(t *testing.T) {
	f := newReviewFx(t)
	id := f.liveEntity("mg-own-" + f.slug)
	b := f.newBranch("own")
	f.saveEntity(b, id, "from branch")
	// The approver saves a menu on the owner's branch; the owner sends it for review.
	menuItem := changeset.Item{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "m1", Payload: mustJSON(map[string]any{"name": "M", "slug": f.slug + "-own"})}
	if _, err := f.s.Save(f.apCtx, b.ID, changeset.BranchSave{Item: menuItem, By: f.approver.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", nil); !errors.Is(err, ErrOwnChanges) {
		t.Fatalf("approve by a person who saved an item = %v, want ErrOwnChanges", err)
	}
	if n := f.decisions(b); n != 0 {
		t.Errorf("%d stage decisions recorded", n)
	}
	// The sender is the requester and the owner; a third person who saved nothing may approve.
	third := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, 'third@example.test', 'owner', 'Third')`, third); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Approve(database.WithUser(context.Background(), third), b.ID, Actor{ID: third, Email: "third@example.test"}, "", nil)
	if err != nil || res.Merge.Branch.Status != StatusMerged {
		t.Fatalf("approve by a third person = %+v (%v)", res, err)
	}
}

// TestBranchApproveRefusedForBranchOwner: the owner never saved or sent, but owns the branch.
func TestBranchApproveRefusedForBranchOwner(t *testing.T) {
	f := newReviewFx(t)
	id := f.liveEntity("mg-ow2-" + f.slug)
	b := f.newBranch("owner2")
	f.saveEntity(b, id, "from branch")
	if _, err := f.s.SendForReview(f.apCtx, b.ID, f.approver); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Approve(f.ctx, b.ID, f.by, "", nil); !errors.Is(err, ErrOwnChanges) {
		t.Fatalf("approve by the owner = %v, want ErrOwnChanges", err)
	}
}

func TestBranchApproveRefusedWhenWithdrawnMeanwhile(t *testing.T) {
	f := newReviewFx(t)
	b, id := f.threeItemBranch("withdrawrace")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	f.count.before = func() {
		if err := f.s.Withdraw(f.ctx, b.ID, f.by); err != nil {
			t.Error(err)
		}
	}
	if _, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", nil); !errors.Is(err, ErrNotInReview) {
		t.Fatalf("approve after a racing withdraw = %v, want ErrNotInReview", err)
	}
	if got := f.content(id); got != "live" {
		t.Errorf("live content = %q, a withdrawn branch published", got)
	}
}

func TestBranchApproveDoubleSubmitIsAlready(t *testing.T) {
	f := newReviewFx(t)
	b, id := f.threeItemBranch("dblapprove")
	if _, err := f.s.SendForReview(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	// The second request passes every check, then the first one approves and merges before it decides.
	f.count.beforeDecide = func() {
		f.count.beforeDecide = nil
		if _, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", nil); err != nil {
			t.Error(err)
		}
	}
	res, err := f.s.Approve(f.apCtx, b.ID, f.approver, "", nil)
	if err != nil || !res.Merge.Already {
		t.Fatalf("second approve = %+v (%v), want Already and no error", res, err)
	}
	if got := f.content(id); got != "from branch" {
		t.Errorf("live content = %q", got)
	}
	if n := f.audits("branch.merge", b.ID.String()); n != 1 {
		t.Fatalf("%d branch.merge rows", n)
	}
}
