//go:build integration

package changeset

import (
	"errors"
	"testing"
	"time"
)

func TestSuggestOnBehalfStages(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sh-stage-"+f.tag)
	before := f.attrs(target)

	cs, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", f.suggestion(target, map[string]any{"content": "y"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND target_id = $2 AND suggested_by = 'plugin:alpha'`, cs, target); n != 1 {
		t.Errorf("suggested items = %d, want 1", n)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_runs r JOIN hatamoto_changesets c ON c.run_id = r.id WHERE c.id = $1 AND r.state = 'finished' AND r.plugin = 'alpha'`, cs); n != 1 {
		t.Errorf("finished runs = %d, want 1", n)
	}
	if items, _ := f.counters(cs); items != 1 {
		t.Errorf("item_count = %d, want 1", items)
	}
	if got := f.attrs(target); got["content"] != before["content"] {
		t.Errorf("entity content = %v, want it unchanged (%v)", got["content"], before["content"])
	}
}

func TestSuggestOnBehalfRefusesOpen(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sh-open-"+f.tag)
	if _, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", f.suggestion(target, map[string]any{"content": "y"})); err != nil {
		t.Fatal(err)
	}
	changesets := f.count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = 'alpha'`)
	runs := f.count(`SELECT count(*) FROM hatamoto_runs WHERE plugin = 'alpha'`)

	_, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", f.suggestion(target, map[string]any{"content": "z"}))
	if !errors.Is(err, ErrSuggestionOpen) {
		t.Fatalf("second call err = %v, want ErrSuggestionOpen", err)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE target_id = $1 AND suggested_by = 'plugin:alpha' AND result IS NULL`, target); n != 1 {
		t.Errorf("open items = %d, want 1", n)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = 'alpha'`); n != changesets {
		t.Errorf("changesets = %d, want %d", n, changesets)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_runs WHERE plugin = 'alpha'`); n != runs {
		t.Errorf("runs = %d, want %d", n, runs)
	}
}

func TestSuggestOnBehalfOwnLeavesNothing(t *testing.T) {
	f := newFixture(t)
	own := f.madeBy("alpha", "sh-own-"+f.tag)
	changesets := f.count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = 'alpha'`)
	runs := f.count(`SELECT count(*) FROM hatamoto_runs WHERE plugin = 'alpha'`)

	_, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", f.suggestion(own, map[string]any{"content": "y"}))
	if !errors.Is(err, ErrSuggestOwn) {
		t.Fatalf("err = %v, want ErrSuggestOwn", err)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = 'alpha'`); n != changesets {
		t.Errorf("changesets = %d, want %d", n, changesets)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_runs WHERE plugin = 'alpha'`); n != runs {
		t.Errorf("runs = %d, want %d", n, runs)
	}

	notSuggested := f.suggestion(own, map[string]any{"content": "y"})
	notSuggested.Suggested = false
	if _, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", notSuggested); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("unsuggested item err = %v, want ErrInvalidItem", err)
	}
}

func TestOpenSuggestion(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sh-read-"+f.tag)
	if _, _, ok, err := f.eng.OpenSuggestion(f.ctx, "alpha", target); err != nil || ok {
		t.Fatalf("before: ok = %v, err = %v, want none", ok, err)
	}
	cs, err := f.eng.SuggestOnBehalf(f.ctx, "alpha", f.suggestion(target, map[string]any{"content": "y"}))
	if err != nil {
		t.Fatal(err)
	}
	id, expires, ok, err := f.eng.OpenSuggestion(f.ctx, "alpha", target)
	if err != nil || !ok || id != cs {
		t.Fatalf("OpenSuggestion = %d, %v, %v, want %d", id, ok, err, cs)
	}
	if d := expires.Sub(f.now.Add(TTL)).Abs(); d > time.Second {
		t.Errorf("expires = %v, want about %v", expires, f.now.Add(TTL))
	}
	if _, _, ok, _ := f.eng.OpenSuggestion(f.ctx, "beta", target); ok {
		t.Error("another plugin sees the suggestion")
	}

	if err := f.eng.SetDecisions(f.ctx, cs, []int{1}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.PublishReviewed(f.ctx, cs); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := f.eng.OpenSuggestion(f.ctx, "alpha", target); err != nil || ok {
		t.Errorf("after publish: ok = %v, err = %v, want none", ok, err)
	}
}
