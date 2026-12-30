// Package branch holds named, long-lived edit changesets, a way to prepare
// several content changes away from the live site (docs/adr/0023-branches.md).
// A branch is a changeset of kind edit with no expiry; its items are saved in
// place and nothing live changes until a branch is merged.
package branch

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Status is where a branch is in its life.
type Status string

// The states of a branch.
const (
	// StatusOpen is a branch that takes saves.
	StatusOpen Status = "open"
	// StatusInReview is a branch sent as one review request; it takes no saves until it is sent back or withdrawn.
	StatusInReview Status = "in_review"
	// StatusMerged is a branch whose changes went live.
	StatusMerged Status = "merged"
	// StatusDiscarded is a branch that was thrown away.
	StatusDiscarded Status = "discarded"
)

// MaxOpen is the most active (open or in review) branches a site may have.
const MaxOpen = 20

// UndoWindow is how long after a merge the merge can be undone.
const UndoWindow = 30 * 24 * time.Hour

// Active reports whether the branch is open or in review: it counts towards MaxOpen and holds its name.
func (s Status) Active() bool { return s == StatusOpen || s == StatusInReview }

// maxNameLen is the longest branch name, in characters.
const maxNameLen = 80

// Errors of the store.
var (
	// ErrNotFound means no branch has that id.
	ErrNotFound = errors.New("branch not found")
	// ErrCapReached means the site already has MaxOpen open branches.
	ErrCapReached = errors.New("open branch limit reached")
	// ErrNameTaken means another open branch has that name, in any letter case.
	ErrNameTaken = errors.New("an open branch has that name")
	// ErrItemNotAllowed means the caller may not change everything the branch changes.
	ErrItemNotAllowed = errors.New("you may not change everything this branch changes")
	// ErrInvalidName means the name is empty or longer than 80 characters.
	ErrInvalidName = errors.New("invalid branch name")
	// ErrNotOpen means the branch was merged or discarded.
	ErrNotOpen = errors.New("branch is not open")
)

// Branch is a branch as the admin lists it.
type Branch struct {
	ID          uuid.UUID
	Name        string
	OwnerID     *uuid.UUID
	OwnerName   string
	Status      Status
	ChangesetID int64
	Changes     int
	CreatedAt   time.Time
	MergedAt    *time.Time
	DiscardedAt *time.Time

	// MergedBy is who merged the branch.
	MergedBy *uuid.UUID
	// MergedByName is the display name of MergedBy.
	MergedByName string
	// UndoneAt is when the merge was undone, if it was.
	UndoneAt *time.Time
	// ReviewRequestedBy is who sent the branch to review.
	ReviewRequestedBy *uuid.UUID
	// ReviewRequesterName is the display name of ReviewRequestedBy.
	ReviewRequesterName string
	// ReviewRequestedAt is when the branch was sent to review.
	ReviewRequestedAt *time.Time
	// ReviewNote is the note sent with the review request.
	ReviewNote string
}

// UndoUntil is the last moment the merge can be undone; zero when the branch is not merged.
func (b *Branch) UndoUntil() time.Time {
	if b.Status != StatusMerged || b.MergedAt == nil {
		return time.Time{}
	}
	return b.MergedAt.Add(UndoWindow)
}

// CanUndo reports whether the merge can be undone at now (merged, not undone, inside UndoWindow).
func (b *Branch) CanUndo(now time.Time) bool {
	return b.Status == StatusMerged && b.UndoneAt == nil && b.MergedAt != nil && !now.After(b.UndoUntil())
}
