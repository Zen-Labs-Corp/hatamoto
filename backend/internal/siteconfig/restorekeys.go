package siteconfig

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"

	"hatamoto.dev/core/internal/jsonx"
)

// RestoreKey is one allowlisted site setting a restore would change.
type RestoreKey struct {
	Key   string         // a SettingPayload target path
	Value jsontext.Value // the snapshot value; nil when the key was absent then (remove it)
}

// ignoredSnapshotColumns never count as a difference a restore leaves behind.
var ignoredSnapshotColumns = map[string]bool{"id": true, "created_at": true, "updated_at": true}

// RestorableKeys compares two site_config snapshots. changed = allowlisted keys whose value differs
// (Value = the snapshot value); notRestored = the other top-level columns that differ, sorted.
func RestorableKeys(snapshot, live jsontext.Value) (changed []RestoreKey, notRestored []string, err error) {
	snap, err := decodeRow(snapshot)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode the recorded settings: %w", err)
	}
	cur, err := decodeRow(live)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode the live settings: %w", err)
	}
	snapExtra, err := extraOf(snap)
	if err != nil {
		return nil, nil, err
	}
	curExtra, err := extraOf(cur)
	if err != nil {
		return nil, nil, err
	}

	keys := map[string]bool{}
	for col := range branchColumns {
		keys[col] = true
	}
	for p := range branchExtraPaths {
		keys[p] = true
	}
	for _, m := range []map[string]any{snapExtra, curExtra} {
		for _, p := range themeStringPaths(m) {
			keys[p] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if !BranchKeyAllowed(key) {
			continue
		}
		var sv, lv any
		var sok, lok bool
		if _, isCol := branchColumns[key]; isCol {
			sv, sok = columnText(snap[key]), true
			lv, lok = columnText(cur[key]), true
		} else {
			segs := extraSegments(key)
			sv, sok = extraGet(snapExtra, segs)
			lv, lok = extraGet(curExtra, segs)
		}
		if sok == lok && reflect.DeepEqual(sv, lv) {
			continue
		}
		rk := RestoreKey{Key: key}
		if sok {
			if rk.Value, err = jsonx.Marshal(sv, jsonx.Output); err != nil {
				return nil, nil, fmt.Errorf("failed to encode %s: %w", key, err)
			}
		}
		changed = append(changed, rk)
	}

	for col := range snap {
		keys[col] = true
	}
	for col := range cur {
		keys[col] = true
	}
	for col := range keys {
		if _, isCol := branchColumns[col]; isCol || ignoredSnapshotColumns[col] || col == "theme_extra" || BranchKeyAllowed(col) {
			continue
		}
		if !reflect.DeepEqual(snap[col], cur[col]) {
			notRestored = append(notRestored, col)
		}
	}
	if themeExtraOutsideAllowlistDiffers(snapExtra, curExtra) {
		notRestored = append(notRestored, "theme_extra")
	}
	sort.Strings(notRestored)
	return changed, notRestored, nil
}

func decodeRow(raw jsontext.Value) (map[string]any, error) {
	m := map[string]any{}
	if len(raw) == 0 {
		return m, nil
	}
	if err := jsonx.Unmarshal(raw, &m, jsonx.StoredLoose); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// extraOf returns the theme_extra document of a decoded row.
func extraOf(row map[string]any) (map[string]any, error) {
	v, ok := row["theme_extra"]
	if !ok || v == nil {
		return map[string]any{}, nil
	}
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	raw, err := jsonx.Marshal(v, jsonx.Output)
	if err != nil {
		return nil, fmt.Errorf("failed to encode theme_extra: %w", err)
	}
	return parseExtra(raw)
}

// columnText reads a text column; null counts as empty, like SetKeyTx writes it.
func columnText(v any) string {
	s, _ := v.(string)
	return s
}

// themeStringPaths lists the theme_extra.themeStrings.<theme>.<tag>.<key> paths in extra.
func themeStringPaths(extra map[string]any) []string {
	var out []string
	strs, _ := extra["themeStrings"].(map[string]any)
	for theme, byTag := range strs {
		tags, _ := byTag.(map[string]any)
		for tag, byKey := range tags {
			keys, _ := byKey.(map[string]any)
			for k := range keys {
				out = append(out, "theme_extra.themeStrings."+theme+"."+tag+"."+k)
			}
		}
	}
	return out
}

// themeExtraOutsideAllowlistDiffers compares theme_extra with every allowlisted path removed.
func themeExtraOutsideAllowlistDiffers(a, b map[string]any) bool {
	strip := func(m map[string]any) map[string]any {
		c := cloneMap(m)
		paths := slices.Collect(maps.Keys(branchExtraPaths))
		paths = append(paths, themeStringPaths(c)...)
		for _, p := range paths {
			if BranchKeyAllowed(p) {
				extraSet(c, extraSegments(p), nil, true)
			}
		}
		return c
	}
	return !reflect.DeepEqual(strip(a), strip(b))
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			v = cloneMap(sub)
		}
		out[k] = v
	}
	return out
}
