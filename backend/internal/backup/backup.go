// Package backup produces and manages owner-run backups: one tar per backup
// holding the core dump, one dump per plugin schema, the portability export
// and a manifest. Records live on disk (a sidecar next to each archive), so
// listing and deleting work with the database down and survive a restore.
package backup

import (
	"regexp"
	"time"
)

// Kind says why a backup was taken.
type Kind string

const (
	KindManual    Kind = "manual"
	KindPreUpdate Kind = "pre_update"
	// KindScheduled is a backup the off-site schedule started.
	KindScheduled Kind = "scheduled"
	// KindPreRestore is a backup the admin restore takes before it replaces the site.
	KindPreRestore Kind = "pre_restore"
)

// State is where a backup is in its life.
type State string

const (
	StateRunning State = "running"
	StateOK      State = "ok"
	StateFailed  State = "failed"
)

// Info is the sidecar record of one backup.
type Info struct {
	ID      string    `json:"id"`
	Kind    Kind      `json:"kind"`
	Target  string    `json:"target,omitempty"`
	State   State     `json:"state"`
	Step    string    `json:"step,omitempty"`
	Percent int       `json:"percent"`
	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
	Size    int64     `json:"size,omitzero"`
	Parts   []string  `json:"parts,omitempty"`
	Plugins []string  `json:"plugins,omitempty"`
	// MediaMissing counts media files the database references that were not
	// on disk; the backup is still OK, it just lacks them.
	MediaMissing int `json:"media_missing,omitzero"`
	// MediaRowless counts files in the media store that no media row refers
	// to, so the backup does not carry them; MediaRowlessSample names the
	// first few. The backup is still OK, this is only a warning.
	MediaRowless       int      `json:"media_rowless,omitzero"`
	MediaRowlessSample []string `json:"media_rowless_sample,omitempty"`
	// SHA256 is the hex digest of the archive, set when it was uploaded
	// off-site. Offsite is "uploaded" or "failed" once an upload was tried and
	// OffsiteError says why a failed one failed; all empty for local-only backups.
	SHA256       string `json:"sha256,omitempty"`
	Offsite      string `json:"offsite,omitempty"`
	OffsiteError string `json:"offsite_error,omitempty"`
	// OffsiteEncrypted is true when the off-site copy is an age-encrypted
	// .tar.age; SHA256 is then the hash of that ciphertext.
	OffsiteEncrypted bool `json:"offsite_encrypted,omitzero"`
}

var idPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-(manual|pre_update|scheduled|pre_restore)$`)

// ValidID reports whether id has the shape NewID produces. Anything that
// reaches the file system goes through it first.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// NewID is the id of a backup of kind created at t.
func NewID(t time.Time, kind Kind) string {
	return t.UTC().Format("20060102T150405Z") + "-" + string(kind)
}

const (
	archiveExt = ".tar"
	sidecarExt = ".json"
	lockName   = ".lock"
	tmpPrefix  = ".tmp-"
)
