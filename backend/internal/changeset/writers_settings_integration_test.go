//go:build integration

package changeset

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/google/uuid"
)

// settingsHooks counts what the stub writers were asked to do.
type settingsHooks struct{ invalidated, reloaded int }

// settingsFixture registers both settings writers with stub functions and a known site row.
func settingsFixture(t *testing.T, theme string) (*fixture, *settingsHooks) {
	t.Helper()
	f := newFixture(t)
	f.ensureSiteRow()
	pool := f.db.Pool()
	var extra []byte
	if err := pool.QueryRow(f.ctx, `SELECT theme_extra FROM hatamoto_site_config`).Scan(&extra); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET theme_extra = $1`, extra)
		_, _ = pool.Exec(f.ctx, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, theme)
	})
	if _, err := pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET primary_color = '#111111', theme_extra = '{"colors":{"secondary":"#222222"},"keep":true}'`); err != nil {
		t.Fatal(err)
	}
	h := &settingsHooks{}
	f.eng.Writers[KindSiteSettings] = SiteSettingsWriter{Invalidate: func(context.Context) { h.invalidated++ }}
	f.eng.Writers[KindThemeSettings] = ThemeSettingsWriter{
		Active: func() string { return theme },
		Put: func(ctx context.Context, tx Tx, th string, v jsontext.Value) error {
			_, err := tx.Exec(ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)
				ON CONFLICT (theme) DO UPDATE SET settings = EXCLUDED.settings`, th, v)
			return err
		},
		Reload:     func(context.Context, string) { h.reloaded++ },
		Invalidate: func(context.Context) { h.invalidated++ },
	}
	return f, h
}

// stageSetting stages one settings item into cs, with the live token as base.
func (f *fixture) stageSetting(cs int64, kind Kind, target, value string) {
	f.t.Helper()
	it := Item{Kind: kind, Op: OpUpsert, TargetID: target, BaseToken: f.liveSettingToken(kind, target), Payload: raw(SettingPayload{Value: []byte(value)})}
	f.stage(cs, it)
}

// editCS opens an edit changeset.
func (f *fixture) editCS() int64 {
	f.t.Helper()
	cs, err := f.eng.BeginEdit(f.ctx, EditOptions{Requester: "settings-test"})
	if err != nil {
		f.t.Fatal(err)
	}
	return cs
}

func (f *fixture) siteText(q string) string {
	f.t.Helper()
	var s *string
	if err := f.db.Pool().QueryRow(f.ctx, q).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	if s == nil {
		return "<null>"
	}
	return *s
}

func TestSiteSettingsWriterAppliesOneKey(t *testing.T) {
	f, h := settingsFixture(t, "t-"+uuid.NewString()[:8])
	cs := f.editCS()
	f.stageSetting(cs, KindSiteSettings, "site:primary_color", `"#ff0000"`)
	f.stageSetting(cs, KindSiteSettings, "site:theme_extra.colors.accent", `"#00ff00"`)
	if res := f.publish(cs); res.Applied != 2 {
		t.Fatalf("applied = %d, want 2", res.Applied)
	}
	if got := f.siteText(`SELECT primary_color FROM hatamoto_site_config`); got != "#ff0000" {
		t.Errorf("primary_color = %s", got)
	}
	if got := f.siteText(`SELECT theme_extra #>> '{colors,accent}' FROM hatamoto_site_config`); got != "#00ff00" {
		t.Errorf("accent = %s", got)
	}
	if got := f.siteText(`SELECT theme_extra #>> '{colors,secondary}' FROM hatamoto_site_config`); got != "#222222" {
		t.Errorf("secondary = %s, want untouched", got)
	}
	if got := f.siteText(`SELECT theme_extra ->> 'keep' FROM hatamoto_site_config`); got != "true" {
		t.Errorf("keep = %s, want untouched", got)
	}
	if h.invalidated != 1 {
		t.Errorf("After ran %d times, want once", h.invalidated)
	}
}

