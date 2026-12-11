//go:build integration

package changeset

import (
	"errors"
	"testing"
)

func (f *fixture) attrs(id string) map[string]any {
	f.t.Helper()
	var m map[string]any
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT attributes FROM hatamoto_entities WHERE id = $1`, id).Scan(&m); err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *fixture) originOf(id string) string {
	f.t.Helper()
	var o string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT origin FROM hatamoto_entities WHERE id = $1`, id).Scan(&o); err != nil {
		f.t.Fatal(err)
	}
	return o
}

func TestSuggestPublishAccept(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sp-acc-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": "suggested", "phone": "123"}))

	// The entry moves on after staging: the current entry wins for every key but the suggested ones.
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET attributes = attributes || '{"keep":"mine","phone":"old"}', name = 'Renamed' WHERE id = $1`, target); err != nil {
		t.Fatal(err)
	}

	if err := f.eng.Classify(f.ctx, cs); err != nil {
		t.Fatal(err)
	}
	var risk, reason string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT risk, risk_reason FROM hatamoto_changeset_items WHERE changeset_id = $1`, cs).Scan(&risk, &reason); err != nil || risk != string(RiskHigh) || reason != string(ReasonSuggestedEdit) {
		t.Fatalf("risk = %q/%q, %v", risk, reason, err)
	}
	if _, err := f.eng.PublishReviewed(f.ctx, cs); !errors.Is(err, ErrUndecided) {
		t.Fatalf("undecided publish err = %v, want ErrUndecided", err)
	}
	if got, _ := f.eng.SuggestionStates(f.ctx, "alpha", []string{target}); got[target] != SuggestionOpen {
		t.Errorf("state = %q, want open", got[target])
	}

	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	res, err := f.eng.PublishReviewed(f.ctx, cs)
	if err != nil || res.Applied != 1 {
		t.Fatalf("publish = %+v, %v", res, err)
	}
	a := f.attrs(target)
	if a["content"] != "suggested" || a["phone"] != "123" || a["keep"] != "mine" {
		t.Errorf("attributes = %v", a)
	}
	if o := f.originOf(target); o != "owner" {
		t.Errorf("origin = %q, want owner", o)
	}
	var name string
	f.db.Pool().QueryRow(f.ctx, `SELECT name FROM hatamoto_entities WHERE id = $1`, target).Scan(&name)
	if name != "Renamed" {
		t.Errorf("name = %q, want it untouched", name)
	}
	if got, _ := f.eng.SuggestionStates(f.ctx, "alpha", []string{target}); got[target] != SuggestionAccepted {
		t.Errorf("state = %q, want accepted", got[target])
	}

	if _, err := f.eng.Revert(f.ctx, cs); err != nil {
		t.Fatal(err)
	}
	a = f.attrs(target)
	if a["content"] != "x" || a["phone"] != "old" || a["keep"] != "mine" || f.originOf(target) != "owner" {
		t.Errorf("after revert attributes = %v origin %q", a, f.originOf(target))
	}
}

// The plain Publish path carries no decision, so it refuses a suggested edit.
func TestSuggestPublishAllRefusesUndecided(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sp-all-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": "y"}))
	if _, err := f.eng.Publish(f.ctx, cs); !errors.Is(err, ErrUndecided) {
		t.Fatalf("Publish err = %v, want ErrUndecided", err)
	}
	if a := f.attrs(target); a["content"] != "x" {
		t.Errorf("attributes = %v, want unchanged", a)
	}
}

