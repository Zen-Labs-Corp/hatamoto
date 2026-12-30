package form

import (
	"reflect"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestConsentRecords(t *testing.T) {
	t.Parallel()
	fields := []FormField{
		{ID: "a", Type: FieldTypeConsent, Name: "terms", Label: "I accept the terms", Link: "/terms"},
		{ID: "b", Type: FieldTypeConsent, Name: "news", Label: "Send me news"},
		{ID: "c", Type: FieldTypeConsent, Name: "hidden", Label: "Hidden one"},
		{ID: "d", Type: FieldTypeText, Name: "name", Label: "Name"},
	}
	// "hidden" was dropped by Validate (logic), so it has no answer.
	got := ConsentRecords(fields, map[string]any{"terms": "Yes", "news": "Yes", "name": "Ada"})
	if len(got) != 2 || got[0].Field != "terms" || got[1].Field != "news" || got[1].Link != "" {
		t.Fatalf("records = %+v", got)
	}
	if got[0].Version != ConsentVersion("I accept the terms", "/terms") || len(got[0].Version) != 12 {
		t.Errorf("version = %q", got[0].Version)
	}
	if ConsentVersion("a", "b") == ConsentVersion("a", "c") || ConsentVersion("a", "b") == ConsentVersion("x", "b") {
		t.Error("version must change with the label and the link")
	}
	if ConsentRecords(fields, map[string]any{"name": "Ada"}) != nil {
		t.Error("no consent answers must give no records")
	}
}

func TestSubmissionMetadataConsentRoundTrip(t *testing.T) {
	t.Parallel()
	in := SubmissionMetadata{PageURL: "https://x.test/c", Consent: []ConsentRecord{{Field: "terms", Label: "Terms", Link: "/t", Version: "0123456789ab"}}}
	raw, err := jsonx.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out SubmissionMetadata
	if err := jsonx.Unmarshal(raw, &out, jsonx.Stored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip: %+v -> %s -> %+v", in, raw, out)
	}
	bare, err := jsonx.Marshal(SubmissionMetadata{PageURL: "p"})
	if err != nil || string(bare) != `{"page_url":"p"}` {
		t.Errorf("empty consent must be omitted: %s %v", bare, err)
	}
}
