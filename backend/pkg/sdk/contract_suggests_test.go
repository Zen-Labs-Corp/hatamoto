package sdk

import (
	jsonv2 "encoding/json/v2"
	"testing"
)

// TestContractSuggests pins the suggested edits surface (SDK 0.32).
func TestContractSuggests(t *testing.T) {
	if MaxSuggestFields != 32 {
		t.Errorf("MaxSuggestFields = %d, want 32", MaxSuggestFields)
	}
	if MaxSuggestionQuery != 100 {
		t.Errorf("MaxSuggestionQuery = %d, want 100", MaxSuggestionQuery)
	}
	if FnChangesetEntitySuggest != "changeset.entity.suggest" {
		t.Errorf("FnChangesetEntitySuggest = %q", FnChangesetEntitySuggest)
	}
	if FnChangesetEntitySuggestions != "changeset.entity.suggestions" {
		t.Errorf("FnChangesetEntitySuggestions = %q", FnChangesetEntitySuggestions)
	}
	for k, want := range map[string]string{SuggestionOpen: "open", SuggestionAccepted: "accepted", SuggestionDeclined: "declined", SuggestionNone: "none"} {
		if k != want {
			t.Errorf("state %q, want %q", k, want)
		}
	}
	var m Manifest
	in := `{"runs":[{"name":"r","suggests":[{"schema":"place","fields":["phone"]}]}]}`
	if err := jsonv2.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Runs) != 1 || len(m.Runs[0].Suggests) != 1 || m.Runs[0].Suggests[0].Schema != "place" || m.Runs[0].Suggests[0].Fields[0] != "phone" {
		t.Errorf("Suggests = %+v", m.Runs)
	}
}
