package admin

import (
	"encoding/json/jsontext"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/changeset"
)

func TestEntityEditorShowsLiveOnBranch(t *testing.T) {
	c, fake, b := branchContentRig(t)
	id := fid(12)
	it := itemOf(t, changeset.KindEntity, id.String(), changeset.EntityPayload{Schema: "service", Name: "Beta service", Slug: "beta", Locale: "en",
		Status: "draft", Attributes: jsontext.Value(`{"summary":"Branch summary"}`)})
	it.ID = 1
	fake.items[b.ID] = []changeset.BranchItem{it}
	path := "/admin/entities/" + id.String()

	body := c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String()
	has(t, body, `id="branch-live"`, "Live (now)", "The second", "Branch summary")
	if !strings.Contains(body, `href="/admin/branches/`+b.ID.String()+`"`) {
		t.Error("the Live card does not link to the Branch page")
	}

	// A conflict shows its label in the card.
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: id.String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	has(t, c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String(), "Changed on live")

	// A slow conflict check does not hold the editor: the card is shown without the label after the budget.
	fake.conflictDelay = 3 * time.Second
	start := time.Now()
	body = c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the editor took %v, want it to stop waiting after the conflict budget", took)
	}
	has(t, body, `id="branch-live"`, "Branch summary")
	if strings.Contains(body, "Changed on live") {
		t.Error("the card shows a conflict label the check never returned")
	}
	fake.conflictDelay = 0

	// Off the branch there is no card.
	c.sessions.byToken["owner-token"].BranchID = nil
	if body := c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String(); strings.Contains(body, `id="branch-live"`) {
		t.Error("the Live card shows off a branch")
	}
}

func TestEntityEditorNoLiveCardWithoutItem(t *testing.T) {
	c, _, _ := branchContentRig(t)
	body := c.do(http.MethodGet, "/admin/entities/"+fid(12).String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, `id="branch-live"`) {
		t.Error("the Live card shows for an entry the branch does not change")
	}
}