// An accepted suggestion on another plugin's entry must not hand the entry to the suggester.
func TestSuggestPublishKeepsOrigin(t *testing.T) {
	f := newFixture(t)
	owned := f.madeBy("beta", "sp-org-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(owned, map[string]any{"content": "y"}))
	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.PublishReviewed(f.ctx, cs); err != nil {
		t.Fatal(err)
	}
	if o := f.originOf(owned); o != "plugin:beta" {
		t.Errorf("origin = %q, want plugin:beta", o)
	}
	if a := f.attrs(owned); a["content"] != "y" {
		t.Errorf("attributes = %v", a)
	}
}

func TestSuggestPublishDecline(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sp-dec-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": "no"}))
	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionDropped); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.PublishReviewed(f.ctx, cs); err != nil {
		t.Fatal(err)
	}
	if a := f.attrs(target); a["content"] != "x" {
		t.Errorf("attributes = %v, want unchanged", a)
	}
	if r := f.itemResult(cs, 1); r != ResultDropped {
		t.Errorf("result = %q, want dropped", r)
	}
	if got, _ := f.eng.SuggestionStates(f.ctx, "alpha", []string{target}); got[target] != SuggestionDeclined {
		t.Errorf("state = %q, want declined", got[target])
	}
}

func TestSuggestPublishInvalidSkipsOnlyThatItem(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sp-bad-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": 5}))
	f.stage(cs, f.entityItem("fresh-"+f.tag, "sp-fresh-"+f.tag, "ok"))
	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	res, err := f.eng.PublishReviewed(f.ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || res.Skipped != 1 {
		t.Errorf("applied %d skipped %d, want 1 and 1", res.Applied, res.Skipped)
	}
	if r := f.itemResult(cs, 1); r != ResultSkippedConflict {
		t.Errorf("suggestion result = %q, want skipped_conflict", r)
	}
	if r := f.itemResult(cs, 2); r != ResultApplied {
		t.Errorf("ordinary result = %q, want applied", r)
	}
	if a := f.attrs(target); a["content"] != "x" {
		t.Errorf("attributes = %v, want unchanged", a)
	}
	if got, _ := f.eng.SuggestionStates(f.ctx, "alpha", []string{target}); got[target] != SuggestionDeclined {
		t.Errorf("state = %q, want declined", got[target])
	}
}

// Values the entry refuses outside the schema validator (two cut markers, a
// bad access value) skip their own item and leave the rest of the publish alone.
func TestSuggestPublishRefusedValuesSkipOnlyThatItem(t *testing.T) {
	f := newFixture(t)
	cuts := f.madeBy("", "sp-cuts-"+f.tag)
	access := f.madeBy("", "sp-acc-"+f.tag)
	good := f.madeBy("", "sp-good-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(cuts, map[string]any{"content": `a<hr class="hm-cut">b<hr class="hm-cut">c`}))
	f.stage(cs, f.suggestion(access, map[string]any{"access": "paid"}))
	f.stage(cs, f.suggestion(good, map[string]any{"content": "fine"}))
	if err := f.eng.SetDecisions(f.ctx, cs, []int{1, 2, 3}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	res, err := f.eng.PublishReviewed(f.ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || res.Skipped != 2 {
		t.Errorf("applied %d skipped %d, want 1 and 2", res.Applied, res.Skipped)
	}
	for seq, want := range map[int]string{1: ResultSkippedConflict, 2: ResultSkippedConflict, 3: ResultApplied} {
		if r := f.itemResult(cs, seq); r != want {
			t.Errorf("item %d result = %q, want %q", seq, r, want)
		}
	}
	if a := f.attrs(good); a["content"] != "fine" {
		t.Errorf("good attributes = %v", a)
	}
}

func TestSuggestPublishTakenOverIsSkipped(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sp-own-"+f.tag)
	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": "y"}))
	// The entry becomes the plugin's after staging.
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET origin = 'plugin:alpha' WHERE id = $1`, target); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	res, err := f.eng.PublishReviewed(f.ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 0 || res.Skipped != 1 {
		t.Errorf("applied %d skipped %d, want 0 and 1", res.Applied, res.Skipped)
	}
	if r := f.itemResult(cs, 1); r != ResultSkippedOther {
		t.Errorf("result = %q, want skipped_other", r)
	}
	if a := f.attrs(target); a["content"] != "x" {
		t.Errorf("attributes = %v, want unchanged", a)
	}
}
