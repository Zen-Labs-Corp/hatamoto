package packages

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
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
	// The list reads no archive: a plugin's licence is taken from the live row.
	row := vr.Row()
	if row.Manifest == nil {
		row.Manifest = live.Manifest
	}
	if needsDeveloperIndex(live, vr) && idx == nil {
		tv.Refused = refusalText(FallbackUntrusted, errNoDeveloperIndex)
	} else if rv, ok := revocationFor(row, idx); ok {
		tv.Refused = refusalText(FallbackRevoked, errors.New(rv.Reason))
	} else if err := m.usable(ctx, row); err != nil {
		tv.Refused = refusalText(FallbackUntrusted, err)
	}
	return tv
}

// errNoDeveloperIndex is why a developer version cannot be activated while the index is unreadable.
var errNoDeveloperIndex = errors.New("the developer index could not be read")

// needsDeveloperIndex reports whether activating vr must be checked against a
// readable developer index: it is a developer version, or the live row was
// revoked and activating would clear that.
func needsDeveloperIndex(live Row, vr VersionRow) bool {
	return vr.Developer || (live.Developer && live.DisabledReason != "")
}

// rollbackIndexGate fails closed for a rollback that needs the developer index:
// an unreadable or switched off index refuses, and so does a revocation of the
// target by key or name. The live row's own revocation counts through the same
// index read, so a revoked developer cannot be put back live by hiding the index.
func (m *Manager) rollbackIndexGate(ctx context.Context, live Row, vr VersionRow) (string, error) {
	if !needsDeveloperIndex(live, vr) {
		return "", nil
	}
	idx, err := m.DeveloperIndex(ctx, false)
	if err != nil {
		return FallbackUntrusted, fmt.Errorf("%w: %v", errNoDeveloperIndex, err)
	}
	if rv, ok := revocationFor(Row{Developer: true, Name: vr.Name, Version: vr.Version, SignerKeyID: vr.SignerKeyID}, idx); ok {
		return FallbackRevoked, errors.New(rv.Reason)
	}
	return "", nil
}

// rollbackPolicy runs the install policy that applies to a stored archive, as
// checkPolicy does for a new one: OnlySigners, the owner's switch for unsigned
// archives, and the developer grant for a developer archive. The trust set and
// signature are versionTrust's business.
func (m *Manager) rollbackPolicy(ctx context.Context, p *Package, vr VersionRow) error {
	if len(m.OnlySigners) > 0 && !slices.Contains(m.OnlySigners, signerOf(p)) {
		return ErrSignerNotAllowed
	}
	switch {
	case vr.Developer:
		_, err := m.developerGrant(ctx, p, ErrUntrustedKey)
		return err
	case signerOf(p) == "" && vr.Source != SourceDev:
		cfg, err := m.store.Config(ctx)
		if err != nil {
			return err
		}
		if !cfg.AllowUnsigned {
			return ErrUnsignedNotAllowed
		}
	}
	return nil
}

// developerIndexIfNeeded is developerIndexOrNil when activating any of rows
// needs the index, nil otherwise: a page of registry themes never waits on it.
func (m *Manager) developerIndexIfNeeded(ctx context.Context, live Row, rows []VersionRow) *Index {
	for _, vr := range rows {
		if needsDeveloperIndex(live, vr) {
			return m.developerIndexOrNil(ctx)
		}
	}
	return nil
}

// developerIndexOrNil reads the cached developer index; nil when it is unreadable.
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
	idx := m.developerIndexIfNeeded(ctx, live, rows)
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
	c := &RollbackCheck{ThemeVersion: m.themeVersion(ctx, vr, live, m.developerIndexIfNeeded(ctx, live, []VersionRow{vr}))}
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

// rollbackTarget loads the kept version of live's kind and runs the full
// gate: versionTrust, the index gate, the install policy, then
// CheckDeveloperPin(live, p, vr.DeveloperKey). Used by CheckRollback, Rollback
// and the plugin rollback.
func (m *Manager) rollbackTarget(ctx context.Context, live Row, sha string) (*Package, VersionRow, error) {
	return m.loadRollbackTarget(ctx, live, sha, false)
}

// errAutoDeveloper is why a developer version is never put back automatically.
var errAutoDeveloper = errors.New("developer packages are not rolled back automatically")

