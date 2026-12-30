//go:build integration

package changeset

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

// settingSave builds a branch save of a settings item.
func settingSave(kind Kind, target, value, token string) BranchSave {
	return BranchSave{
		Item:  Item{Kind: kind, Op: OpUpsert, TargetID: target, Payload: raw(SettingPayload{Value: []byte(value)})},
		Token: token, By: uuid.New(),
	}
}

func TestBranchSettingsPerKeyToken(t *testing.T) {
	f, _ := settingsFixture(t, "t-"+uuid.NewString()[:8])
	cs := f.branchCS()
	name, tag := "site:company_name", "site:tagline"
	a, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, name, `"Renamed"`, ""))
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, tag, `"A tagline"`, ""))
	if err != nil {
		t.Fatal(err)
	}
	if a.BaseToken == b.BaseToken || a.BaseToken != f.liveSettingToken(KindSiteSettings, name) || b.BaseToken != f.liveSettingToken(KindSiteSettings, tag) {
		t.Fatalf("base tokens a=%s b=%s are not the per-key live tokens", a.BaseToken, b.BaseToken)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, name, `"Again"`, "")); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("save with a stale token = %v, want ErrBranchStale", err)
	}
	c, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, name, `"Again"`, "1"))
	if err != nil || c.Rev != 2 || c.BaseToken != a.BaseToken {
		t.Fatalf("second save = %+v (%v), want rev 2 and the first base token", c, err)
	}
	if got := f.siteText(`SELECT company_name FROM hatamoto_site_config`); got == "Again" || got == "Renamed" {
		t.Fatalf("live company_name = %q, a branch save must not write it", got)
	}
}

func TestBranchSettingsResetDropsItem(t *testing.T) {
	f, _ := settingsFixture(t, "t-"+uuid.NewString()[:8])
	cs := f.branchCS()
	target := "site:tagline"
	if _, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, target, `"A tagline"`, "")); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.DropBranchItem(f.ctx, cs, KindSiteSettings, target, "9"); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("drop with a stale token = %v, want ErrBranchStale", err)
	}
	if n := f.count(`SELECT item_count FROM hatamoto_changesets WHERE id = $1`, cs); n != 1 {
		t.Fatalf("item_count after a refused drop = %d, want 1", n)
	}
	if err := f.eng.DropBranchItem(f.ctx, cs, KindSiteSettings, target, "1"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1`, cs); n != 0 {
		t.Fatalf("items after drop = %d, want 0", n)
	}
	if n := f.count(`SELECT item_count FROM hatamoto_changesets WHERE id = $1`, cs); n != 0 {
		t.Fatalf("item_count = %d, want 0", n)
	}
	if n := f.count(`SELECT payload_bytes FROM hatamoto_changesets WHERE id = $1`, cs); n != 0 {
		t.Fatalf("payload_bytes = %d, want 0", n)
	}
	if err := f.eng.DropBranchItem(f.ctx, cs, KindSiteSettings, target, "1"); err != nil {
		t.Fatalf("second drop = %v, want nil", err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_branches SET status = 'discarded' WHERE changeset_id = $1`, cs); err != nil {
		t.Fatal(err)
	}
	if err := f.eng.DropBranchItem(f.ctx, cs, KindSiteSettings, target, "1"); !errors.Is(err, ErrBranchClosed) {
		t.Fatalf("drop on a closed branch = %v, want ErrBranchClosed", err)
	}
}

func TestBranchThemeSettingsItem(t *testing.T) {
	theme := "t-" + uuid.NewString()[:8]
	f, _ := settingsFixture(t, theme)
	if _, err := f.db.Pool().Exec(f.ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, '{"accent":"teal"}')`, theme); err != nil {
		t.Fatal(err)
	}
	cs := f.branchCS()
	target := SettingTarget(theme, "accent")
	it, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindThemeSettings, target, `"rose"`, ""))
	if err != nil {
		t.Fatal(err)
	}
	if it.BaseToken != SettingToken([]byte(`"teal"`)) {
		t.Fatalf("base token = %s, want the live key's token", it.BaseToken)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1`, cs); n != 1 {
		t.Fatalf("items = %d, want 1", n)
	}
	if got := f.siteText(`SELECT settings ->> 'accent' FROM hatamoto_theme_settings WHERE theme = '` + theme + `'`); got != "teal" {
		t.Fatalf("live accent = %s, a branch save must not write it", got)
	}
}
