//go:build integration

package changeset

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestBranchLiveSettingReadsKey(t *testing.T) {
	theme := "t-" + uuid.NewString()[:8]
	f, _ := settingsFixture(t, theme)
	pool := f.db.Pool()
	if _, err := pool.Exec(f.ctx, `UPDATE hatamoto_site_config SET company_name = 'Example Co', tagline = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, '{"accent":"#abcdef"}'::jsonb)`, theme); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		kind   Kind
		target string
		want   string
	}{
		{KindSiteSettings, "site:company_name", `"Example Co"`},
		{KindSiteSettings, "site:theme_extra.colors.secondary", `"#222222"`},
		{KindSiteSettings, "site:tagline", `null`},
		{KindThemeSettings, theme + ":accent", `"#abcdef"`},
		{KindThemeSettings, theme + ":absent", `null`},
	}
	for _, c := range cases {
		// readTx is read-only: a row lock would fail here.
		got, err := f.eng.BranchLiveSetting(f.ctx, c.kind, c.target)
		if err != nil {
			t.Fatalf("%s %s: %v", c.kind, c.target, err)
		}
		if string(got) != c.want {
			t.Errorf("%s %s = %s, want %s", c.kind, c.target, got, c.want)
		}
	}
	if _, err := f.eng.BranchLiveSetting(f.ctx, KindEntity, "site:company_name"); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("entity kind error = %v, want ErrUnknownKind", err)
	}
}
