package wpimport

import "testing"

func TestNormalizeUndoState(t *testing.T) {
	for in, want := range map[string]string{
		"": UndoNone, "none": UndoNone, "bogus": UndoNone,
		"ready": UndoReady, "broken": UndoBroken, "undoing": UndoUndoing, "partial": UndoPartial, "undone": UndoUndone,
	} {
		if got := NormalizeUndoState(in); got != want {
			t.Errorf("NormalizeUndoState(%q) = %q, want %q", in, got, want)
		}
	}
}
