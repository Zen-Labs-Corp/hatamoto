package packages

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestKitPluginSettingsRules(t *testing.T) {
	const pl = `,"requires":["kit.plugin-settings"],"plugins":[{"name":"plug-a","range":"^1"}]`
	const plForce = `,"requires":["kit.plugin-settings"],"plugins":[{"name":"plug-a","range":"^1","force_settings":["x"]}]`
	const th = `,"requires":["kit.plugin-settings","kit.theme-settings"],"themes":[{"name":"thm-a","range":"^1","force_settings":["m"]}]`
	cases := []struct {
		name, json, errHas string
		ok                 bool
	}{
		{"ok", kitWith(pl + `,"plugin_settings":{"plug-a":{"x":"Hello"}}`), "", true},
		{"empty outer is a no-op", kitWith(`,"plugin_settings":{}`), "", true},
		{"feature missing", kitWith(`,"plugins":[{"name":"plug-a","range":"^1"}],"plugin_settings":{"plug-a":{"x":1}}`), "kit.plugin-settings", false},
		{"unknown plugin", kitWith(pl + `,"plugin_settings":{"plug-b":{"x":1}}`), `"plug-b" is not a plugin of this kit`, false},
		{"no settings", kitWith(pl + `,"plugin_settings":{"plug-a":{}}`), "no settings", false},
		{"null value", kitWith(pl + `,"plugin_settings":{"plug-a":{"x":null}}`), "plugin_settings.plug-a.x", false},
		{"empty key", kitWith(pl + `,"plugin_settings":{"plug-a":{"":1}}`), "empty", false},
		{"force ok", kitWith(plForce + `,"plugin_settings":{"plug-a":{"x":1}}`), "", true},
		{"force key not set", kitWith(plForce + `,"plugin_settings":{"plug-a":{"y":1}}`), `"x" is not in plugin_settings.plug-a`, false},
		{"force without settings", kitWith(plForce), `"x" is not in plugin_settings.plug-a`, false},
		{"force without feature", kitWith(`,"plugins":[{"name":"plug-a","range":"^1","force_settings":["x"]}]`), "kit.plugin-settings", false},
		{"force duplicate", kitWith(`,"requires":["kit.plugin-settings"],"plugins":[{"name":"plug-a","range":"^1","force_settings":["x","x"]}],"plugin_settings":{"plug-a":{"x":1}}`), "listed twice", false},
		{"theme force ok", kitWith(th + `,"theme_settings":{"thm-a":{"m":true}}`), "", true},
		{"theme force key not set", kitWith(th + `,"theme_settings":{"thm-a":{"n":true}}`), `"m" is not in theme_settings.thm-a`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k, err := parseKit([]byte(c.json))
			if c.ok {
				if err != nil {
					t.Fatalf("parseKit: %v", err)
				}
				if c.name == "ok" {
					if got := string(k.PluginSettings["plug-a"]["x"]); got != `"Hello"` {
						t.Fatalf("x = %q", got)
					}
				}
				if c.name == "force ok" && (len(k.Plugins[0].ForceSettings) != 1 || k.Plugins[0].ForceSettings[0] != "x") {
					t.Fatalf("force_settings = %v", k.Plugins[0].ForceSettings)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.errHas) {
				t.Fatalf("err = %v, want it to contain %q", err, c.errHas)
			}
		})
	}
}

func TestKitWithoutPluginSettingsUnchanged(t *testing.T) {
	for name, src := range map[string]string{"docs example": kitExampleJSON, "minimal": kitMinJSON} {
		t.Run(name, func(t *testing.T) {
			k, err := parseKit([]byte(src))
			if err != nil {
				t.Fatalf("parseKit: %v", err)
			}
			out, err := jsonx.Marshal(k)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"plugin_settings", "force_settings"} {
				if strings.Contains(string(out), key) {
					t.Fatalf("%s in %s", key, out)
				}
			}
		})
	}
}
