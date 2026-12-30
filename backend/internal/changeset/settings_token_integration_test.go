//go:build integration

package changeset

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// liveSettingToken reads the live token of target in its own transaction.
func (f *fixture) liveSettingToken(kind Kind, target string) string {
	f.t.Helper()
	var tok string
	err := f.db.WithTx(f.ctx, func(tx pgx.Tx) error {
		var err error
		tok, err = liveToken(f.ctx, tx, kind, target)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return tok
}

// ensureSiteRow makes sure the singleton row exists and restores the touched columns after the test.
func (f *fixture) ensureSiteRow() {
	f.t.Helper()
	pool := f.db.Pool()
	if _, err := pool.Exec(f.ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('Example') ON CONFLICT DO NOTHING`); err != nil {
		f.t.Fatal(err)
	}
	var tag, color *string
	if err := pool.QueryRow(f.ctx, `SELECT tagline, primary_color FROM hatamoto_site_config`).Scan(&tag, &color); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		_, _ = pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET tagline = $1, primary_color = $2`, tag, color)
	})
}

func TestThemeSettingsKeyBaseToken(t *testing.T) {
	f := newFixture(t)
	theme := "t-" + uuid.NewString()[:8]
	pool := f.db.Pool()
	t.Cleanup(func() { _, _ = pool.Exec(f.ctx, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, theme) })
	a, b := SettingTarget(theme, "a"), SettingTarget(theme, "b")

	if got := f.liveSettingToken(KindThemeSettings, a); got != SettingToken(nil) {
		t.Fatalf("absent row token = %s, want the null token", got)
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, '{"a":1,"b":2}')`, theme); err != nil {
		t.Fatal(err)
	}
	ta, tb := f.liveSettingToken(KindThemeSettings, a), f.liveSettingToken(KindThemeSettings, b)
	if ta == tb || ta != SettingToken([]byte(`1`)) {
		t.Fatalf("tokens a=%s b=%s", ta, tb)
	}
	if _, err := pool.Exec(f.ctx, `UPDATE hatamoto_theme_settings SET settings = '{"a":5,"b":2}' WHERE theme = $1`, theme); err != nil {
		t.Fatal(err)
	}
	if f.liveSettingToken(KindThemeSettings, a) == ta || f.liveSettingToken(KindThemeSettings, b) != tb {
		t.Fatal("changing key a must change only a's token")
	}
	if got := f.liveSettingToken(KindThemeSettings, SettingTarget(theme, "missing")); got != SettingToken(nil) {
		t.Fatalf("absent key token = %s", got)
	}
}

func TestSiteSettingsKeyBaseToken(t *testing.T) {
	f := newFixture(t)
	f.ensureSiteRow()
	pool := f.db.Pool()
	if _, err := pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET tagline = 'one', primary_color = '#111111'`); err != nil {
		t.Fatal(err)
	}
	tag, col := SettingTarget(SettingObjectSite, "tagline"), SettingTarget(SettingObjectSite, "primary_color")
	tt, tc := f.liveSettingToken(KindSiteSettings, tag), f.liveSettingToken(KindSiteSettings, col)
	if tt == tc || tt != SettingToken([]byte(`"one"`)) {
		t.Fatalf("tokens tagline=%s color=%s", tt, tc)
	}
	if _, err := pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET tagline = 'two'`); err != nil {
		t.Fatal(err)
	}
	if f.liveSettingToken(KindSiteSettings, tag) == tt || f.liveSettingToken(KindSiteSettings, col) != tc {
		t.Fatal("changing the tagline must change only its token")
	}
}

func TestSettingsKindsRefusedOutsideEdit(t *testing.T) {
	f := newFixture(t)
	f.eng.Writers[KindSiteSettings] = EntityWriter{Svc: f.ent} // any writer: only registration matters here
	cs := f.begin("some-plugin")
	err := f.eng.Stage(f.ctx, cs, Item{Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:tagline", Payload: []byte(`{"value":"x"}`)})
	if !errors.Is(err, ErrUnsupportedOp) {
		t.Fatalf("err = %v, want ErrUnsupportedOp", err)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1`, cs); n != 0 {
		t.Fatalf("%d items staged", n)
	}
}