// loadRollbackTarget is rollbackTarget. With auto set it is safe under m.mu: a
// developer version is refused, since checking it can fetch the developer
// index, and applying a revocation from that fetch takes m.mu.
func (m *Manager) loadRollbackTarget(ctx context.Context, live Row, sha string, auto bool) (*Package, VersionRow, error) {
	p, vr, err := m.store.Version(ctx, live.Kind, live.Name, sha)
	if err != nil {
		return nil, vr, err
	}
	if auto && (vr.Developer || live.Developer) {
		return nil, vr, &RollbackRefusedError{Fallback: FallbackUntrusted, Err: errAutoDeveloper}
	}
	if fallback, err := m.versionTrust(ctx, p, vr); fallback != "" {
		return nil, vr, &RollbackRefusedError{Fallback: fallback, Err: err}
	}
	if !auto {
		if fallback, err := m.rollbackIndexGate(ctx, live, vr); fallback != "" {
			return nil, vr, &RollbackRefusedError{Fallback: fallback, Err: err}
		}
	}
	if err := m.rollbackPolicy(ctx, p, vr); err != nil {
		fallback := FallbackUntrusted
		if errors.Is(err, ErrRevoked) {
			fallback = FallbackRevoked
		}
		return nil, vr, &RollbackRefusedError{Fallback: fallback, Err: err}
	}
	if err := CheckDeveloperPin(live, p, vr.DeveloperKey); err != nil {
		return nil, vr, &RollbackRefusedError{Fallback: FallbackUntrusted, Err: err}
	}
	return p, vr, nil
}

// RollbackOptions chooses what a theme rollback does besides installing the kept version.
type RollbackOptions struct {
	// RestoreSettings stores the settings that version had (ErrNoSettingsRecord when none).
	RestoreSettings bool
	// Force activates even when content uses section types the version lacks.
	Force bool
}

// Rollback installs a kept version of an installed theme again and makes it the
// site's theme. The package row, the restored settings and the active theme
// are written in one transaction; the history trigger records the new
// theme_active state.
func (m *Manager) Rollback(ctx context.Context, name, sha string, o RollbackOptions) error {
	live, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return err
	}
	if live.State == StateUninstalling {
		return ErrUninstalling
	}
	if sha == live.SHA256 {
		return ErrVersionCurrent
	}
	p, vr, err := m.rollbackTarget(ctx, live, sha)
	if err != nil {
		return err
	}
	if m.Engine != nil {
		if !o.Force {
			missing, err := m.missingFor(ctx, []fs.FS{p.FS()})
			if err != nil {
				return err
			}
			if len(missing) > 0 {
				return &MissingSectionsError{Missing: missing}
			}
		}
		if err := m.Engine.CheckTheme(p.FS()); err != nil {
			return &ParseError{Msg: "the theme does not render: " + err.Error()}
		}
	}
	var settings jsontext.Value
	if o.RestoreSettings {
		var ok bool
		if settings, _, ok, err = m.settingsAtLastActive(ctx, name, sha); err != nil {
			return err
		} else if !ok {
			return ErrNoSettingsRecord
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	cur, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return err
	}
	if cur.SHA256 == sha {
		return ErrVersionCurrent
	}
	// The index gate ran before the lock. It must not run again here: it can
	// fetch the index, and a revocation it applies calls Reconcile, which takes
	// m.mu. Only the row is re-checked: a refusal if it was revoked or replaced
	// since that gate read it.
	if cur.SHA256 != live.SHA256 || cur.DisabledReason != live.DisabledReason {
		if cur.DisabledReason != "" && live.DisabledReason == "" {
			return &RollbackRefusedError{Fallback: FallbackRevoked, Err: errors.New(cur.DisabledReason)}
		}
		return &RollbackRefusedError{Fallback: FallbackUntrusted, Err: errors.New("the installed version changed, try again")}
	}
	cfg, err := m.store.Config(ctx)
	if err != nil {
		return err
	}
	activate := cfg.ActiveTheme != name
	if err := database.InTx(ctx, m.Pool, func(tx pgx.Tx) error {
		if err := m.store.put(ctx, tx, p, vr.Source, true, vr.DeveloperKey); err != nil {
			return err
		}
		if settings != nil {
			if err := PutThemeSettingsTx(ctx, tx, name, settings); err != nil {
				return err
			}
		}
		if activate {
			return setActiveThemeTx(ctx, tx, name)
		}
		return nil
	}); err != nil {
		return err
	}
	m.reconcile(ctx)
	kept := "kept"
	if o.RestoreSettings {
		kept = "restored"
	}
	m.Audit(ctx, "package.rollback", "theme:"+name, map[string]any{
		"version": p.Version, "sha256": sha, "signer": signerOf(p),
		"from_version": cur.Version, "from_sha256": cur.SHA256, "from_signer": cur.SignerKeyID,
		"settings": kept, "activated": activate, "forced": o.Force,
	})
	return m.theme.err
}
