//go:build integration

package changeset

import (
	"slices"
	"strings"
	"testing"
)

// ownerEntry publishes an entry the owner made, of the standing fixture's schema.
func (s *standingFixture) ownerEntry(slug string) string {
	s.t.Helper()
	cs := s.begin("")
	s.stage(cs, Item{Kind: KindEntity, Op: OpUpsert, SourceKey: "own-" + slug, Payload: s.payload(slug, s.attrs())})
	s.publish(cs)
	id, ok, err := s.eng.Resolve(s.ctx, "", KindEntity, "own-"+slug)
	if err != nil || !ok {
		s.t.Fatalf("resolve: %v %v", ok, err)
	}
	return id
}

func (s *standingFixture) suggest(cs int64, target string, attrs map[string]any) {
	s.t.Helper()
	fields := make([]string, 0, len(attrs))
	for k := range attrs {
		fields = append(fields, k)
	}
	slices.Sort(fields)
	s.stage(cs, Item{Kind: KindEntity, Op: OpUpsert, TargetID: target, Suggested: true,
		Payload: raw(map[string]any{"schema": s.slug, "attributes": attrs, "fields": fields})})
}

func TestSuggestStandingWaits(t *testing.T) {
	s := newStandingFixture(t)
	entry := s.ownerEntry("sr-stand-" + s.tag)

	// An update that qualifies on its own, with a suggestion beside it.
	cs := s.update(func(a map[string]any) { a["price"] = 12.0 })
	if v := s.verdict(cs); !v.OK {
		t.Fatalf("without the suggestion: %+v", v)
	}
	s.suggest(cs, entry, map[string]any{"title": "Suggested"})
	v := s.mustWait(cs)
	if !strings.Contains(strings.Join(v.Reasons, " "), suggestionWaits) {
		t.Errorf("reasons = %v, want %q", v.Reasons, suggestionWaits)
	}
	if got := s.attrsOf(entry)["title"]; got != "Hello" {
		t.Errorf("title = %v, want unchanged", got)
	}
}

func (s *standingFixture) attrsOf(id string) map[string]any { return s.fixture.attrs(id) }

func TestSuggestReviewReads(t *testing.T) {
	s := newStandingFixture(t)
	entry := s.ownerEntry("sr-rev-" + s.tag)

	cs := s.begin(standingPlugin)
	s.stage(cs, Item{Kind: KindEntity, Op: OpUpsert, SourceKey: "k-" + s.tag, TargetID: s.target, BaseToken: s.entityToken(s.target),
		Payload: s.payload("s-"+s.tag, s.attrs())})
	s.suggest(cs, entry, map[string]any{"title": "Suggested", "caption": "New caption"})
	if err := s.eng.Classify(s.ctx, cs); err != nil {
		t.Fatal(err)
	}

	// The entry is edited after the suggestion: the review shows the current value.
	if _, err := s.db.Pool().Exec(s.ctx, `UPDATE hatamoto_entities SET attributes = attributes || '{"title":"Edited since"}' WHERE id = $1`, entry); err != nil {
		t.Fatal(err)
	}
	// ... and so does the plugin's own entry, which makes its item stale; the suggestion never is.
	if _, err := s.db.Pool().Exec(s.ctx, `UPDATE hatamoto_entities SET updated_at = updated_at + interval '1 second' WHERE id = $1`, s.target); err != nil {
		t.Fatal(err)
	}

	counts, err := s.eng.ReviewCounts(s.ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if counts.High != 0 || counts.Suggested != 1 {
		t.Errorf("counts high=%d suggested=%d, want 0 and 1", counts.High, counts.Suggested)
	}
	if len(counts.ByKind) != 1 || counts.ByKind[0].Updated != 1 || counts.ByKind[0].New != 0 {
		t.Errorf("by kind = %+v, want the one ordinary update", counts.ByKind)
	}
	risky, err := s.eng.ReviewRiskyItems(s.ctx, cs, 10, 0)
	if err != nil || len(risky) != 0 {
		t.Errorf("risky = %+v, %v", risky, err)
	}
	stale, err := s.eng.StaleSeqs(s.ctx, cs)
	if err != nil || len(stale) != 1 || stale[0].Seq != 1 {
		t.Errorf("stale = %+v, %v, want only the ordinary item", stale, err)
	}

	edits, err := s.eng.ReviewSuggestedEdits(s.ctx, cs)
	if err != nil || len(edits) != 1 {
		t.Fatalf("edits = %+v, %v", edits, err)
	}
	e := edits[0]
	if e.Seq != 2 || e.TargetID != entry || e.EntryName != "N" || e.Schema != s.slug || e.Decision != "" {
		t.Errorf("edit = %+v", e)
	}
	want := []FieldChange{{"caption", "(empty)", "New caption"}, {"title", "Edited since", "Suggested"}}
	if !slices.Equal(e.Fields, want) {
		t.Errorf("fields = %+v, want %+v", e.Fields, want)
	}

	if err := s.eng.SetDecisions(s.ctx, cs, []int{2}, DecisionApproved); err != nil {
		t.Fatal(err)
	}
	if edits, _ := s.eng.ReviewSuggestedEdits(s.ctx, cs); edits[0].Decision != DecisionApproved {
		t.Errorf("decision = %q", edits[0].Decision)
	}
	if counts, _ := s.eng.ReviewCounts(s.ctx, cs); counts.Suggested != 0 {
		t.Errorf("decided suggestion still counted: %d", counts.Suggested)
	}
}
