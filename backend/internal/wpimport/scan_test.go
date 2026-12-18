package wpimport

import (
	"strings"
	"testing"
)

func TestSummaryFormsImportedPlural(t *testing.T) {
	for n, want := range map[int]string{1: "Forms imported: 1 form shortcode is replaced by the imported forms\n", 3: "Forms imported: 3 form shortcodes are replaced by the imported forms\n"} {
		if got := (&Report{FormsImported: n}).Summary(); !strings.Contains(got, want) {
			t.Errorf("summary for %d lacks %q:\n%s", n, want, got)
		}
	}
}
