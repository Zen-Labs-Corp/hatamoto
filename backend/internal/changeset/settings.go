package changeset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// SettingObjectSite is the object of every site settings target.
const SettingObjectSite = "site"

// settingSegmentRE is what every '.'-separated part of a settings path, and the
// object, must match.
var settingSegmentRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// SettingTarget builds a settings target id "<object>:<path>".
func SettingTarget(object, path string) string {
	return object + ":" + path
}

// ParseSettingTarget splits a settings target at the first ':'. Both parts must
// be non-empty and the object and every '.'-separated path segment must match
// ^[A-Za-z0-9_-]{1,64}$.
func ParseSettingTarget(id string) (object, path string, err error) {
	object, path, ok := strings.Cut(id, ":")
	if !ok || object == "" || path == "" || !settingSegmentRE.MatchString(object) {
		return "", "", fmt.Errorf("%w: settings target %q", ErrInvalidItem, id)
	}
	for _, seg := range strings.Split(path, ".") {
		if !settingSegmentRE.MatchString(seg) {
			return "", "", fmt.Errorf("%w: settings target %q", ErrInvalidItem, id)
		}
	}
	return object, path, nil
}

// isSettingsKind reports whether k is one of the two settings kinds.
func isSettingsKind(k Kind) bool {
	return k == KindSiteSettings || k == KindThemeSettings
}

// SettingToken is the per-key base token: the hex sha256 of the canonical JSON
// of the value. A nil or absent value hashes as null.
func SettingToken(v jsontext.Value) string {
	var x any
	if len(v) > 0 {
		if err := jsonx.Unmarshal(v, &x, jsonx.StoredLoose); err != nil {
			x = string(v)
		}
	}
	b, err := jsonx.Marshal(x, jsonx.Output)
	if err != nil {
		b = []byte("null")
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SettingPayload is the payload of a settings item: the new value of the key.
type SettingPayload struct {
	Value jsontext.Value `json:"value"`
}

// checkSettingItem validates a settings item without the database: a target is
// required (never a source key), it parses, a site key is allowlisted, a theme
// key is one top-level segment, an upsert carries a value and no files.
func checkSettingItem(it Item) error {
	if it.SourceKey != "" || it.TargetID == "" {
		return fmt.Errorf("%w: a settings item needs a target and no source key", ErrInvalidItem)
	}
	object, path, err := ParseSettingTarget(it.TargetID)
	if err != nil {
		return err
	}
	switch it.Kind {
	case KindSiteSettings:
		if object != SettingObjectSite {
			return fmt.Errorf("%w: site settings target %q", ErrInvalidItem, it.TargetID)
		}
		if !siteconfig.BranchKeyAllowed(path) {
			return fmt.Errorf("%w: %w: %q", ErrInvalidItem, siteconfig.ErrKeyNotAllowed, path)
		}
	case KindThemeSettings:
		if strings.Contains(path, ".") {
			return fmt.Errorf("%w: theme settings take one top-level key, got %q", ErrInvalidItem, path)
		}
	}
	if len(it.BlobKeys) > 0 {
		return fmt.Errorf("%w: a settings item carries no files", ErrInvalidItem)
	}
	if it.Op == OpUpsert {
		var p SettingPayload
		if err := jsonx.Unmarshal(it.Payload, &p, jsonx.StoredLoose); err != nil || len(p.Value) == 0 {
			return fmt.Errorf("%w: a settings upsert needs a value", ErrInvalidItem)
		}
	}
	return nil
}

// settingLiveToken is the token of one live settings key (see liveToken). It
// never returns "" or ErrInvalidItem for a target that parses.
func settingLiveToken(ctx context.Context, tx pgx.Tx, kind Kind, targetID string) (string, error) {
	v, err := settingLiveValue(ctx, tx, kind, targetID, true)
	if err != nil {
		return "", err
	}
	return SettingToken(v), nil
}

// settingLiveValue is the live stored value of one settings key (nil when
// absent). lock takes the site config row FOR UPDATE, which a read-only
// transaction must not ask for.
func settingLiveValue(ctx context.Context, tx pgx.Tx, kind Kind, targetID string, lock bool) (jsontext.Value, error) {
	object, path, err := ParseSettingTarget(targetID)
	if err != nil {
		return nil, err
	}
	if kind == KindSiteSettings {
		read := siteconfig.KeyValueReadTx
		if lock {
			read = siteconfig.KeyValueTx
		}
		v, _, err := read(ctx, tx, path)
		if errors.Is(err, siteconfig.ErrKeyNotAllowed) {
			return nil, fmt.Errorf("%w: %w", ErrInvalidItem, err)
		}
		return v, err
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT settings -> $2::text FROM hatamoto_theme_settings WHERE theme = $1`, object, path).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to read theme setting: %w", err)
	}
	return raw, nil
}
