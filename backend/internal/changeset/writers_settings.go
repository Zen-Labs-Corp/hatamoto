package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// Conflict reasons of the settings writers.
const (
	reasonThemeChanged = "the active theme changed"
	reasonInvalidValue = "the value is not valid for the theme"
)

// ReasonInvalidValue is the Conflict reason of a theme settings item whose resulting object
// fails the theme's validation.
const ReasonInvalidValue = reasonInvalidValue

// SiteSettingsWriter applies site_settings items one key at a time. It emits
// no events and no audit entry; only After invalidates.
type SiteSettingsWriter struct {
	// Invalidate drops the cached site config and pages; nil skips it.
	Invalidate func(context.Context)
}

// Apply writes one key of the site settings row, unless it changed live since
// the item's base token.
func (w SiteSettingsWriter) Apply(ctx context.Context, tx Tx, _ string, it Item, target string) (Outcome, error) {
	if err := checkSettingItem(it); err != nil {
		return Outcome{}, err
	}
	_, path, err := ParseSettingTarget(target)
	if err != nil {
		return Outcome{}, err
	}
	cur, _, err := siteconfig.KeyValueTx(ctx, tx, path)
	if err != nil {
		return Outcome{}, err
	}
	if it.BaseToken != "" && SettingToken(cur) != it.BaseToken {
		return Outcome{TargetID: target, Conflict: true, Detail: reasonMoved}, nil
	}
	value, del, err := settingChange(it)
	if err != nil {
		return Outcome{}, err
	}
	if err := siteconfig.SetKeyTx(ctx, tx, path, value, del); err != nil {
		return Outcome{}, err
	}
	return Outcome{TargetID: target, Before: cur}, nil
}

// Restore puts the key back to its pre-image, or removes it when it was absent.
func (w SiteSettingsWriter) Restore(ctx context.Context, tx Tx, it StoredItem) (func(context.Context), error) {
	_, path, err := ParseSettingTarget(it.TargetID)
	if err != nil {
		return nil, err
	}
	if err := siteconfig.SetKeyTx(ctx, tx, path, it.Before, it.Before == nil); err != nil {
		return nil, err
	}
	return w.Invalidate, nil
}

// After invalidates the site config and page cache once per publish.
func (w SiteSettingsWriter) After(ctx context.Context, applied []AppliedItem) {
	if len(applied) > 0 && w.Invalidate != nil {
		w.Invalidate(ctx)
	}
}

// ThemeSettingsWriter applies theme_settings items to the active theme's stored
// settings, one top-level key at a time. The theme package is injected because
// it imports this one.
type ThemeSettingsWriter struct {
	// Active returns the active theme's name; nil or "" refuses every item.
	Active func() string
	// Validate checks a whole settings object against the theme's schema; nil skips it.
	Validate func(ctx context.Context, theme string, settings jsontext.Value) error
	// Put stores a whole settings object inside tx.
	Put func(ctx context.Context, tx Tx, theme string, settings jsontext.Value) error
	// Reload refreshes the active engine's settings after the commit; nil skips it.
	Reload func(ctx context.Context, theme string)
	// Invalidate drops the page cache; nil skips it.
	Invalidate func(context.Context)
}

// active returns the active theme's name, or "".
func (w ThemeSettingsWriter) active() string {
	if w.Active == nil {
		return ""
	}
	return w.Active()
}

