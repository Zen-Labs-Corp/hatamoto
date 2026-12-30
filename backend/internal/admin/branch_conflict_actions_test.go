package admin

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
)

// conflictRig is a content rig whose owner and editor work on a branch holding the items of pageItems, with an audit sink.
func conflictRig(t *testing.T) (*contentRig, *fakeBranches, *branch.Branch, *[]AuditEvent) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	var events []AuditEvent
	c := newContentRigWith(t, func(d *Deps) {
		d.Branches = fake
		d.Audit = func(_ context.Context, e AuditEvent) { events = append(events, e) }
	})
	c.sessions.byToken["owner-token"].BranchID = &b.ID
	c.sessions.byToken["editor-token"].BranchID = &b.ID
	fake.items[b.ID] = pageItems(t)
	fake.liveSettings = map[string]jsontext.Value{"site_settings:site:company_name": jsontext.Value(`"Live Co"`)}
	return c, fake, b, &events
}

// itemURL is the address of an action on item id of b.
func itemURL(b *branch.Branch, id int64, action string) string {
	return "/admin/branches/" + b.ID.String() + "/items/" + strconv.FormatInt(id, 10) + "/" + action
}

func TestBranchKeepHandler(t *testing.T) {
	c, fake, b, events := conflictRig(t)
	fake.items[b.ID][0].Rev = 3
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	rec := c.do(http.MethodPost, itemURL(b, 1, "keep"), "owner-token", url.Values{"token": {"3"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/branches/"+b.ID.String() {
		t.Fatalf("keep = %d to %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if len(fake.rebases) != 1 || fake.rebases[0].Token != "3" || fake.rebases[0].Key != fid(12).String() || fake.rebases[0].Kind != changeset.KindEntity {
		t.Fatalf("rebases = %+v, want one with the posted token", fake.rebases)
	}
	if got := flashText(t, rec); !strings.Contains(got, "Kept the branch version") || !strings.Contains(got, "attributes.summary") {
		t.Errorf("flash = %q, want the overridden field named", got)
	}
	if len(*events) != 1 || (*events)[0].Action != "branch.conflict_keep" || (*events)[0].Target != b.ID.String() ||
		(*events)[0].Detail["kind"] != "entity" || (*events)[0].Detail["key"] != fid(12).String() {
		t.Fatalf("audit = %+v, want one branch.conflict_keep row", *events)
	}
}

func TestBranchKeepRefusedWhenLiveMoved(t *testing.T) {
	c, fake, b, events := conflictRig(t)
	fake.items[b.ID][0].Rev = 3
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}, LiveToken: "v5"}}
	fake.liveTokens = map[string]string{"entity:" + fid(12).String(): "v6"}
	rec := c.do(http.MethodPost, itemURL(b, 1, "keep"), "owner-token", url.Values{"token": {"3"}, "live": {"v5"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/branches/"+b.ID.String() {
		t.Fatalf("keep = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := flashText(t, rec); !strings.Contains(got, "Live changed again") {
		t.Errorf("flash = %q, want the live-moved message", got)
	}
	if fake.items[b.ID][0].BaseToken == "rebased" || len(*events) != 0 {
		t.Errorf("a keep over an unseen live version still re-based (%d audit rows)", len(*events))
	}
	// The page renders the live token it compared, so the form posts it back.
	fake.liveTokens["entity:"+fid(12).String()] = "v5"
	if rec := c.do(http.MethodPost, itemURL(b, 1, "keep"), "owner-token", url.Values{"token": {"3"}, "live": {"v5"}}, nil); fake.items[b.ID][0].BaseToken != "rebased" {
		t.Errorf("keep with the live version seen = %d, not re-based", rec.Code)
	}
}

func TestBranchKeepRefusedWhenURLTaken(t *testing.T) {
	c, fake, b, events := conflictRig(t)
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 5, Kind: changeset.KindEntity, Reasons: []changeset.ConflictReason{changeset.ConflictURLTaken}}}
	rec := c.do(http.MethodPost, itemURL(b, 5, "keep"), "owner-token", url.Values{"token": {"1"}}, nil)
	if rec.Code != http.StatusSeeOther || len(fake.rebases) != 0 || len(*events) != 0 {
		t.Fatalf("keep of a url_taken item = %d, %d rebases, %d audit rows; want a refusal with no call", rec.Code, len(fake.rebases), len(*events))
	}
	if got := flashText(t, rec); got != "Take live or edit instead." {
		t.Errorf("flash = %q", got)
	}
}

func TestBranchTakeLiveHandler(t *testing.T) {
	c, fake, b, events := conflictRig(t)
	fake.items[b.ID][0].Rev = 2
	rec := c.do(http.MethodPost, itemURL(b, 1, "take-live"), "owner-token", url.Values{"token": {"2"}}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("take live = %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.drops) != 1 || fake.drops[0] != "entity:"+fid(12).String() {
		t.Fatalf("drops = %v, want the entity item", fake.drops)
	}
	if len(fake.items[b.ID]) != 5 {
		t.Errorf("%d items left, want 5", len(fake.items[b.ID]))
	}
	if len(*events) != 1 || (*events)[0].Action != "branch.conflict_take_live" {
		t.Fatalf("audit = %+v, want one branch.conflict_take_live row", *events)
	}
	if got := flashText(t, rec); got != "Took the live version. The branch change is gone." {
		t.Errorf("flash = %q", got)
	}
}

func TestBranchConflictActionsNeedKindPermission(t *testing.T) {
	c, fake, b, events := conflictRig(t)
	for _, tc := range []struct {
		id   int64
		what string
	}{{3, "site_settings"}, {4, "theme_settings"}} {
		for _, action := range []string{"keep", "take-live"} {
			rec := c.do(http.MethodPost, itemURL(b, tc.id, action), "editor-token", url.Values{"token": {"1"}}, nil)
			if rec.Code != http.StatusForbidden {
				t.Errorf("editor %s on a %s item = %d, want 403", action, tc.what, rec.Code)
			}
		}
	}
	if len(fake.rebases) != 0 || len(fake.drops) != 0 || len(*events) != 0 {
		t.Errorf("a refused request still acted: %d rebases, %d drops, %d audit rows", len(fake.rebases), len(fake.drops), len(*events))
	}
	// The owner may; so may the editor on a page.
	if rec := c.do(http.MethodPost, itemURL(b, 3, "take-live"), "owner-token", url.Values{"token": {"1"}}, nil); rec.Code != http.StatusSeeOther {
		t.Errorf("owner take live on a site_settings item = %d, want 303", rec.Code)
	}
	if rec := c.do(http.MethodPost, itemURL(b, 1, "take-live"), "editor-token", url.Values{"token": {"1"}}, nil); rec.Code != http.StatusSeeOther {
		t.Errorf("editor take live on a page = %d, want 303", rec.Code)
	}
}

func TestBranchConflictActionsOnBranchPassGuard(t *testing.T) {
	c, _, b, _ := conflictRig(t)
	// Each action gets an item of its own, because Keep branch bumps the revision of the one it re-bases.
	for action, item := range map[string]int64{"keep": 1, "take-live": 6} {
		rec := c.do(http.MethodPost, itemURL(b, item, action), "owner-token", url.Values{"token": {"1"}}, nil)
		if rec.Code == http.StatusConflict {
			t.Errorf("%s on a branch session = 409, the guard refused it: %s", action, rec.Body.String())
		}
	}
}

func TestBranchConflictActionsClosedBranch(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	fake.branches[b.ID].Status = branch.StatusMerged
	c.sessions.byToken["owner-token"].BranchID = nil
	rec := c.do(http.MethodPost, itemURL(b, 1, "take-live"), "owner-token", url.Values{"token": {"1"}}, nil)
	if rec.Code != http.StatusSeeOther || len(fake.drops) != 0 {
		t.Fatalf("take live on a closed branch = %d, %d drops; want a redirect and no call", rec.Code, len(fake.drops))
	}
	if got := flashText(t, rec); got != "That branch is not open." {
		t.Errorf("flash = %q", got)
	}
}

// deleteItem is a delete of the entry fid(13) on the branch, with item id 7.
func deleteItem() changeset.BranchItem {
	return changeset.BranchItem{ID: 7, Kind: changeset.KindEntity, Op: changeset.OpDelete, TargetID: fid(13).String(), Rev: 1}
}

// Not parallel: it installs a process-wide authorizer.
func TestMayActOnBranchItemDeleteNeedsDelete(t *testing.T) {
	c, fake, b, _ := conflictRig(t)
	fake.items[b.ID] = append(fake.items[b.ID], deleteItem())
	authzstate.Set(denyAction{authz.ActionEntityDelete})
	t.Cleanup(authzstate.Reset)

	ctx := context.WithValue(context.Background(), userKey, &CurrentUser{ID: c.editor.ID.String(), Role: string(c.editor.Role)})
	items := fake.items[b.ID]
	if ok, err := c.a.mayActOnBranchItem(ctx, items[0]); err != nil || !ok {
		t.Errorf("publish item = %v, %v; want allowed", ok, err)
	}
	if ok, err := c.a.mayActOnBranchItem(ctx, items[len(items)-1]); err != nil || ok {
		t.Errorf("delete item = %v, %v; want refused without entity.delete", ok, err)
	}
	rec := c.do(http.MethodPost, itemURL(b, 7, "keep"), "editor-token", url.Values{"token": {"1"}}, nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("keep on a delete item without entity.delete = %d, want 403", rec.Code)
	}
	if len(fake.rebases) != 0 {
		t.Errorf("a refused keep still re-based %d items", len(fake.rebases))
	}
}