func TestSiteSettingsWriterConflictOnMovedKey(t *testing.T) {
	f, h := settingsFixture(t, "t-"+uuid.NewString()[:8])
	cs := f.editCS()
	f.stageSetting(cs, KindSiteSettings, "site:primary_color", `"#ff0000"`)
	f.stageSetting(cs, KindSiteSettings, "site:tagline", `"New"`)
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_site_config SET primary_color = '#333333'`); err != nil {
		t.Fatal(err)
	}
	res := f.publish(cs)
	if res.Applied != 1 || res.Skipped != 1 || len(res.Conflicts) != 1 || res.Conflicts[0].Reason != reasonMoved {
		t.Fatalf("result = %+v, want one applied and one moved conflict", res)
	}
	if got := f.siteText(`SELECT primary_color FROM hatamoto_site_config`); got != "#333333" {
		t.Errorf("primary_color = %s, the moved key must not be written", got)
	}
	if got := f.siteText(`SELECT tagline FROM hatamoto_site_config`); got != "New" {
		t.Errorf("tagline = %s, the other key must apply", got)
	}
	if h.invalidated != 1 {
		t.Errorf("After ran %d times, want once", h.invalidated)
	}
}

func TestSettingsWriterRestore(t *testing.T) {
	theme := "t-" + uuid.NewString()[:8]
	f, _ := settingsFixture(t, theme)
	if _, err := f.db.Pool().Exec(f.ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, '{"a":"old","z":1}')`, theme); err != nil {
		t.Fatal(err)
	}
	cs := f.editCS()
	f.stageSetting(cs, KindSiteSettings, "site:primary_color", `"#ff0000"`)
	f.stageSetting(cs, KindSiteSettings, "site:theme_extra.colors.accent", `"#00ff00"`)
	f.stageSetting(cs, KindThemeSettings, SettingTarget(theme, "a"), `"new"`)
	f.stageSetting(cs, KindThemeSettings, SettingTarget(theme, "b"), `"added"`)
	f.publish(cs)
	if got := f.siteText(`SELECT settings ->> 'b' FROM hatamoto_theme_settings WHERE theme = '` + theme + `'`); got != "added" {
		t.Fatalf("theme key b = %s", got)
	}
	if res, err := f.eng.Revert(f.ctx, cs); err != nil || res.Applied != 4 {
		t.Fatalf("revert: %+v %v", res, err)
	}
	if got := f.siteText(`SELECT primary_color FROM hatamoto_site_config`); got != "#111111" {
		t.Errorf("primary_color = %s, want restored", got)
	}
	if got := f.siteText(`SELECT theme_extra #>> '{colors,accent}' FROM hatamoto_site_config`); got != "<null>" {
		t.Errorf("accent = %s, want removed", got)
	}
	if got := f.siteText(`SELECT settings ->> 'a' FROM hatamoto_theme_settings WHERE theme = '` + theme + `'`); got != "old" {
		t.Errorf("theme key a = %s, want restored", got)
	}
	if got := f.siteText(`SELECT settings ->> 'b' FROM hatamoto_theme_settings WHERE theme = '` + theme + `'`); got != "<null>" {
		t.Errorf("theme key b = %s, want removed", got)
	}
	if got := f.siteText(`SELECT settings ->> 'z' FROM hatamoto_theme_settings WHERE theme = '` + theme + `'`); got != "1" {
		t.Errorf("theme key z = %s, want untouched", got)
	}
}

func TestThemeSettingsWriterRefusesInactiveTheme(t *testing.T) {
	theme := "t-" + uuid.NewString()[:8]
	f, h := settingsFixture(t, theme)
	other := "o-" + uuid.NewString()[:8]
	t.Cleanup(func() { _, _ = f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, other) })
	cs := f.editCS()
	f.stageSetting(cs, KindThemeSettings, SettingTarget(other, "a"), `"x"`)
	res := f.publish(cs)
	if res.Applied != 0 || len(res.Conflicts) != 1 || res.Conflicts[0].Reason != reasonThemeChanged {
		t.Fatalf("result = %+v, want a theme-changed conflict", res)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_theme_settings WHERE theme = $1`, other); n != 0 {
		t.Fatal("the inactive theme's settings were written")
	}
	if h.reloaded != 0 || h.invalidated != 0 {
		t.Errorf("hooks ran: %+v", h)
	}
}
