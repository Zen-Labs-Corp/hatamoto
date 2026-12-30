package kit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

const lookSchema = `,"settings_schema":{"type":"object","properties":{"members_links":{"type":"boolean","default":false},"archive_url":{"type":"string","default":"/blog"},"api_key":{"type":"string","writeOnly":true}}}`

func withSettings(vals map[string]string) func(*packages.Kit) {
	return func(k *packages.Kit) {
		k.Requires = append(k.Requires, packages.KitThemeSettingsFeature)
		m := map[string]jsontext.Value{}
		for key, v := range vals {
			m[key] = jsontext.Value(v)
		}
		k.ThemeSettings = map[string]map[string]jsontext.Value{"community-look": m}
	}
}

func lookFake(t *testing.T) *fake {
	f := newFake(t).withRegistry(t)
	f.publish(packages.KindTheme, "community-look", "1.0.0", themeZip(t, "community-look", "1.0.0", lookSchema))
	return f
}

func hasMessage(res *Result, sub string) bool {
	return slices.ContainsFunc(res.Messages, func(m string) bool { return strings.Contains(m, sub) })
}

func TestApplySetsKitThemeSettings(t *testing.T) {
	f := lookFake(t)
	res, err := apply(t, f, kitPackage(t, withSettings(map[string]string{"members_links": "true"})), Accepts{ActivateTheme: true}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := f.themeSettings["community-look"]["members_links"].(bool); !ok || !v {
		t.Fatalf("stored = %#v", f.themeSettings)
	}
	if !hasMessage(res, "Theme settings applied: community-look (1 value).") {
		t.Fatalf("messages = %v", res.Messages)
	}
	save, act := slices.Index(f.writes, "save theme settings community-look"), slices.Index(f.writes, "activate community-look")
	if save < 0 || act < 0 || save < act {
		t.Fatalf("save at %d, activation at %d: %v", save, act, f.writes)
	}
}

func TestApplyKeepsOwnerThemeSettings(t *testing.T) {
	kit := kitPackage(t, withSettings(map[string]string{"members_links": "true", "archive_url": `"/news"`}))

	f := lookFake(t)
	f.themeSettings["community-look"] = map[string]any{"members_links": false, "archive_url": "/x"}
	if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	got := f.themeSettings["community-look"]
	if got["members_links"] != false || got["archive_url"] != "/x" || f.wrote("save theme settings community-look") != 0 {
		t.Fatalf("stored = %#v, writes = %v", got, f.writes)
	}

	f = lookFake(t)
	f.themeSettings["community-look"] = map[string]any{"archive_url": "/x"}
	if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	got = f.themeSettings["community-look"]
	if got["members_links"] != true || got["archive_url"] != "/x" {
		t.Fatalf("stored = %#v", got)
	}
}

func TestApplyThemeSettingsTwiceWritesOnce(t *testing.T) {
	f := lookFake(t)
	kit := kitPackage(t, withSettings(map[string]string{"members_links": "true"}))
	for range 2 {
		if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.wrote("save theme settings community-look"); n != 1 {
		t.Fatalf("saves = %d: %v", n, f.writes)
	}
}

func TestPlanRefusesBadThemeSettings(t *testing.T) {
	cases := []struct {
		name   string
		fake   func(*testing.T) *fake
		vals   map[string]string
		errHas string
	}{
		{"unknown key", lookFake, map[string]string{"nope": "true"}, "theme_settings.community-look.nope"},
		{"wrong type", lookFake, map[string]string{"members_links": `"yes"`}, "members_links"},
		{"secret", lookFake, map[string]string{"api_key": `"k"`}, "secret"},
		{"no schema", func(t *testing.T) *fake { return newFake(t).withRegistry(t) }, map[string]string{"members_links": "true"}, "declares no settings"},
		{"no store", func(t *testing.T) *fake { f := lookFake(t); f.noThemeSettings = true; return f }, map[string]string{"members_links": "true"}, "cannot store theme settings"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.fake(t)
			pl, err := BuildPlan(context.Background(), f.deps(), kitPackage(t, withSettings(c.vals)), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(pl.Refusals, func(r string) bool { return strings.Contains(r, c.errHas) }) {
				t.Fatalf("refusals = %v, want one containing %q", pl.Refusals, c.errHas)
			}
			_, err = Apply(context.Background(), f.deps(), pl, Accepts{}, ApplyOptions{Actor: "owner"})
			var re *RefusedError
			if !errors.As(err, &re) || len(f.writes) != 0 {
				t.Fatalf("err = %v, writes = %v", err, f.writes)
			}
		})
	}
}

func TestApplyThemeSettingsFieldErrorsAreAMessage(t *testing.T) {
	f := lookFake(t)
	f.themeSettingsFields = []pluginhost.FieldError{{Path: "/members_links", Message: "x"}}
	res, err := apply(t, f, kitPackage(t, withSettings(map[string]string{"members_links": "true"})), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMessage(res, "left off") || f.wrote("save theme settings community-look") != 0 {
		t.Fatalf("messages = %v, writes = %v", res.Messages, f.writes)
	}
}

func TestApplyWithoutThemeSettingsUnchanged(t *testing.T) {
	for name, f := range map[string]*fake{
		"store":    lookFake(t),
		"no store": func() *fake { f := newFake(t).withRegistry(t); f.noThemeSettings = true; return f }(),
	} {
		t.Run(name, func(t *testing.T) {
			res, err := apply(t, f, kitPackage(t, nil), Accepts{}, &enabler{})
			if err != nil {
				t.Fatal(err)
			}
			if hasMessage(res, "Theme settings") || hasMessage(res, "theme_settings") || f.wrote("save theme settings community-look") != 0 {
				t.Fatalf("messages = %v, writes = %v", res.Messages, f.writes)
			}
		})
	}
}

func TestApplyThemeSettingsSecondApplyIsUnchanged(t *testing.T) {
	f := lookFake(t)
	kit := kitPackage(t, withSettings(map[string]string{"members_links": "true"}))
	if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	records := f.wrote("record ")
	res, err := apply(t, f, kit, Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMessage(res, "Theme settings unchanged: community-look.") || f.wrote("record ") != records || res.Recorded {
		t.Fatalf("messages = %v, writes = %v", res.Messages, f.writes)
	}
}

func TestApplyThemeSettingsFollowOwnerEditRule(t *testing.T) {
	first := withSettings(map[string]string{"archive_url": `"/blog"`})
	second := func(force ...string) func(*packages.Kit) {
		return kitEdits(withSettings(map[string]string{"archive_url": `"/news"`}), version("1.0.1"), func(k *packages.Kit) {
			for i := range k.Themes {
				k.Themes[i].ForceSettings = force
			}
			k.Requires = append(k.Requires, packages.KitPluginSettingsFeature)
		})
	}
	run := func(t *testing.T, owner string, edit func(*packages.Kit)) (*fake, *Result) {
		f := lookFake(t)
		if _, err := apply(t, f, kitPackage(t, first), Accepts{}, &enabler{}); err != nil {
			t.Fatal(err)
		}
		if owner != "" {
			f.themeSettings["community-look"]["archive_url"] = owner
		}
		res, err := apply(t, f, kitPackage(t, edit), Accepts{}, &enabler{})
		if err != nil {
			t.Fatal(err)
		}
		return f, res
	}
	if f, _ := run(t, "", second()); f.themeSettings["community-look"]["archive_url"] != "/news" {
		t.Fatalf("untouched value not updated: %v", f.themeSettings)
	}
	if f, res := run(t, "/mine", second()); f.themeSettings["community-look"]["archive_url"] != "/mine" || !hasMessage(res, "kept the site's value of archive_url") {
		t.Fatalf("stored = %v, messages = %v", f.themeSettings, res.Messages)
	}
	if f, _ := run(t, "/mine", second("archive_url")); f.themeSettings["community-look"]["archive_url"] != "/news" {
		t.Fatalf("force did not replace: %v", f.themeSettings)
	}
}
