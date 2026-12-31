package packages

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io/fs"
	"strings"
	"time"
)

// Errors a theme rollback reports to the owner.
var (
	// ErrVersionCurrent is returned when the requested version is already the installed one.
	ErrVersionCurrent = errors.New("package: that version is already the installed one")
	// ErrNoSettingsRecord is returned when restoring settings that were never recorded.
	ErrNoSettingsRecord = errors.New("package: no settings were recorded for that version")
)

// RollbackRefusedError says why a kept version may not be activated: Fallback is
// FallbackRevoked or FallbackUntrusted, Err the detail shown to the owner.
type RollbackRefusedError struct {
	Fallback string
	Err      error
}

// Error describes the refusal.
func (e *RollbackRefusedError) Error() string {
	return "package: that version cannot be activated: " + refusalText(e.Fallback, e.Err)
}

// Unwrap returns the detail of the refusal.
func (e *RollbackRefusedError) Unwrap() error { return e.Err }

// refusalText is the plain, lower case reason shown for a refused version.
func refusalText(fallback string, err error) string {
	if fallback == FallbackRevoked {
		// versionTrust already prefixes a developer revocation.
		return "revoked: " + strings.TrimPrefix(err.Error(), "revoked: ")
	}
	return "not trusted: " + err.Error()
}

// ThemeVersion is one kept version of an installed theme.
type ThemeVersion struct {
	// Version, SHA256 and SignerKeyID identify the kept archive.
	Version, SHA256, SignerKeyID string
	// Developer is set for a version from the developer index.
	Developer bool
	// KeptAt is when the version was first kept.
	KeptAt time.Time
	// Current is set for the live row's archive.
	Current bool
	// Refused is "" or why it cannot be activated (cheap checks only).
	Refused string
}

// RollbackCheck is what the confirm page shows for one target version.
type RollbackCheck struct {
	ThemeVersion
	// Missing lists section types content uses that the version does not render.
	Missing []MissingSection
	// SettingsAt is when the version last stopped being active; zero means no
	// settings record exists and restoring is not offered.
	SettingsAt time.Time
}

// themeLastActiver is the optional history lookup behind settings restore.
type themeLastActiver interface {
	ThemeLastActive(ctx context.Context, name, sha string) (time.Time, bool, error)
}

// themeVersion converts a kept row; live is the installed row and idx the
// developer index (nil when unreadable). No archive is read.
func (m *Manager) themeVersion(ctx context.Context, vr VersionRow, live Row, idx *Index) ThemeVersion {
	tv := ThemeVersion{Version: vr.Version, SHA256: vr.SHA256, SignerKeyID: vr.SignerKeyID,
		Developer: vr.Developer, KeptAt: vr.CreatedAt, Current: vr.SHA256 == live.SHA256}
	if tv.Current {
		return tv
	}
	if rv, ok := revocationFor(vr.Row(), idx); ok {
		tv.Refused = refusalText(FallbackRevoked, errors.New(rv.Reason))
	} else if err := m.usable(ctx, vr.Row()); err != nil {
		tv.Refused = refusalText(FallbackUntrusted, err)
	}
	return tv
}

// developerIndexOrNil reads the cached developer index; an unreadable one revokes nothing.
func (m *Manager) developerIndexOrNil(ctx context.Context) *Index {
	idx, err := m.DeveloperIndex(ctx, false)
	if err != nil {
		return nil
	}
	return idx
}

// ThemeVersions lists the kept versions of an installed theme, newest first. It
// returns ErrNotFound when the theme is not installed.
func (m *Manager) ThemeVersions(ctx context.Context, name string) ([]ThemeVersion, error) {
	live, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return nil, err
	}
	rows, err := m.store.Versions(ctx, KindTheme, name)
	if err != nil {
		return nil, err
	}
	idx := m.developerIndexOrNil(ctx)
	out := make([]ThemeVersion, 0, len(rows))
	for _, vr := range rows {
		tv := m.themeVersion(ctx, vr, live, idx)
		if tv.Current && live.DisabledReason != "" {
			tv.Refused = refusalText(FallbackRevoked, errors.New(live.DisabledReason))
		}
		out = append(out, tv)
	}
	return out, nil
}

// CheckRollback describes what activating the kept version sha of an installed
// theme would do. A refused version is described with Refused set, not as an
// error; ErrNotFound means the theme or the version does not exist.
func (m *Manager) CheckRollback(ctx context.Context, name, sha string) (*RollbackCheck, error) {
	live, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return nil, err
	}
	rows, err := m.store.Versions(ctx, KindTheme, name)
	if err != nil {
		return nil, err
	}
	var vr VersionRow
	found := false
	for _, r := range rows {
		if r.SHA256 == sha {
			vr, found = r, true
			break
		}
	}
	if !found {
		return nil, ErrNotFound
	}
	c := &RollbackCheck{ThemeVersion: m.themeVersion(ctx, vr, live, m.developerIndexOrNil(ctx))}
	if c.Current {
		return c, nil
	}
	p, _, err := m.rollbackTarget(ctx, live, sha)
	var refused *RollbackRefusedError
	switch {
	case errors.As(err, &refused):
		c.Refused = refusalText(refused.Fallback, refused.Err)
		return c, nil
	case err != nil:
		return nil, err
	}
	if m.Engine != nil {
		if c.Missing, err = m.missingFor(ctx, []fs.FS{p.FS()}); err != nil {
			return nil, err
		}
	}
	if _, at, ok, err := m.settingsAtLastActive(ctx, name, sha); err != nil {
		return nil, err
	} else if ok {
		c.SettingsAt = at
	}
	return c, nil
}

// settingsAtLastActive returns the stored settings object of name as it was 1µs before
// sha last stopped being active, and that instant; ok is false when there is no record.
func (m *Manager) settingsAtLastActive(ctx context.Context, name, sha string) (jsontext.Value, time.Time, bool, error) {
	h, ok := m.History.(themeLastActiver)
	if !ok {
		return nil, time.Time{}, false, nil
	}
	at, found, err := h.ThemeLastActive(ctx, name, sha)
	if err != nil || !found {
		return nil, time.Time{}, false, err
	}
	settings, err := m.storedSettingsAsOf(ctx, name, at.Add(-time.Microsecond))
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return settings, at, true, nil
}

// rollbackTarget loads the kept version and runs the full gate: versionTrust,
// then CheckDeveloperPin(live, p, vr.DeveloperKey). Used by CheckRollback and Rollback.
func (m *Manager) rollbackTarget(ctx context.Context, live Row, sha string) (*Package, VersionRow, error) {
	p, vr, err := m.store.Version(ctx, KindTheme, live.Name, sha)
	if err != nil {
		return nil, vr, err
	}
	if fallback, err := m.versionTrust(ctx, p, vr); fallback != "" {
		return nil, vr, &RollbackRefusedError{Fallback: fallback, Err: err}
	}
	if err := CheckDeveloperPin(live, p, vr.DeveloperKey); err != nil {
		return nil, vr, err
	}
	return p, vr, nil
}
