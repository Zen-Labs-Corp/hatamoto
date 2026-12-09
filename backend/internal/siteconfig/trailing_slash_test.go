package siteconfig

import (
	"testing"

	"hatamoto.dev/core/internal/builder"
)

func TestParseTrailingSlash(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"nil", "", false},
		{"empty object", `{}`, false},
		{"on", `{"trailingSlash":true}`, true},
		{"off", `{"trailingSlash":false}`, false},
		{"wrong type", `{"trailingSlash":"yes"}`, false},
		{"garbage", `{"trailingSlash":`, false},
	}
	for _, tt := range tests {
		if got := ParseTrailingSlash([]byte(tt.in)); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
	if (*Config)(nil).TrailingSlash() {
		t.Error("nil config must read as off")
	}
	if !(&Config{ThemeExtra: []byte(`{"trailingSlash":true}`)}).TrailingSlash() {
		t.Error("config with the key must read as on")
	}
}

func TestParseTrailingSlashSurvivesMergeTokens(t *testing.T) {
	t.Parallel()
	out, err := builder.MergeTokens([]byte(`{"trailingSlash":true}`), builder.Tokens{})
	if err != nil {
		t.Fatal(err)
	}
	if !ParseTrailingSlash(out) {
		t.Fatalf("setting lost after MergeTokens: %s", out)
	}
}
