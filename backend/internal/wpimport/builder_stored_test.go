package wpimport

import (
	"os"
	"strings"
	"testing"
)

// testdata/builders/stored-widgets.wxr.xml is cut from the WordPress 7.2
// export (Tools > Export > All content) of a test site with Kadence Blocks
// 3.9.4, SiteOrigin Page Builder 2.39.0 and SiteOrigin Widgets Bundle 1.77.1,
// the site address replaced. Kadence saved its buttons and countdown as block
// comments without HTML; SiteOrigin copied every widget other than text into
// the body as a [siteorigin_widget] shortcode and kept the layout in the
// panels_data meta.

func loadStoredWidgets(t *testing.T) *Dump {
	t.Helper()
	f, err := os.Open("testdata/builders/stored-widgets.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := ParseWXR(f, WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func itemBySlug(d *Dump, slug string) *Item {
	for i := range d.Items {
		if d.Items[i].Slug == slug {
			return &d.Items[i]
		}
	}
	return nil
}

func TestWXRBuilderWidgetsAreRebuilt(t *testing.T) {
	d := loadStoredWidgets(t)
	media := MediaByID(d.Media)
	cases := []struct {
		slug       string
		want, gone []string
		rebuilt    []string
		notRebuilt []string
	}{
		{slug: "wedding-cakes",
			want: []string{
				`<div class="wp-block-buttons">`,
				`<div class="wp-block-button"><a class="wp-block-button__link wp-element-button" href="https://old.example/contact/">Book a tasting</a></div>`,
				`<div class="wp-block-button is-style-outline"><a class="wp-block-button__link wp-element-button" href="https://old.example/menu/" rel="noopener" target="_blank">See our flavours</a>`,
				`<span class="wp-block-button__link wp-element-button">Opening soon</span>`,
			},
			rebuilt:    []string{"Kadence button", "Kadence button", "Kadence button"},
			notRebuilt: []string{"Kadence countdown"}},
		{slug: "custom-cakes",
			want:    []string{`href="https://old.example/contact/">Start a cake order</a>`},
			rebuilt: []string{"Kadence button"}},
		{slug: "visit-us",
			want: []string{
				`<a class="wp-block-button__link wp-element-button" href="https://old.example/contact/">Call ahead</a>`,
				`<img src="https://old.example/wp-content/uploads/2026/12/siteorigin-market.jpg" alt="Market stall" width="1200" height="700"/>`,
				`<figcaption class="wp-element-caption">Saturday market stall</figcaption>`,
			},
			gone:    []string{"siteorigin_widget", `type="hidden"`},
			rebuilt: []string{"SiteOrigin button widget", "SiteOrigin media image widget"}},
		{slug: "farm-days",
			want: []string{
				`<h2 class="has-text-align-center">Farm days at the mill</h2>`,
				`<h4 class="has-text-align-center">Bring the kids, meet the flour</h4>`,
				`<img src="https://old.example/wp-content/uploads/2026/12/siteorigin-market.jpg" alt="Mill stones"/></figure><h3 class="widget-title">The stone mill</h3>`,
				`<h3 class="widget-title">Book a farm day</h3><p>Saturdays in spring, twelve places</p>`,
				`href="/?p=24">Ask about dates</a>`,
				`href="https://old.example/wp-content/uploads/farm-days.pdf" rel="noopener" target="_blank">Download the flyer</a>`,
				`<iframe`, `youtube`,
				`<h3 class="widget-title">Getting there</h3><p>Train to <strong>Mill Lane</strong>, then a five minute walk.</p>`,
			},
			gone:       []string{"siteorigin_widget", "12 Mill Lane"},
			rebuilt:    []string{"SiteOrigin button widget", "SiteOrigin call to action widget", "SiteOrigin custom html widget", "SiteOrigin headline widget", "SiteOrigin image widget", "SiteOrigin video widget"},
			notRebuilt: []string{"SiteOrigin Google map widget"}},
	}
	for _, c := range cases {
		it := itemBySlug(d, c.slug)
		if it == nil {
			t.Fatalf("%s: not in the fixture", c.slug)
		}
		conv := Convert(it.Content, true, WithMedia(media), WithPanels(it.Meta[siteOriginPanelsKey]))
		for _, w := range c.want {
			if !strings.Contains(conv.HTML, w) {
				t.Errorf("%s: missing %s\nin %s", c.slug, w, conv.HTML)
			}
		}
		for _, g := range c.gone {
			if strings.Contains(conv.HTML, g) {
				t.Errorf("%s: still has %q", c.slug, g)
			}
		}
		if got, want := countedList(conv.Rebuilt), countedList(c.rebuilt); got != want {
			t.Errorf("%s: rebuilt %q, want %q", c.slug, got, want)
		}
		if got, want := countedList(conv.NotRebuilt), countedList(c.notRebuilt); got != want {
			t.Errorf("%s: not rebuilt %q, want %q", c.slug, got, want)
		}
		if len(conv.Shortcodes) > 0 {
			t.Errorf("%s: shortcodes reported %v", c.slug, conv.Shortcodes)
		}
	}

	// The scan names what is missing instead of "shortcodes removed: siteorigin_widget".
	r := Scan(d, "wxr")
	reasons := map[string]string{}
	for _, n := range r.LowFidelity {
		reasons[n.Title] = n.Reason
	}
	for title, want := range map[string]string{
		"Farm days":     "missing from the export file, add again by hand: SiteOrigin Google map widget",
		"Wedding cakes": "missing from the export file, add again by hand: Kadence countdown; rebuilt from their saved settings, check the look: Kadence button x3",
		"Visit us":      "rebuilt from their saved settings, check the look: SiteOrigin button widget, SiteOrigin media image widget",
	} {
		if !strings.Contains(reasons[title], want) {
			t.Errorf("scan reason for %s = %q, want it to hold %q", title, reasons[title], want)
		}
	}
	if r.Shortcodes["siteorigin_widget"] > 0 {
		t.Errorf("scan still reports the siteorigin_widget shortcode: %v", r.Shortcodes)
	}
}

// Without the panels_data meta (a site that removed the plugin's layout, or a
// value too large to keep), the shortcode's own JSON is read. SiteOrigin writes
// it through wp_update_post unslashed, so a quote inside a value has lost its
// backslash.
func TestSiteOriginShortcodeJSONWithoutBackslashes(t *testing.T) {
	body := `<div id="panel-9-0-0-0" class="so-panel widget widget_custom_html" data-index="0" >[siteorigin_widget class="WP_Widget_Custom_HTML"]<input type="hidden" value="{&quot;instance&quot;:{&quot;title&quot;:&quot;&quot;,&quot;content&quot;:&quot;&lt;p&gt;Call &lt;a href=&quot;tel:0255500101&quot;&gt;02 5550 0101&lt;/a&gt;, &quot;any time&quot;, he said&lt;/p&gt;&quot;},&quot;args&quot;:{&quot;before_widget&quot;:&quot;&lt;div id=&quot;panel-9-0-0-0&quot; class=&quot;so-panel&quot; &gt;&quot;,&quot;after_widget&quot;:&quot;&lt;/div&gt;&quot;}}" />[/siteorigin_widget]</div>`
	conv := Convert(body, true)
	if want := `<p>Call <a href="tel:0255500101">02 5550 0101</a>, &#34;any time&#34;, he said</p>`; !strings.Contains(conv.HTML, want) {
		t.Errorf("html = %s\nwant %s", conv.HTML, want)
	}
	if len(conv.Rebuilt) != 1 || len(conv.NotRebuilt) != 0 {
		t.Errorf("rebuilt %v, not rebuilt %v", conv.Rebuilt, conv.NotRebuilt)
	}

	// Over REST the body is the rendered page: nothing to rebuild.
	rest := Convert(`<div class="wp-block-kadence-advancedbtn"><a class="kb-button" href="/contact/">Book</a></div>`, false)
	if len(rest.Rebuilt)+len(rest.NotRebuilt) != 0 {
		t.Errorf("rendered body: %v %v", rest.Rebuilt, rest.NotRebuilt)
	}
}
