package packages

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
)

// ThemeHistory is what past-date rendering reads from the history store.
type ThemeHistory interface {
	AsOf(ctx context.Context, k history.Kind, objectID string, at time.Time) (*history.Version, error)
	Start(ctx context.Context, k history.Kind) (time.Time, bool, error)
}

// Why a past date is shown in today's theme.
const (
	FallbackMissing   = "missing"   // that version's package was not kept (installed before versions were kept)
	FallbackRevoked   = "revoked"   // its signature or developer was revoked
	FallbackUntrusted = "untrusted" // its signer is no longer trusted, or dev packages are off
	FallbackInvalid   = "invalid"   // it does not load, compile or pass CheckTheme on this version
	FallbackRender    = "render"    // the page itself failed to render (set by the server)
)

// asOfBuildTimeout bounds building an old theme's engine. The build is shared
// through the cache, so it must not depend on one request's context.
var asOfBuildTimeout = 30 * time.Second // a var for tests

// AsOfTheme is the theme a past date renders with.
type AsOfTheme struct {
	// Name, Version and SHA256 are as recorded at that time; Name "" is the built-in theme.
	Name, Version, SHA256 string
	// Engine is nil when the caller renders with the engine it already has:
	// the theme and its settings are today's, or Fallback says why they are used.
	// It is the validation (CheckTheme) result, shared by every past date of one theme
	// version; the server builds its own data-bound engine once per (time, theme) source.
	Engine *render.Engine
	// Fallback is "" or a Fallback* reason (Engine is nil then).
	Fallback string
	// Err is the detail for the log, never shown.
	Err error
	// Layers and Settings are what Engine was built from, for a caller that builds
	// its own engine (the history-aware data source). Settings is shared and
	// read-only. Key identifies Name, SHA256 and the stored settings. All three
	// are set only with Engine.
	Layers   []fs.FS
	Settings map[string]any
	Key      string
	// Transient is set when Err may pass (a history or database read failed, a build
	// timed out): callers cache what they built from this result only briefly.
	Transient bool
}

// AsOfTheme resolves the theme package, version and settings that were active
// at at. It never changes the live engine; engines it returns are built with
// their settings and never changed afterwards.
func (m *Manager) AsOfTheme(ctx context.Context, at time.Time) AsOfTheme {
	if m.History == nil || m.NewPreview == nil {
		return AsOfTheme{}
	}
	act, err := asOfClamped(ctx, m.History, history.KindThemeActive, history.SiteObject, at)
	if err != nil {
		return AsOfTheme{Err: err, Transient: !errors.Is(err, history.ErrNotFound)} // ErrNotFound: nothing recorded, today's theme
	}
	name, version, sha := themeActiveSnapshot(act.Snapshot)
	var stored jsontext.Value
	if name != "" {
		if stored, err = m.storedSettingsAsOf(ctx, name, at); err != nil {
			return AsOfTheme{Err: err, Transient: true}
		}
	}
	out := AsOfTheme{Name: name, Version: version, SHA256: sha}
	if name != "" && sha == "" {
		out.Fallback = FallbackMissing
		return out
	}
	// The cheap case first, with no archive read: the same package and settings as live.
	if m.sameAsLive(ctx, name, sha, stored) {
		return out
	}
	key := asOfKey(name, sha, stored)
	res := m.asOf.get(key, func() asOfResult {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), asOfBuildTimeout)
		defer cancel()
		r := m.buildAsOf(bctx, name, sha, stored)
		if r.eng == nil && bctx.Err() != nil {
			r.transient = true // the build ran out of time in some step: try again soon
		}
		return r
	})
	out.Engine, out.Fallback, out.Err, out.Transient = res.eng, res.fallback, res.err, res.transient
	if res.eng != nil {
		out.Layers, out.Settings, out.Key = res.layers, res.settings, key
	}
	return out
}

// buildAsOf runs on a cache miss: archive read, trust, parse, compile.
func (m *Manager) buildAsOf(ctx context.Context, name, sha string, stored jsontext.Value) asOfResult {
	var layers []fs.FS
	var schema jsontext.Value // the built-in theme has none and needs no trust check
	if name != "" {
		p, vr, err := m.store.Version(ctx, KindTheme, name, sha)
		if errors.Is(err, ErrNotFound) {
			return asOfResult{fallback: FallbackMissing, err: err}
		}
		if err != nil {
			return asOfResult{fallback: FallbackInvalid, err: err, transient: true}
		}
		if reason, err := m.versionTrust(ctx, p, vr); reason != "" {
			return asOfResult{fallback: reason, err: err}
		}
		var meta ThemeMeta
		if err := jsonx.Unmarshal(p.Manifest, &meta, jsonx.StoredLoose); err != nil {
			return asOfResult{fallback: FallbackInvalid, err: err}
		}
		if len(meta.SettingsSchema) > 0 && string(meta.SettingsSchema) != "null" {
			schema = meta.SettingsSchema
		}
		layers = []fs.FS{p.FS()}
	}
	settings := map[string]any{}
	_ = jsonx.Unmarshal(pluginhost.MergeDefaults(schema, stored), &settings, jsonx.StoredLoose)
	eng, err := m.NewPreview(layers, settings) // settings are fixed here, never changed later
	if err == nil && len(layers) > 0 {
		err = eng.CheckTheme(layers...)
	}
	if err != nil {
		return asOfResult{fallback: FallbackInvalid, err: err}
	}
	return asOfResult{eng: eng, layers: layers, settings: settings}
}

