package sdk

import "encoding/json/jsontext"

// MaxSuggestionQuery caps SuggestionQuery.EntityIDs.
const MaxSuggestionQuery = 100

// States of a suggested edit as changeset.entity.suggestions reports them.
const (
	// SuggestionOpen waits for the owner's decision.
	SuggestionOpen = "open"
	// SuggestionAccepted was applied.
	SuggestionAccepted = "accepted"
	// SuggestionDeclined was dropped, conflicted or was reverted.
	SuggestionDeclined = "declined"
	// SuggestionNone means no suggestion is on record (never made, or its
	// changeset was discarded or expired).
	SuggestionNone = "none"
)

// EntitySuggest is the argument of changeset.entity.suggest: new values for
// top-level attribute keys of an entry the plugin does not own. The run must
// list the entry's schema and these fields in "suggests".
type EntitySuggest struct {
	EntityID string                    `json:"entity_id"`
	Fields   map[string]jsontext.Value `json:"fields"`
}

// SuggestionQuery is the argument of changeset.entity.suggestions.
type SuggestionQuery struct {
	EntityIDs []string `json:"entity_ids"`
}

// SuggestionState is the state of the plugin's latest suggestion for one entry.
type SuggestionState struct {
	EntityID string `json:"entity_id"`
	State    string `json:"state"`
}

// SuggestionStates is the result of changeset.entity.suggestions, in the order
// of the query.
type SuggestionStates struct {
	States []SuggestionState `json:"states"`
}
