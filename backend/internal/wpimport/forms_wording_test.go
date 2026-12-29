package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

// The visitor must read what they agree to, not a one-word label.
func TestConsentWording(t *testing.T) {
	long := strings.Repeat("We keep your details. ", 12)
	for _, c := range []struct{ text, help, label, wantHelp string }{
		{"I agree that you keep <a href=\"/privacy/\">these details</a>.", "", "I agree that you keep these details.", ""},
		{"", "", "Consent", ""},
		{long, "", "Consent", strings.TrimSpace(long)},
	} {
		f := form.FormField{Type: form.FieldTypeConsent, Label: "Consent", Text: c.text, HelpText: c.help}
		if consentWording(&f); f.Label != c.label || f.HelpText != c.wantHelp {
			t.Errorf("%.30q: label %q, help %q", c.text, f.Label, f.HelpText)
		}
	}
}

// With first_as_label the first value asks for a choice and cannot be sent.
func TestCF7FirstAsLabel(t *testing.T) {
	f := MapCF7(`<label> Bike [select* bike first_as_label "Choose one" "Road" "Gravel"]</label>`).Fields[0]
	if f.Placeholder != "Choose one" || len(f.Options) != 2 || f.Options[0].Label != "Road" || !f.Required {
		t.Errorf("field = %+v", f)
	}
	if f := MapCF7(`[select bike "Road" "Gravel"]`).Fields[0]; f.Placeholder != "" || len(f.Options) != 2 {
		t.Errorf("without the option: %+v", f)
	}
}