// Apply writes one top-level key of the active theme's settings, unless the
// theme changed or the key changed live since the item's base token.
func (w ThemeSettingsWriter) Apply(ctx context.Context, tx Tx, _ string, it Item, target string) (Outcome, error) {
	if err := checkSettingItem(it); err != nil {
		return Outcome{}, err
	}
	theme, key, err := ParseSettingTarget(target)
	if err != nil {
		return Outcome{}, err
	}
	if act := w.active(); act == "" || act != theme {
		return Outcome{TargetID: target, Conflict: true, Detail: reasonThemeChanged}, nil
	}
	obj, err := lockThemeSettings(ctx, tx, theme)
	if err != nil {
		return Outcome{}, err
	}
	cur := obj[key]
	if it.BaseToken != "" && SettingToken(cur) != it.BaseToken {
		return Outcome{TargetID: target, Conflict: true, Detail: reasonMoved}, nil
	}
	value, del, err := settingChange(it)
	if err != nil {
		return Outcome{}, err
	}
	if del {
		delete(obj, key)
	} else {
		obj[key] = value
	}
	body, err := jsonx.Marshal(obj, jsonx.Output)
	if err != nil {
		return Outcome{}, fmt.Errorf("failed to encode theme settings: %w", err)
	}
	if w.Validate != nil {
		if err := w.Validate(ctx, theme, body); err != nil {
			return Outcome{TargetID: target, Conflict: true, Detail: reasonInvalidValue}, nil
		}
	}
	if err := w.put(ctx, tx, theme, body); err != nil {
		return Outcome{}, err
	}
	return Outcome{TargetID: target, Before: cur}, nil
}

// Restore puts the key back to its pre-image, or removes it when it was absent.
func (w ThemeSettingsWriter) Restore(ctx context.Context, tx Tx, it StoredItem) (func(context.Context), error) {
	theme, key, err := ParseSettingTarget(it.TargetID)
	if err != nil {
		return nil, err
	}
	obj, err := lockThemeSettings(ctx, tx, theme)
	if err != nil {
		return nil, err
	}
	if it.Before == nil {
		delete(obj, key)
	} else {
		obj[key] = it.Before
	}
	body, err := jsonx.Marshal(obj, jsonx.Output)
	if err != nil {
		return nil, fmt.Errorf("failed to encode theme settings: %w", err)
	}
	if err := w.put(ctx, tx, theme, body); err != nil {
		return nil, err
	}
	return func(ctx context.Context) { w.after(ctx, theme) }, nil
}

// After refreshes the active theme's settings and the page cache once per publish.
func (w ThemeSettingsWriter) After(ctx context.Context, applied []AppliedItem) {
	if len(applied) > 0 {
		w.after(ctx, w.active())
	}
}

// after reloads theme's settings (when it is named) and invalidates the page cache.
func (w ThemeSettingsWriter) after(ctx context.Context, theme string) {
	if theme != "" && w.Reload != nil {
		w.Reload(ctx, theme)
	}
	if w.Invalidate != nil {
		w.Invalidate(ctx)
	}
}

// put stores the settings object through the injected function.
func (w ThemeSettingsWriter) put(ctx context.Context, tx Tx, theme string, body jsontext.Value) error {
	if w.Put == nil {
		return errors.New("changeset: no theme settings store")
	}
	return w.Put(ctx, tx, theme, body)
}

// settingChange reads the new value of a settings item; del is true for a delete.
func settingChange(it Item) (value jsontext.Value, del bool, err error) {
	if it.Op == OpDelete {
		return nil, true, nil
	}
	var p SettingPayload
	if err := decodePayload(it.Payload, &p); err != nil {
		return nil, false, err
	}
	return p.Value, false, nil
}

// lockThemeSettings reads a theme's stored settings object FOR UPDATE; a theme
// with no row has an empty object. Values stay raw JSON.
func lockThemeSettings(ctx context.Context, tx Tx, theme string) (map[string]jsontext.Value, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT settings FROM hatamoto_theme_settings WHERE theme = $1 FOR UPDATE`, theme).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to read theme settings: %w", err)
	}
	obj := map[string]jsontext.Value{}
	if len(raw) > 0 {
		if err := jsonx.Unmarshal(raw, &obj, jsonx.StoredLoose); err != nil {
			return nil, fmt.Errorf("failed to decode theme settings: %w", err)
		}
	}
	if obj == nil {
		obj = map[string]jsontext.Value{}
	}
	return obj, nil
}
