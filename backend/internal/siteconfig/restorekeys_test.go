package siteconfig

import (
	"encoding/json/jsontext"
	"slices"
	"testing"
)

func keysOf(ks []RestoreKey) []string {
	var out []string
	for _, k := range ks {
		out = append(out, k.Key)
	}
	return out
}

func TestRestorableKeys(t *testing.T) {
	t.Parallel()
	snap := jsontext.Value(`{"id":true,"company_name":"Old","tagline":null,"phone":"1","timezone":"UTC",
		"theme_extra":{"colors":{"accent":"#111"},"themeStrings":{"classic":{"en":{"read_more":"More"}}},"additional_css":"a{}"}}`)
	live := jsontext.Value(`{"id":true,"company_name":"New","tagline":"","phone":"2","timezone":"UTC",
		"theme_extra":{"colors":{"accent":"#222"},"themeStrings":{"classic":{"en":{"read_more":"More"},"fr":{"read_more":"Plus"}}},"additional_css":"b{}"}}`)

	changed, notRestored, err := RestorableKeys(snap, live)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"company_name", "theme_extra.colors.accent", "theme_extra.themeStrings.classic.fr.read_more"}
	if got := keysOf(changed); !slices.Equal(got, want) {
		t.Fatalf("changed = %v, want %v", got, want)
	}
	byKey := map[string]RestoreKey{}
	for _, k := range changed {
		byKey[k.Key] = k
	}
	if string(byKey["company_name"].Value) != `"Old"` {
		t.Errorf("company_name value %s", byKey["company_name"].Value)
	}
	if byKey["theme_extra.themeStrings.classic.fr.read_more"].Value != nil {
		t.Errorf("a key absent in the snapshot must restore as removal")
	}
	if wantNR := []string{"phone", "theme_extra"}; !slices.Equal(notRestored, wantNR) {
		t.Fatalf("notRestored = %v, want %v", notRestored, wantNR)
	}
}

func TestRestorableKeysEqualAndNonAllowlisted(t *testing.T) {
	t.Parallel()
	same := jsontext.Value(`{"company_name":"A","tagline":null,"theme_extra":{"colors":{"accent":"#111"}}}`)
	changed, notRestored, err := RestorableKeys(same, same)
	if err != nil || len(changed) != 0 || len(notRestored) != 0 {
		t.Fatalf("equal snapshots: %v %v %v", changed, notRestored, err)
	}
	// An empty and a null text column are the same state.
	changed, _, err = RestorableKeys(jsontext.Value(`{"tagline":null}`), jsontext.Value(`{"tagline":""}`))
	if err != nil || len(changed) != 0 {
		t.Fatalf("null vs empty: %v %v", changed, err)
	}
	// A non-allowlisted column only ends in notRestored, never in changed.
	changed, notRestored, err = RestorableKeys(jsontext.Value(`{"custom_domain":"a.example"}`), jsontext.Value(`{"custom_domain":"b.example"}`))
	if err != nil || len(changed) != 0 || !slices.Equal(notRestored, []string{"custom_domain"}) {
		t.Fatalf("custom_domain: %v %v %v", changed, notRestored, err)
	}
}
