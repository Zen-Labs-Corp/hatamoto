package form

import (
	"crypto/sha256"
	"encoding/hex"
)

// ConsentRecord is the wording a visitor agreed to when they ticked a consent
// field: the label and link as the form showed them, and a short Version that
// changes whenever either does.
type ConsentRecord struct {
	Field   string `json:"field"`
	Label   string `json:"label"`
	Link    string `json:"link,omitempty"`
	Version string `json:"version"`
}

// ConsentVersion is the first 12 hex characters of the SHA-256 of
// label + "\n" + link.
func ConsentVersion(label, link string) string {
	sum := sha256.Sum256([]byte(label + "\n" + link))
	return hex.EncodeToString(sum[:])[:12]
}

// ConsentRecords lists the consent fields the visitor agreed to. answers is
// what Validate returned: it holds "Yes" only for a consent field that was
// shown and ticked, so a field hidden by logic never gets a record.
func ConsentRecords(fields []FormField, answers map[string]any) []ConsentRecord {
	var out []ConsentRecord
	for i := range fields {
		f := &fields[i]
		if f.Type != FieldTypeConsent || f.Name == "" || answers[f.Name] != "Yes" {
			continue
		}
		label := fieldLabel(f)
		out = append(out, ConsentRecord{Field: f.Name, Label: label, Link: f.Link, Version: ConsentVersion(label, f.Link)})
	}
	return out
}
