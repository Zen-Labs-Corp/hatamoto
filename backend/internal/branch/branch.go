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
	// StatusMerged is a branch whose changes went live.
	StatusMerged Status = "merged"
	// StatusDiscarded is a branch that was thrown away.
	StatusDiscarded Status = "discarded"
)

// MaxOpen is the most open branches a site may have.
const MaxOpen = 20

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
}
