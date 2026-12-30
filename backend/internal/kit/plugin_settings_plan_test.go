package kit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/packages"
)

const plugSchema = `,"settings_schema":{"type":"object","properties":{"greeting":{"type":"string"},"per_page":{"type":"integer","default":10},"token":{"type":"string","writeOnly":true}}}`

func withPluginSettings(vals map[string]string, force ...string) func(*packages.Kit) {
	return func(k *packages.Kit) {
		k.Requires = append(k.Requires, packages.KitPluginSettingsFeature)
		m := map[string]jsontext.Value{}
		for key, v := range vals {
			m[key] = jsontext.Value(v)
		}
		k.PluginSettings = map[string]map[string]jsontext.Value{"community-plug": m}
		for i := range k.Plugins {
			if k.Plugins[i].Name == "community-plug" {
				k.Plugins[i].ForceSettings = force
			}
		}
	}
}

func plugFake(t *testing.T) *fake {
	f := newFake(t).withRegistry(t)
	f.publish(packages.KindPlugin, "community-plug", "1.2.0", pluginZip(t, "community-plug", "1.2.0", plugSchema))
	return f
}

func TestPlanRefusesBadPluginSettings(t *testing.T) {
	cases := []struct {
		name   string
		fake   func(*testing.T) *fake
		vals   map[string]string
		errHas string
	}{
		{"unknown key", plugFake, map[string]string{"nope": "1"}, "plugin_settings.community-plug.nope"},
		{"wrong type", plugFake, map[string]string{"per_page": `"many"`}, "per_page"},
		{"secret", plugFake, map[string]string{"token": `"k"`}, "secret"},
		{"no schema", func(t *testing.T) *fake { return newFake(t).withRegistry(t) }, map[string]string{"greeting": `"Hi"`}, "declares no settings"},
		{"no store", func(t *testing.T) *fake { f := plugFake(t); f.noPluginSettings = true; return f }, map[string]string{"greeting": `"Hi"`}, "cannot store plugin settings"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.fake(t)
			pl, err := BuildPlan(context.Background(), f.deps(), kitPackage(t, withPluginSettings(c.vals)), Options{})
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

func TestPlanPluginSettingsNotes(t *testing.T) {
	f := plugFake(t)
	pl, err := BuildPlan(context.Background(), f.deps(), kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hi"`, "per_page": "20"}, "per_page")), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Refusals) > 0 {
		t.Fatalf("refusals = %v", pl.Refusals)
	}
	var step PackageStep
	for _, st := range pl.Plugins {
		if st.Name == "community-plug" {
			step = st
		}
	}
	if len(step.Settings) != 2 || !slices.Equal(step.Force, []string{"per_page"}) {
		t.Fatalf("step = %+v", step)
	}
	joined := strings.Join(pl.Messages, "\n")
	for _, want := range []string{"Plugin community-plug: the kit sets greeting, per_page; a value changed on the site is kept.", "Plugin community-plug: the kit replaces the site's value of per_page (force_settings)."} {
		if !strings.Contains(joined, want) {
			t.Errorf("messages lack %q: %v", want, pl.Messages)
		}
	}
}

func TestPlanAllowsRequiredSecretOnPluginSettings(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.publish(packages.KindPlugin, "community-plug", "1.2.0", pluginZip(t, "community-plug", "1.2.0",
		`,"settings_schema":{"type":"object","required":["api_key"],"properties":{"greeting":{"type":"string"},"api_key":{"type":"string","writeOnly":true}}}`))
	pl, err := BuildPlan(context.Background(), f.deps(), kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hi"`})), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Refusals) > 0 {
		t.Fatalf("refusals = %v", pl.Refusals)
	}
}
