package historyrestore

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// sitePlanner restores the allowlisted site settings, one changeset item per differing key.
type sitePlanner struct{}

// themePlanner restores the settings of the active theme, one changeset item per differing key.
type themePlanner struct{}

func (sitePlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, live, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	changed, notRestored, err := siteconfig.RestorableKeys(target.Snapshot, live.Snapshot)
	if err != nil {
		return nil, err
	}
	p := &Preview{NotRestored: notRestored, scope: conflictScope{kind: history.KindSiteConfig, object: t.Object, base: target.Snapshot,
		touches: func(key string, prev, cur jsontext.Value) bool {
			keys, _, err := siteconfig.RestorableKeys(prev, cur)
			return err != nil || slices.ContainsFunc(keys, func(k siteconfig.RestoreKey) bool { return k.Key == key })
		}}}
	for _, k := range changed {
		if err := s.addSetting(ctx, p, changeset.KindSiteSettings, changeset.SettingTarget(changeset.SettingObjectSite, k.Key), k.Key, k.Value); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (sitePlanner) apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error) {
	return s.applyChangeset(ctx, p, req)
}

type themeSnap struct {
	Theme    string                    `json:"theme"`
	Settings map[string]jsontext.Value `json:"settings"`
}

func (themePlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, live, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	active, err := s.Theme.Active(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the active theme: %w", err)
	}
	if active == "" || active != t.Object {
		return &Preview{Blocked: BlockedThemeInactive}, nil
	}
	var was, now themeSnap
	if err := unmarshal(target.Snapshot, &was); err != nil {
		return nil, fmt.Errorf("failed to decode the theme settings: %w", err)
	}
	if err := unmarshal(live.Snapshot, &now); err != nil {
		return nil, fmt.Errorf("failed to decode the live theme settings: %w", err)
	}
	whole, err := jsonx.Marshal(was.Settings)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the theme settings: %w", err)
	}
	if problems, err := s.Theme.Validate(ctx, t.Object, whole); err != nil {
		return nil, fmt.Errorf("failed to validate the theme settings: %w", err)
	} else if len(problems) > 0 {
		return &Preview{Blocked: BlockedInvalid, Invalid: problems}, nil
	}
	p := &Preview{scope: conflictScope{kind: history.KindThemeSettings, object: t.Object, base: target.Snapshot,
		touches: func(key string, prev, cur jsontext.Value) bool {
			var a, b themeSnap
			_ = unmarshal(prev, &a)
			_ = unmarshal(cur, &b)
			return !sameValue(a.Settings[key], b.Settings[key])
		}}}
	keys := map[string]bool{}
	for k := range was.Settings {
		keys[k] = true
	}
	for k := range now.Settings {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if sameValue(was.Settings[k], now.Settings[k]) {
			continue
		}
		if err := s.addSetting(ctx, p, changeset.KindThemeSettings, changeset.SettingTarget(t.Object, k), k, was.Settings[k]); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (themePlanner) apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error) {
	return s.applyChangeset(ctx, p, req)
}

// sameValue compares two stored values the way a setting token does.
func sameValue(a, b jsontext.Value) bool {
	return changeset.SettingToken(a) == changeset.SettingToken(b)
}

// addSetting appends the item of one settings key: an upsert of value, or a delete when the key
// was absent at the instant (value nil).
func (s *Service) addSetting(ctx context.Context, p *Preview, kind changeset.Kind, target, key string, value jsontext.Value) error {
	token, err := s.Engine.LiveToken(ctx, kind, target)
	if err != nil {
		return fmt.Errorf("failed to read the live setting %s: %w", key, err)
	}
	op := changeset.OpUpsert
	if len(value) == 0 {
		op = changeset.OpDelete
	}
	payload, err := jsonx.Marshal(changeset.SettingPayload{Value: value})
	if err != nil {
		return fmt.Errorf("failed to encode the setting %s: %w", key, err)
	}
	p.Items = append(p.Items, Item{Key: key, Label: key, Restored: value, Token: token,
		CS: &changeset.BranchItem{Kind: kind, Op: op, TargetID: target, Payload: payload}})
	return nil
}
