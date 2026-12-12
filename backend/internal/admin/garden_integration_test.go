//go:build integration

package admin

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/overview"
)

// TestGardenMarksIntegration is the per-user tick and snooze over the real
// marks table: a tick belongs to one user and one set of facts.
func TestGardenMarksIntegration(t *testing.T) {
	p := newPGRig(t)
	p.a.deps.Overview = overview.NewStore(p.db)
	ff := newFakeForms()
	contact := ff.addForm("Contact", contactFields...)
	for range 3 {
		ff.addSub(contact, form.SubmissionStatusNew, time.Now().Add(-time.Hour), map[string]any{"name": "Ada"})
	}
	p.a.deps.Growth.Forms = ff
	fu := &fakeUpdates{state: UpdatesState{Running: "1.4.2", Mode: "off"}}
	p.a.deps.Updates = fu

	view := func(who string) map[string]gardenItem {
		t.Helper()
		ctx, v, u := gardenAs(p.rig, who)
		out := map[string]gardenItem{}
		for _, it := range gardenAll(p.a.buildGarden(ctx, v, u, "inbox")) {
			out[it.Key] = it
		}
		return out
	}
	mark := func(token, key, do string) {
		t.Helper()
		rec := p.do("POST", "/admin/overview/mark", token, url.Values{"key": {key}, "do": {do}}, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s %s: status %d", do, key, rec.Code)
		}
	}

	// A (the owner) ticks "new submissions": A sees a flower, B (the editor) still sees it open.
	if it := view("owner")["forms:new"]; it.Key == "" || it.Done {
		t.Fatalf("new submissions should start open for the owner: %+v", it)
	}
	mark("owner-token", "forms:new", "done")
	if it := view("owner")["forms:new"]; !it.Done {
		t.Errorf("the owner ticked it today: %+v", it)
	}
	if it := view("editor")["forms:new"]; it.Key == "" || it.Done {
		t.Errorf("a tick is per user, the editor must still see it open: %+v", it)
	}

	// A 4th submission changes the facts: it reopens for A.
	ff.addSub(contact, form.SubmissionStatusNew, time.Now(), map[string]any{"name": "Bob"})
	if it := view("owner")["forms:new"]; it.Key == "" || it.Done {
		t.Errorf("a 4th submission should reopen the item: %+v", it)
	}

	// Snoozing "Update check" hides it for A until its value changes.
	const key = "health:Site/Update check"
	if _, ok := view("owner")[key]; !ok {
		t.Fatal("updates off should be an item for the owner")
	}
	mark("owner-token", key, "snooze")
	if _, ok := view("owner")[key]; ok {
		t.Error("a snoozed item must be hidden")
	}
	fu.state = UpdatesState{Running: "1.4.2", Mode: "notify", Status: UpdatesStatus{Decision: updNotify}}
	if _, ok := view("owner")[key]; !ok {
		t.Error("the update check changed value: the snooze must end")
	}
}
