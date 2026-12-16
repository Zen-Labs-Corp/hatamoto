package packages

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestKitThemeSettingsRules(t *testing.T) {
	const th = `,"requires":["kit.theme-settings"],"themes":[{"name":"thm-a","range":"^1"}]`
	cases := []struct {
		name, json, errHas string
		ok                 bool
	}{
		{"ok", kitWith(th + `,"theme_settings":{"thm-a":{"members_links":true}}`), "", true},
		{"empty outer is a no-op", kitWith(`,"theme_settings":{}`), "", true},
		{"feature missing", kitWith(`,"themes":[{"name":"thm-a","range":"^1"}],"theme_settings":{"thm-a":{"x":true}}`), "kit.theme-settings", false},
		{"unknown theme", kitWith(th + `,"theme_settings":{"thm-b":{"x":true}}`), `"thm-b" is not a theme of this kit`, false},
		{"no settings", kitWith(th + `,"theme_settings":{"thm-a":{}}`), "no settings", false},
		{"null value", kitWith(th + `,"theme_settings":{"thm-a":{"x":null}}`), "theme_settings.thm-a.x", false},
		{"empty key", kitWith(th + `,"theme_settings":{"thm-a":{"":true}}`), "empty", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k, err := parseKit([]byte(c.json))
			if c.ok {
				if err != nil {
					t.Fatalf("parseKit: %v", err)
				}
				if c.name == "ok" {
					if got := string(k.ThemeSettings["thm-a"]["members_links"]); got != "true" {
						t.Fatalf("members_links = %q, want true", got)
					}
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.errHas) {
				t.Fatalf("err = %v, want it to contain %q", err, c.errHas)
			}
		})
	}
}

func TestKitWithoutThemeSettingsUnchanged(t *testing.T) {
	for name, src := range map[string]string{"docs example": kitExampleJSON, "minimal": kitMinJSON} {
		t.Run(name, func(t *testing.T) {
			k, err := parseKit([]byte(src))
			if err != nil {
				t.Fatalf("parseKit: %v", err)
			}
			if k.ThemeSettings != nil {
				t.Fatalf("ThemeSettings = %v, want nil", k.ThemeSettings)
			}
			b, err := jsonx.Marshal(k)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "theme_settings") {
				t.Fatalf("round trip carries theme_settings: %s", b)
			}
		})
	}
}
