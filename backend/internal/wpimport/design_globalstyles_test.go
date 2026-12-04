package wpimport

import (
	"os"
	"strings"
	"testing"
)

func readDesignFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/design/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProfileFromGlobalStylesBlockTheme(t *testing.T) {
	theme := readDesignFixture(t, "block-theme/global-styles.json")
	user := readDesignFixture(t, "block-theme/user-styles.json")
	p, notes, err := ProfileFromGlobalStyles(theme, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %v", notes)
	}
	c := p.Colors
	if c.Primary != "#1e6fd9" || c.Accent != "#f59e0b" || c.Text != "#1f2937" || c.Background != "#ffffff" {
		t.Errorf("colours = %+v (the user layer must win for the background)", c)
	}
	if p.HeadingFont.Family != "Merriweather" || p.BodyFont.Family != "Inter" {
		t.Errorf("fonts heading %+v body %+v", p.HeadingFont, p.BodyFont)
	}
	if p.ContainerPx != 1200 || p.ButtonRadiusPx != 6 || !p.ButtonRadiusSet || p.Dark {
		t.Errorf("container %d radius %d/%v dark %v", p.ContainerPx, p.ButtonRadiusPx, p.ButtonRadiusSet, p.Dark)
	}

	// Without the user layer the theme's own background shows.
	p, _, err = ProfileFromGlobalStyles(theme, nil)
	if err != nil || p.Colors.Background != "#f9fafb" {
		t.Errorf("theme only: %+v, %v", p.Colors, err)
	}
}

func TestProfileFromGlobalStylesFlatPalette(t *testing.T) {
	theme := []byte(`{"settings":{"color":{"palette":[{"slug":"brand","color":"rgb(10, 20, 30)"}]},
		"typography":{"fontFamilies":[{"slug":"body","fontFamily":"'Open Sans', sans-serif","fontFace":[{"src":["a.woff2"]}]}]},
		"layout":{"contentSize":"40rem"}},
		"styles":{"color":{"background":"#101010","text":"var:preset|color|brand"},
		"typography":{"fontFamily":"var(--wp--preset--font-family--body)"},
		"elements":{"button":{"color":{"background":"var(--wp--preset--color--missing)"}}}}}`)
	p, notes, err := ProfileFromGlobalStyles(theme, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Colors.Text != "#0a141e" || p.BodyFont.Family != "Open Sans" || p.BodyFont.Provider != "self" {
		t.Errorf("profile %+v", p)
	}
	if !p.Dark || p.ContainerPx != 640 {
		t.Errorf("dark %v container %d", p.Dark, p.ContainerPx)
	}
	if p.Colors.Primary != "" {
		t.Errorf("an unknown palette slug must be dropped, got %q", p.Colors.Primary)
	}
	_ = notes
}

func TestProfileFromGlobalStylesUnknownRefNotes(t *testing.T) {
	theme := []byte(`{"styles":{"color":{"text":"not-a-colour"},"typography":{"fontFamily":"var(--wp--preset--font-family--gone)"}}}`)
	_, notes, err := ProfileFromGlobalStyles(theme, nil)
	if err != nil || len(notes) != 2 {
		t.Errorf("notes %v err %v", notes, err)
	}
}

func TestProfileFromGlobalStylesBadInput(t *testing.T) {
	if _, _, err := ProfileFromGlobalStyles([]byte(`{"settings":`), nil); err == nil {
		t.Error("malformed JSON must be an error")
	}
	huge := []byte(`{"x":"` + strings.Repeat("a", 2<<20) + `"}`)
	if _, _, err := ProfileFromGlobalStyles(huge, nil); err == nil {
		t.Error("a 2 MB body must be refused")
	}
	// A broken user layer never costs the theme values.
	p, notes, err := ProfileFromGlobalStyles([]byte(`{"styles":{"color":{"text":"#222222"}}}`), []byte(`nope`))
	if err != nil || p.Colors.Text != "#222222" || len(notes) != 1 {
		t.Errorf("broken user layer: %+v %v %v", p.Colors, notes, err)
	}
}
