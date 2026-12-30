package kit

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

func kitEdits(fs ...func(*packages.Kit)) func(*packages.Kit) {
	return func(k *packages.Kit) {
		for _, f := range fs {
			f(k)
		}
	}
}

func version(v string) func(*packages.Kit) { return func(k *packages.Kit) { k.Version = v } }

func TestApplySetsKitPluginSettings(t *testing.T) {
	f := plugFake(t)
	res, err := apply(t, f, kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hello"`, "per_page": "20"})), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	got := f.pluginSettings["community-plug"]
	if got["greeting"] != "Hello" || string(got["per_page"].(jsontext.Value)) != "20" {
		t.Fatalf("stored = %#v", got)
	}
	if !hasMessage(res, "Plugin settings applied: community-plug (2 values).") {
		t.Fatalf("messages = %v", res.Messages)
	}
	inst, save := -1, -1
	for i, w := range f.writes {
		if strings.HasPrefix(w, "install plugin community-plug") {
			inst = i
		}
		if w == "save plugin settings community-plug" {
			save = i
		}
	}
	if save < 0 || (inst >= 0 && save < inst) {
		t.Fatalf("install at %d, save at %d: %v", inst, save, f.writes)
	}
}

func TestApplyPluginSettingsTwiceWritesNothing(t *testing.T) {
	f := plugFake(t)
	kit := kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hello"`}))
	if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	records := f.wrote("record ")
	res, err := apply(t, f, kit, Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if f.wrote("save plugin settings") != 1 || !hasMessage(res, "Plugin settings unchanged: community-plug.") {
		t.Fatalf("writes = %v, messages = %v", f.writes, res.Messages)
	}
	if f.wrote("record ") != records || res.Recorded {
		t.Fatalf("second apply recorded: %v", f.writes)
	}
}

func TestApplyPluginSettingsOwnerEdits(t *testing.T) {
	first := kitEdits(withPluginSettings(map[string]string{"greeting": `"Hello"`}))
	next := func(force ...string) func(*packages.Kit) {
		return kitEdits(withPluginSettings(map[string]string{"greeting": `"Welcome"`}, force...), version("1.0.1"))
	}
	run := func(t *testing.T, owner string, second func(*packages.Kit)) (*fake, *Result) {
		f := plugFake(t)
		if _, err := apply(t, f, kitPackage(t, first), Accepts{}, &enabler{}); err != nil {
			t.Fatal(err)
		}
		if owner != "" {
			f.pluginSettings["community-plug"]["greeting"] = owner
		}
		res, err := apply(t, f, kitPackage(t, second), Accepts{}, &enabler{})
		if err != nil {
			t.Fatal(err)
		}
		return f, res
	}

	t.Run("untouched value follows the new kit version", func(t *testing.T) {
		f, res := run(t, "", next())
		if f.pluginSettings["community-plug"]["greeting"] != "Welcome" || !hasMessage(res, "Plugin settings applied: community-plug (1 value).") {
			t.Fatalf("stored = %v, messages = %v", f.pluginSettings, res.Messages)
		}
	})
	t.Run("owner edit is kept", func(t *testing.T) {
		f, res := run(t, "Howdy", next())
		if f.pluginSettings["community-plug"]["greeting"] != "Howdy" || !hasMessage(res, "kept the site's value of greeting") || !hasMessage(res, "Plugin settings unchanged: community-plug.") {
			t.Fatalf("stored = %v, messages = %v", f.pluginSettings, res.Messages)
		}
	})
	t.Run("owner edit stays kept on the next apply", func(t *testing.T) {
		f, _ := run(t, "Howdy", next())
		res, err := apply(t, f, kitPackage(t, next()), Accepts{}, &enabler{})
		if err != nil {
			t.Fatal(err)
		}
		if f.pluginSettings["community-plug"]["greeting"] != "Howdy" || !hasMessage(res, "kept the site's value of greeting") {
			t.Fatalf("stored = %v, messages = %v", f.pluginSettings, res.Messages)
		}
	})
	t.Run("force replaces the owner edit", func(t *testing.T) {
		f, _ := run(t, "Howdy", next("greeting"))
		if f.pluginSettings["community-plug"]["greeting"] != "Welcome" {
			t.Fatalf("stored = %v", f.pluginSettings)
		}
	})
}

func TestApplyPluginSettingsUnreadableIsANote(t *testing.T) {
	f := plugFake(t)
	f.pluginUnreadable = true
	res, err := apply(t, f, kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hello"`})), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMessage(res, "cannot be read") || f.wrote("save plugin settings") != 0 {
		t.Fatalf("messages = %v, writes = %v", res.Messages, f.writes)
	}
}

func TestApplyPluginSettingsFieldErrorsKeepPriorRecord(t *testing.T) {
	f := plugFake(t)
	kit := kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hello"`}))
	if _, err := apply(t, f, kit, Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	before := priorSettings(ptr(f.applied["community"]))
	f.pluginSettingsFields = []pluginhost.FieldError{{Path: "/greeting", Message: "x"}}
	f.pluginSettings["community-plug"]["greeting"] = "Hello" // still what the kit wrote
	res, err := apply(t, f, kitPackage(t, kitEdits(withPluginSettings(map[string]string{"greeting": `"Welcome"`}), version("1.0.1"))), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMessage(res, "left off") {
		t.Fatalf("messages = %v", res.Messages)
	}
	after := priorSettings(ptr(f.applied["community"]))
	if !after.equal(before) {
		t.Fatalf("record changed: %v -> %v", before, after)
	}
}

func TestPluginSettingsRecordHoldsHashesNotValues(t *testing.T) {
	f := plugFake(t)
	if _, err := apply(t, f, kitPackage(t, withPluginSettings(map[string]string{"greeting": `"Hello"`})), Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	sum := string(f.applied["community"].Summary)
	if !strings.Contains(sum, `"plugin:community-plug"`) || strings.Contains(sum, "Hello") {
		t.Fatalf("summary = %s", sum)
	}
}

func ptr[T any](v T) *T { return &v }
