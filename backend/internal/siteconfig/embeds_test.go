package siteconfig

import (
	"slices"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestParseEmbedProviders(t *testing.T) {
	def := entity.DefaultEmbedProviders()
	for name, in := range map[string]string{"nil": "", "null": "null", "absent": `{"x":1}`} {
		if got := ParseEmbedProviders([]byte(in)); !slices.Equal(got, def) {
			t.Errorf("%s: want defaults, got %v", name, got)
		}
	}
	for name, in := range map[string]string{"bad list": `{"embedProviders":"no"}`, "bad settings": `{"embedProviders":`} {
		if got := ParseEmbedProviders([]byte(in)); got == nil || len(got) != 0 {
			t.Errorf("%s: unreadable must fail closed (empty), got %v", name, got)
		}
	}
	if got := ParseEmbedProviders([]byte(`{"embedProviders":[]}`)); got == nil || len(got) != 0 {
		t.Errorf("[] must stay empty, got %v", got)
	}
	want := []entity.EmbedProvider{{Name: "Charts", Link: "https://c.example/{id}", Player: "https://c.example/e/{id}", Enabled: false}}
	raw, err := MarshalEmbedProviders(want)
	if err != nil {
		t.Fatal(err)
	}
	if got := ParseEmbedProviders([]byte(`{"other":true,"embedProviders":` + string(raw) + `}`)); !slices.Equal(got, want) {
		t.Errorf("round trip = %v, want %v", got, want)
	}
}

func TestParseEmbedProvidersSavedListGainsNoDefaults(t *testing.T) {
	saved := entity.DefaultEmbedProviders()[:2]
	saved[1].Enabled = false
	raw, err := MarshalEmbedProviders(saved)
	if err != nil {
		t.Fatal(err)
	}
	got := ParseEmbedProviders([]byte(`{"embedProviders":` + string(raw) + `}`))
	if !slices.Equal(got, saved) {
		t.Fatalf("saved list changed: %v", got)
	}
	for _, p := range got {
		if p.Name == "Apple Music" || p.Name == "Bandcamp album" || p.Name == "Bandcamp track" {
			t.Errorf("saved list gained %s", p.Name)
		}
	}
}
