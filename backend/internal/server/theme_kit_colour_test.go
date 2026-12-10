package server

import (
	"encoding/json/jsontext"
	"testing"

	"hatamoto.dev/core/internal/siteconfig"
)

// A fresh site that never chose a colour has an empty primary_color and an empty
// theme_extra: no inline accent token is emitted, so the kit theme's own CSS wins.
func TestKitColourEmptyPrimaryEmitsNoToken(t *testing.T) {
	t.Parallel()
	if tok := themeTokens(effectiveTheme(&siteconfig.Config{})); tok.Primary != "" {
		t.Errorf("empty primary_color emitted an inline accent: %q", tok.Primary)
	}
	// A stored colour over a saved theme blob still wins, which is why the setup wizard must not
	// store the picker default.
	stored := &siteconfig.Config{PrimaryColor: "#c23b22", ThemeExtra: jsontext.Value(`{}`)}
	if tok := themeTokens(effectiveTheme(stored)); tok.Primary != "#c23b22" {
		t.Errorf("a stored colour must pass through: %q", tok.Primary)
	}
}
