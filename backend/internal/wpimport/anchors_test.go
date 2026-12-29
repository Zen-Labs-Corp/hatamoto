package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// In-page links of a WordPress body still have their target once the body has
// gone through the importer and the sanitiser.
func TestConvertKeepsAnchorTargets(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		in   string
		want []string
		gone []string
	}{
		"heading": {
			`<p><a href="#prices">Jump to prices</a></p><h2 class="wp-block-heading" id="prices">Prices</h2>`,
			[]string{`href="#prices"`, `id="prices"`}, nil},
		"table of contents plugin": {
			`<ul><li><a href="#Wax_the_foot">Wax the foot</a></li></ul><h2><span class="ez-toc-section" id="Wax_the_foot"></span>Wax the foot</h2>`,
			[]string{`<span class="ez-toc-section" id="Wax_the_foot">`}, nil},
		"another script": {
			`<a href="#%E6%96%99%E9%87%91">x</a><h2 id="料金">料金</h2>`,
			[]string{`id="料金"`}, nil},
		"group block":      {`<div class="wp-block-group" id="visit"><p>Visit</p></div>`, []string{`id="visit"`}, nil},
		"old named anchor": {`<p><a name="terms"></a>Terms</p>`, []string{`<span id="terms"></span>`}, []string{`name=`}},
		"block editor footnote": {
			`<p>Clay<sup data-fn="ab12-cd" class="fn"><a href="#ab12-cd" id="ab12-cd-link">1</a></sup></p>` +
				`<ol class="wp-block-footnotes"><li id="ab12-cd">Fired twice. <a href="#ab12-cd-link">back</a></li></ol>`,
			[]string{`<li><span id="ab12-cd"></span>Fired`, `<span id="ab12-cd-link"></span>1`}, nil},
		"an id nothing links to": {`<p id="x1">Text</p>`, []string{`<p>Text</p>`}, []string{`id=`}},
		"an id the page owns":    {`<a href="#main-content">x</a><div id="main-content">Text</div>`, []string{`<div>Text</div>`}, nil},
		"the same id twice":      {`<h2 id="a">One</h2><h2 id="a">Two</h2>`, []string{`<h2 id="a">One</h2>`, `<h2>Two</h2>`}, nil},
	} {
		got := entity.SanitizeRichText(Convert(c.in, false).HTML)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %s in %s", name, w, got)
			}
		}
		for _, g := range c.gone {
			if strings.Contains(got, g) {
				t.Errorf("%s: %s left in %s", name, g, got)
			}
		}
	}
}
