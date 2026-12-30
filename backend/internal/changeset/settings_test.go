package changeset

import (
	"errors"
	"testing"
)

func TestParseSettingTarget(t *testing.T) {
	t.Parallel()
	good := map[string][2]string{
		"site:company_name":                       {"site", "company_name"},
		"site:theme_extra.colors.accent":          {"site", "theme_extra.colors.accent"},
		"classic:hero-title":                      {"classic", "hero-title"},
		"site:theme_extra.themeStrings.a.pt-BR.k": {"site", "theme_extra.themeStrings.a.pt-BR.k"},
	}
	for id, want := range good {
		o, p, err := ParseSettingTarget(id)
		if err != nil || o != want[0] || p != want[1] {
			t.Errorf("%q = %q, %q, %v", id, o, p, err)
		}
		if SettingTarget(o, p) != id {
			t.Errorf("SettingTarget round trip of %q failed", id)
		}
	}
	for _, id := range []string{"", "site", ":x", "site:", "site:a..b", "site:a.", "a b:x", "site:a:b", "site:a/b"} {
		if _, _, err := ParseSettingTarget(id); !errors.Is(err, ErrInvalidItem) {
			t.Errorf("%q err = %v, want ErrInvalidItem", id, err)
		}
	}
}

func TestSettingTokenCanonical(t *testing.T) {
	t.Parallel()
	a := SettingToken([]byte(`{"b":1,"a":2}`))
	if a != SettingToken([]byte(`{"a":2,"b":1}`)) {
		t.Error("key order changes the token")
	}
	if SettingToken([]byte(`1`)) != SettingToken([]byte(`1.0`)) {
		t.Error("1 and 1.0 differ")
	}
	if SettingToken(nil) != SettingToken([]byte(`null`)) {
		t.Error("nil and null differ")
	}
	if a == SettingToken([]byte(`{"a":2,"b":2}`)) || SettingToken([]byte(`"x"`)) == SettingToken([]byte(`"y"`)) {
		t.Error("different values share a token")
	}
}

func TestCheckSettingItem(t *testing.T) {
	t.Parallel()
	val := []byte(`{"value":"x"}`)
	ok := Item{Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:tagline", Payload: val}
	if err := checkSettingItem(ok); err != nil {
		t.Fatalf("valid item: %v", err)
	}
	if err := checkSettingItem(Item{Kind: KindThemeSettings, Op: OpUpsert, TargetID: "classic:hero", Payload: val}); err != nil {
		t.Fatalf("valid theme item: %v", err)
	}
	bad := map[string]Item{
		"language":       {Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:language", Payload: val},
		"additional css": {Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:theme_extra.additional_css", Payload: val},
		"wrong object":   {Kind: KindSiteSettings, Op: OpUpsert, TargetID: "classic:tagline", Payload: val},
		"no target":      {Kind: KindSiteSettings, Op: OpDelete},
		"source key":     {Kind: KindSiteSettings, Op: OpUpsert, SourceKey: "k", TargetID: "site:tagline", Payload: val},
		"nested theme":   {Kind: KindThemeSettings, Op: OpUpsert, TargetID: "classic:a.b", Payload: val},
		"no value":       {Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:tagline", Payload: []byte(`{}`)},
		"blob keys":      {Kind: KindSiteSettings, Op: OpUpsert, TargetID: "site:tagline", Payload: val, BlobKeys: []string{"a"}},
		"malformed":      {Kind: KindThemeSettings, Op: OpUpsert, TargetID: "classic", Payload: val},
	}
	for name, it := range bad {
		if err := checkSettingItem(it); !errors.Is(err, ErrInvalidItem) {
			t.Errorf("%s: err = %v, want ErrInvalidItem", name, err)
		}
	}
}
