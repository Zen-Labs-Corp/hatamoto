package branch

import (
	"testing"
	"time"
)

// TestBranchCanUndo checks the undo window: 30 days from the merge, and never after an undo or for an unmerged branch.
func TestBranchCanUndo(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	b := &Branch{Status: StatusMerged, MergedAt: &at}
	if !b.CanUndo(at.Add(29 * 24 * time.Hour)) {
		t.Error("day 29 should allow undo")
	}
	if b.CanUndo(at.Add(UndoWindow + time.Second)) {
		t.Error("after the window undo must be refused")
	}
	undone := at.Add(time.Hour)
	b.UndoneAt = &undone
	if b.CanUndo(at.Add(time.Hour)) {
		t.Error("an undone merge cannot be undone again")
	}
	if (&Branch{Status: StatusOpen}).CanUndo(at) || !(&Branch{}).UndoUntil().IsZero() {
		t.Error("an unmerged branch has no undo")
	}
}
