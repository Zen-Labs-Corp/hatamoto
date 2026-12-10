package wpimport

import "github.com/google/uuid"

// Reasons a rule is left as it is. They are shared by the importer, the report
// and the tests so the wording stays stable.
const (
	KeptEdited        = "kept: you changed it"
	KeptDeleted       = "kept: you deleted it"
	KeptOwner         = "kept: you wrote a rule for it"
	SkipPagePublished = "a published page holds this path"
	SkipOtherHost     = "other host"
)

// OriginOldSite labels rules found by asking the old site.
const OriginOldSite = "old site"

// RedirectRulesResult is what the redirect rules step did. It is a pointer on
// Result: runs stored before the step existed load it as nil and show nothing.
type RedirectRulesResult struct {
	Added     int `json:"added,omitzero"`
	Updated   int `json:"updated,omitzero"`
	Unchanged int `json:"unchanged,omitzero"`
	// ByOrigin counts the rules written or confirmed per source of rules
	// ("Redirection file", "old site"); a map so another source can join.
	ByOrigin map[string]int `json:"by_origin,omitempty"`
	// Skipped holds the parser's skips and the rules left alone ("kept: ...").
	Skipped []RedirectSkip `json:"skipped,omitempty"`
	// KeptDrafts are pages imported as drafts because a rule answers at their path.
	KeptDrafts []KeptDraft `json:"kept_drafts,omitempty"`
	// Probe is what asking the old site found; nil when it did not run.
	Probe *ProbeResult `json:"probe,omitempty"`
	// External lists written rules whose target is on another site.
	External []RedirectTarget `json:"external,omitempty"`
	// OverLimit counts file rules past MaxRedirectRules; they were not imported.
	OverLimit int `json:"over_limit,omitzero"`
	// UnknownShape counts file rows of an unknown shape per origin.
	UnknownShape map[string]int `json:"unknown_shape,omitempty"`
}

// RedirectTarget is a written rule and where it sends visitors.
type RedirectTarget struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// KeptDraft is a page imported as a draft because a redirect rule owns its path.
type KeptDraft struct {
	Path     string    `json:"path"`
	Target   string    `json:"target"`
	EntityID uuid.UUID `json:"entity_id"`
}

// ProbeResult counts what asking the old site about unresolved links found.
type ProbeResult struct {
	Checked     int `json:"checked,omitzero"`
	Added       int `json:"added,omitzero"`
	NotFound    int `json:"not_found,omitzero"`
	NotImported int `json:"not_imported,omitzero"`
	Unreachable int `json:"unreachable,omitzero"`
	NotChecked  int `json:"not_checked,omitzero"`
}
