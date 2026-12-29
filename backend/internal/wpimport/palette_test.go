package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

// The head of a WordPress page: the presets, a theme (Astra) that points its
// presets at properties of its own, a dark-mode copy, and a class a plugin
// (WooCommerce) defines without a preset.
const palettePage = `<html><head><style id="global-styles-inline-css">
/* presets */
:root{--wp--preset--color--black: #000000;--wp--preset--color--base: #FFFFFF;--wp--preset--color--accent-2: #F6CFF4;
--wp--preset--color--accent-6: color-mix(in srgb, currentColor 20%, transparent);--wp--preset--color--ast-global-color-0: var(--ast-global-color-0);
--wp--preset--color--lost: var(--not-there);--wp--preset--color--loop: var(--loop-a);--loop-a: var(--loop-b);--loop-b: var(--loop-a);
--wp--preset--color--spare: var(--not-there, rgb(10, 20, 30));--wp--preset--color--bad: url(https://x.test/a.png);
--wp--preset--gradient--dusk: linear-gradient(135deg,var(--wp--preset--color--accent-2) 0%,rgb(1,2,3) 100%);}
.has-accent-2-color{color: var(--wp--preset--color--accent-2) !important;}
</style><style>:root{--ast-global-color-0:#046bd2;}
@media (prefers-color-scheme: dark){:root{--wp--preset--color--accent-2:#111111;--ast-global-color-0:#222222}}
.dark-mode :root, .night{--wp--preset--color--base:#000}
.has-very-dark-gray-background-color{background-color:#313131}.has-odd-color{background-color:#fff}</style></head><body></body></html>`

func TestPaletteFromPage(t *testing.T) {
	p := paletteFromPage(palettePage)
	want := map[string]string{"black": "#000000", "base": "#ffffff", "accent-2": "#f6cff4", "accent-6": "color-mix(in srgb, currentcolor 20%, transparent)",
		"ast-global-color-0": "#046bd2", "spare": "rgb(10, 20, 30)"}
	if !reflect.DeepEqual(p.Colors, want) {
		t.Errorf("colours\n got %v\nwant %v", p.Colors, want)
	}
	if g := p.Gradients["dusk"]; g != "linear-gradient(135deg,#f6cff4 0%,rgb(1,2,3) 100%)" {
		t.Errorf("gradient = %q", g)
	}
	if want := map[string]string{"has-accent-2-color": "#f6cff4", "has-very-dark-gray-background-color": "#313131"}; !reflect.DeepEqual(p.Classes, want) {
		t.Errorf("classes = %v", p.Classes)
	}
}

