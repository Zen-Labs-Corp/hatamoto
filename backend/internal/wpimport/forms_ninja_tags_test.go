package wpimport

import (
	"strings"
	"testing"
)

// A Ninja Forms success message with merge tags: the imported message is plain
// text, so a visitor would read "{field:your_name}" as typed.
func TestNinjaSuccessMessageDropsMergeTags(t *testing.T) {
	in := `{"settings":{"title":"Quote"},"fields":[{"type":"textbox","key":"your_name","label":"Your name"},{"type":"submit","label":"Send"}],
"actions":[{"type":"successmessage","active":"1","success_msg":"<p>Thanks {field:your_name}, we will reply from {wp:site_title} soon.</p>"}]}`
	forms, err := ParseNinjaExport(strings.NewReader(in))
	if err != nil || len(forms) != 1 {
		t.Fatalf("forms = %v, err = %v", forms, err)
	}
	got := forms[0].Mapped.Settings.SuccessMessage
	if strings.ContainsAny(got, "{}") || !strings.HasPrefix(got, "Thanks") || !strings.HasSuffix(got, "soon.") {
		t.Errorf("success message = %q, want the text without merge tags", got)
	}
}
