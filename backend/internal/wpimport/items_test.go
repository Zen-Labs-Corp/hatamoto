package wpimport

import (
	"strings"
	"testing"
)

// The line about items edited here is read in the admin report as much as in
// the command's output: it speaks of the wizard's switch and the flag, never
// of JSON keys, and counts one item as one.
func TestEditsWarning(t *testing.T) {
	for _, tc := range []struct {
		over, kept int
		want       []string
	}{
		{0, 0, nil},
		{1, 0, []string{"1 item you edited here since the last import was overwritten with the WordPress version.", "Keep my edits on re-import", "--keep-edited"}},
		{3, 0, []string{"3 items you edited here since the last import were overwritten"}},
		{0, 1, []string{"1 item you edited here since the last import was left as it is, so its changes in WordPress are not here."}},
		{2, 2, []string{"2 items you edited here since the last import were overwritten", "2 items you edited here since the last import were left as they are"}},
	} {
		got := editsWarning(tc.over, tc.kept)
		if tc.want == nil && got != "" {
			t.Errorf("%d, %d: %q, want none", tc.over, tc.kept, got)
		}
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%d, %d: %q lacks %q", tc.over, tc.kept, got, w)
			}
		}
		for _, bad := range []string{"overwritten_edits", "kept_edits", "(see "} {
			if strings.Contains(got, bad) {
				t.Errorf("%d, %d: %q has %q", tc.over, tc.kept, got, bad)
			}
		}
	}
}

// A run into an empty site that already holds what earlier runs of the same
// source imported is a re-sync: the note says so instead of "empty".
func TestApplySiteStateResync(t *testing.T) {
	var first, again Report
	first.ApplySiteState(&SiteState{Mode: ModeEmpty, Starter: 1})
	again.ApplySiteState(&SiteState{Mode: ModeEmpty, Imported: 14})
	if !strings.Contains(first.ModeNote, "is empty") || first.ImportedItems != 0 {
		t.Errorf("first import: %q, %d", first.ModeNote, first.ImportedItems)
	}
	if strings.Contains(again.ModeNote, "is empty") || !strings.Contains(again.ModeNote, "earlier imports of this WordPress site brought in (14 items)") || again.ImportedItems != 14 {
		t.Errorf("re-sync: %q, %d", again.ModeNote, again.ImportedItems)
	}
}