func TestPaletteUses(t *testing.T) {
	got := paletteUses(`<!-- wp:group {"backgroundColor":"accent-2"} --><div class="wp-block-group has-text-color has-base-color has-accent-2-background-color has-background has-link-color">
<mark class='has-inline-color has-contrast-color'>x</mark><p class="has-dusk-gradient-background has-black-border-color has-border-color has-text-align-center has-large-font-size">has-fake-color</p></div>`)
	want := []paletteUse{{"accent-2", paletteBackground}, {"base", paletteText}, {"black", paletteBorder}, {"contrast", paletteText}, {"dusk", paletteGradient}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPaletteLiteralRefusesAnythingElse(t *testing.T) {
	for _, v := range []string{"", "url(x)", "red;}body{display:none", "expression(1)", "var(--x)", "inherit", "rgb(1,2,3", "#12", "red } a", "image-set(x)", "linear-gradient(url(x))", "</style>", `"a"`} {
		if got, ok := paletteLiteral(v); ok {
			t.Errorf("%q accepted as %q", v, got)
		}
	}
}

// Without the old site's values only WordPress's own presets are known; the
// others are named, never guessed.
func TestPaletteNeverGuesses(t *testing.T) {
	var none *Palette
	if v, ok := none.value(paletteUse{"vivid-green-cyan", paletteBackground}); !ok || v != "#00d084" {
		t.Errorf("core preset = %q %v", v, ok)
	}
	body := `<p class="has-accent-5-color has-black-background-color">x</p>`
	if got := missingPalette(none, body); !reflect.DeepEqual(got, []string{"accent-5"}) {
		t.Errorf("missing = %v", got)
	}
}

func TestPaletteCSS(t *testing.T) {
	uses := paletteUses(`<div class="has-night-background-color has-pale-background-color has-ink-color has-pale-color has-dusk-gradient-background has-ink-border-color has-lost-color"></div>`)
	p := &Palette{Colors: map[string]string{"night": "#1a1a40", "pale": "#fdf6e3", "ink": "rgb(20, 20, 20)"}, Gradients: map[string]string{"dusk": "linear-gradient(#000,#fff)"}}
	css := paletteCSS(uses, p)
	for _, want := range []string{
		".has-night-background-color { background-color: #1a1a40 !important; }",
		".has-night-background-color:not(.has-text-color) { color: #ffffff; }",
		".has-pale-background-color:not(.has-text-color) { color: #141417; }",
		".has-ink-color { color: rgb(20, 20, 20) !important; }",
		`[data-theme="dark"] .has-ink-color:not(`,
		".has-dusk-gradient-background { background: linear-gradient(#000,#fff) !important; }",
		".has-ink-border-color { border-color: rgb(20, 20, 20) !important; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("lacks %s\n%s", want, css)
		}
	}
	for _, not := range []string{"lost", `[data-theme="dark"] .has-pale-color`} {
		if strings.Contains(css, not) {
			t.Errorf("has %s\n%s", not, css)
		}
	}
	if issue := render.ValidateCustomCSS(paletteBlock(css)); issue != nil {
		t.Error(issue)
	}
}

// Coloured words keep their colour class through the rich-text sanitiser.
func TestInlineColoursSurviveTheSanitiser(t *testing.T) {
	in := `<p>Some <mark style="background-color:rgba(0, 0, 0, 0)" class="has-inline-color has-accent-3-color">marked</mark> <mark>words</mark></p>`
	for _, raw := range []bool{false, true} {
		out := entity.SanitizeRichText(Convert(in, raw).HTML)
		if !strings.Contains(out, `class="has-inline-color has-accent-3-color"`) || !strings.Contains(out, ">marked</span>") {
			t.Errorf("raw=%v: %s", raw, out)
		}
	}
}

func TestCutPaletteBlock(t *testing.T) {
	block := paletteBlock(".has-a-color { color: #123456 !important; }")
	css := "body { color: red }\n\n" + block + "p { margin: 0 }"
	rest, got, changed := cutPaletteBlock(css)
	if got != block || changed || strings.Contains(rest, "has-a") || !strings.Contains(rest, "body { color: red }") || !strings.Contains(rest, "p { margin: 0 }") {
		t.Errorf("rest %q block %q changed %v", rest, got, changed)
	}
	if _, _, changed := cutPaletteBlock(strings.Replace(css, "#123456", "#654321", 1)); !changed {
		t.Error("an edited rule was not noticed")
	}
}

func TestScanNamesPalettesNobodyCouldRead(t *testing.T) {
	d := &Dump{Site: Site{URL: "https://old.test"}, Items: []Item{
		{ID: "1", Type: "page", Status: "publish", Title: "Prices", Content: `<p class="has-accent-5-color has-text-color">x</p>`},
		{ID: "2", Type: "page", Status: "publish", Title: "Plain", Content: `<p class="has-black-color has-text-color">x</p>`},
	}, PaletteRead: true}
	r := Scan(d, "x")
	if len(r.LowFidelity) != 1 || r.LowFidelity[0].Title != "Prices" || !strings.Contains(r.LowFidelity[0].Reason, "accent-5") {
		t.Errorf("items to review = %+v", r.LowFidelity)
	}
	if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, "1 item uses colours of the old theme that could not be read (accent-5)") {
		t.Errorf("warnings = %s", w)
	}
	// An export file before the import: the colours come from the live site.
	d.RawBodies, d.PaletteRead = true, false
	r = Scan(d, "x")
	if len(r.LowFidelity) != 0 || !strings.Contains(strings.Join(r.Warnings, "\n"), "keep the old site online") {
		t.Errorf("export file: %+v %v", r.LowFidelity, r.Warnings)
	}
	// Colours that are known make no noise.
	d.PaletteRead, d.Palette = true, &Palette{Colors: map[string]string{"accent-5": "#fbfaf3"}}
	if r = Scan(d, "x"); len(r.LowFidelity) != 0 || strings.Contains(strings.Join(r.Warnings, "\n"), "colours") {
		t.Errorf("known colours: %+v %v", r.LowFidelity, r.Warnings)
	}
}

func TestReadPalette(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte(palettePage))
	}))
	defer srv.Close()
	c, err := NewClient(ClientOptions{URL: srv.URL, AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	d := &Dump{Site: Site{URL: srv.URL}, Items: []Item{{Type: "page", Status: "publish", Content: "<p>x</p>"}}}
	if readPalette(context.Background(), c, d); hits != 0 || d.PaletteRead {
		t.Errorf("a site without palette classes was asked %d times", hits)
	}
	d.Items[0].Content = `<p class="has-accent-2-color has-custom-tea-color has-gone-color">x</p>`
	d.Palette = paletteFromStyles([]byte(`{"settings":{"color":{"palette":{"custom":[{"slug":"custom-tea","color":"#C0FFEE"},{"slug":"accent-2","color":"#000"}]}}}}`))
	readPalette(context.Background(), c, d)
	if got := missingPalette(d.Palette, d.Items[0].Content); !reflect.DeepEqual(got, []string{"gone"}) || d.Palette.Colors["accent-2"] != "#f6cff4" || d.Palette.Colors["custom-tea"] != "#c0ffee" {
		t.Errorf("missing %v, palette %v", got, d.Palette.Colors)
	}
}
