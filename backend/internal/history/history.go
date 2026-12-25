// Package history reads the content history the database triggers write to
// hatamoto_history: one row per state of an object, valid in [valid_from, valid_to).
package history

import (
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Kind names a class of recorded objects.
type Kind string

// The recorded kinds.
const (
	KindMenu            Kind = "menu"
	KindMenuItem        Kind = "menu_item"
	KindTerm            Kind = "term"
	KindRedirect        Kind = "redirect"
	KindSiteConfig      Kind = "site_config"
	KindThemeSettings   Kind = "theme_settings"
	KindThemeActive     Kind = "theme_active"
	KindEntitySchema    Kind = "entity_schema"
	KindMediaMeta       Kind = "media_meta"
	KindEntityPublished Kind = "entity_published"
)

// SiteObject is the object id of the singleton kinds (site_config, theme_active).
const SiteObject = "site"

var allKinds = []Kind{
	KindMenu, KindMenuItem, KindTerm, KindRedirect, KindSiteConfig,
	KindThemeSettings, KindThemeActive, KindEntitySchema, KindMediaMeta,
	KindEntityPublished,
}

// Kinds returns every recorded kind.
func Kinds() []Kind {
	return append([]Kind(nil), allKinds...)
}

// Valid reports whether k is a recorded kind.
func (k Kind) Valid() bool {
	for _, c := range allKinds {
		if c == k {
			return true
		}
	}
	return false
}

// ErrNotFound means the object had no state at the requested time.
var ErrNotFound = errors.New("history: no state at that time")

// Version is one state of an object.
type Version struct {
	ID        int64
	Kind      Kind
	ObjectID  string
	Snapshot  jsontext.Value
	Op        string // baseline|insert|update
	ValidFrom time.Time
	ValidTo   *time.Time
	ChangedBy *uuid.UUID
	EndedBy   *uuid.UUID
}
