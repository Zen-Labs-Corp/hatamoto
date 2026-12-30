package kit

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

func hashOf(t *testing.T, src string) string {
	t.Helper()
	var v any
	if err := jsonx.Unmarshal([]byte(src), &v, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	h, err := settingHash(v)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSettingHashStable(t *testing.T) {
	pairs := [][2]string{
		{`20`, `20.0`},
		{`{"a":1,"b":{"x":[1,2],"y":"<b>"}}`, `{"b":{"y":"<b>","x":[1,2]},"a":1}`},
	}
	for _, p := range pairs {
		if hashOf(t, p[0]) != hashOf(t, p[1]) {
			t.Errorf("%s and %s hash differently", p[0], p[1])
		}
	}
	if hashOf(t, `"a"`) == hashOf(t, `"b"`) {
		t.Error("different values share a hash")
	}
	if len(hashOf(t, `1`)) != 32 {
		t.Error("hash is not 16 bytes of hex")
	}
}

func TestDecideSetting(t *testing.T) {
	var db any = float64(20)
	cases := []struct {
		name    string
		stored  any
		present bool
		want    string
		last    string
		force   bool
		out     settingOutcome
	}{
		{"absent", nil, false, hashOf(t, `20`), "", false, outcomeWrite},
		{"equal", db, true, hashOf(t, `20`), "", false, outcomeUnchanged},
		{"equal object, other key order", map[string]any{"a": 1.0, "b": 2.0}, true, hashOf(t, `{"b":2,"a":1}`), "", false, outcomeUnchanged},
		{"owner edit, no record", db, true, hashOf(t, `30`), "", false, outcomeKept},
		{"site holds the kit's old value", db, true, hashOf(t, `30`), hashOf(t, `20`), false, outcomeWrite},
		{"owner edit after the kit wrote", db, true, hashOf(t, `30`), hashOf(t, `10`), false, outcomeKept},
		{"force", db, true, hashOf(t, `30`), "", true, outcomeWrite},
		{"force but equal", db, true, hashOf(t, `20`), "", true, outcomeUnchanged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := decideSetting(c.stored, c.present, c.want, c.last, c.force)
			if err != nil || got != c.out {
				t.Fatalf("decideSetting = %v, %v; want %v", got, err, c.out)
			}
		})
	}
}

func TestPriorSettings(t *testing.T) {
	for name, a := range map[string]*Applied{
		"nil": nil, "no summary": {}, "empty object": {Summary: []byte(`{}`)}, "invalid": {Summary: []byte(`{`)},
	} {
		if got := priorSettings(a); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
	got := priorSettings(&Applied{Summary: []byte(`{"created":{},"settings":{"plugin:x":{"a":"h"}}}`)})
	if got["plugin:x"]["a"] != "h" {
		t.Fatalf("got %v", got)
	}
}

func TestAppliedSettingsEqual(t *testing.T) {
	if !(appliedSettings(nil)).equal(appliedSettings{"plugin:x": {}}) {
		t.Error("nil and empty differ")
	}
	a := appliedSettings{"plugin:x": {"a": "h"}}
	if !a.equal(appliedSettings{"plugin:x": {"a": "h"}}) || a.equal(appliedSettings{"plugin:x": {"a": "g"}}) || a.equal(nil) {
		t.Error("equal is wrong")
	}
	if k := settingsKey(packages.KindPlugin, "x"); !strings.HasSuffix(k, ":x") {
		t.Errorf("key %q", k)
	}
}

func TestDecodeSettingsKeepsLargeIntegers(t *testing.T) {
	got, err := decodeSettings([]byte(`{"account_id":12345678901234567,"greeting":"Hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	got["greeting"] = "Hello"
	out, err := jsonx.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"account_id":12345678901234567,"greeting":"Hello"}`; string(out) != want {
		t.Fatalf("got %s, want %s", out, want)
	}
}