// versionTrust says why a kept version must not be loaded: "" when it may be.
func (m *Manager) versionTrust(ctx context.Context, p *Package, vr VersionRow) (string, error) {
	row := vr.Row()
	if live, err := m.store.Get(ctx, vr.Kind, vr.Name); err == nil && live.SHA256 == vr.SHA256 && live.DisabledReason != "" {
		return FallbackRevoked, errors.New(live.DisabledReason)
	}
	if vr.Developer {
		// An unreadable index does not revoke, as in the revocation sweep.
		if idx, err := m.DeveloperIndex(ctx, false); err == nil {
			if rv, ok := revocationFor(row, idx); ok {
				return FallbackRevoked, fmt.Errorf("revoked: %s", rv.Reason)
			}
		}
	}
	if err := m.usable(ctx, row); err != nil {
		return FallbackUntrusted, err
	}
	trust := m.Trust
	if vr.Developer {
		var err error
		if trust, err = developerRowTrust(row); err != nil {
			return FallbackUntrusted, err
		}
	}
	if vr.SignerKeyID != "" {
		if err := trust.Verify(p); err != nil {
			return FallbackUntrusted, err
		}
	}
	return "", nil
}

// sameAsLive reports whether the live theme is this package with these
// settings. It only reads: the live engine is never touched. A live theme that
// reconcile blocked has no name, so it never matches a named theme.
func (m *Manager) sameAsLive(ctx context.Context, name, sha string, stored jsontext.Value) bool {
	m.mu.Lock()
	live := m.theme
	m.mu.Unlock()
	if name != live.name || sha != live.sha {
		return false
	}
	if name == "" {
		return true
	}
	now, err := m.store.ThemeSettings(ctx, name)
	return err == nil && asOfKey("", "", now) == asOfKey("", "", stored)
}

// storedSettingsAsOf is the settings object the theme had stored at at ({} when none).
func (m *Manager) storedSettingsAsOf(ctx context.Context, name string, at time.Time) (jsontext.Value, error) {
	v, err := asOfClamped(ctx, m.History, history.KindThemeSettings, name, at)
	if errors.Is(err, history.ErrNotFound) {
		return jsontext.Value(`{}`), nil
	}
	if err != nil {
		return nil, err
	}
	return themeSettingsSnapshot(v.Snapshot), nil
}

// themeActiveSnapshot decodes {"name","version","sha256"}; nulls are the built-in theme.
func themeActiveSnapshot(snap jsontext.Value) (name, version, sha string) {
	var s struct {
		Name    *string `json:"name"`
		Version *string `json:"version"`
		SHA256  *string `json:"sha256"`
	}
	_ = jsonx.Unmarshal(snap, &s, jsonx.StoredLoose)
	if s.Name != nil && *s.Name != DefaultTheme {
		name = *s.Name
		if s.Version != nil {
			version = *s.Version
		}
		if s.SHA256 != nil {
			sha = *s.SHA256
		}
	}
	return name, version, sha
}

// themeSettingsSnapshot is the settings object of a {"theme","settings"} snapshot.
func themeSettingsSnapshot(snap jsontext.Value) jsontext.Value {
	var s struct {
		Settings jsontext.Value `json:"settings"`
	}
	if err := jsonx.Unmarshal(snap, &s, jsonx.StoredLoose); err != nil || len(s.Settings) == 0 || string(s.Settings) == "null" {
		return jsontext.Value(`{}`)
	}
	return s.Settings
}

// asOfClamped is AsOf, except that a time before the kind's first recorded
// state reads that first state: the baseline is what such a date shows.
func asOfClamped(ctx context.Context, h ThemeHistory, k history.Kind, object string, at time.Time) (*history.Version, error) {
	v, err := h.AsOf(ctx, k, object, at)
	if !errors.Is(err, history.ErrNotFound) {
		return v, err
	}
	start, ok, serr := h.Start(ctx, k)
	if serr != nil {
		return nil, serr
	}
	if ok && at.Before(start) {
		return h.AsOf(ctx, k, object, start)
	}
	return nil, history.ErrNotFound
}
