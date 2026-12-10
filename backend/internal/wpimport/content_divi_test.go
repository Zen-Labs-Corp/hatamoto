package wpimport

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const diviRawBody = `[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="1_2"][et_pb_text]

<h2>Our services</h2>

We build websites.

[/et_pb_text][/et_pb_column][et_pb_column type="1_2"][et_pb_image src="https://example.com/a.jpg" alt="Team photo" /][et_pb_team_member name="Ada Example" position="Engineer"]Ada writes the code.[/et_pb_team_member][et_pb_button button_text="Book a call" button_url="/contact/" /][/et_pb_column][/et_pb_row][/et_pb_section]`

const diviRenderedBody = `<p>[et_pb_section fb_built=&#8221;1&#8243;][et_pb_row][et_pb_column type=&#8221;1_2&#8243;][et_pb_text]</p>
<h2>Our services</h2>
<p>We build websites.</p>
<p>[/et_pb_text][/et_pb_column][et_pb_column type=&#8221;1_2&#8243;][et_pb_image src=&#8221;https://example.com/a.jpg&#8221; alt=&#8221;Team photo&#8221; /][et_pb_team_member name=&#8221;Ada Example&#8221; position=&#8221;Engineer&#8221;]Ada writes the code.[/et_pb_team_member][et_pb_button button_text=&#8221;Book a call&#8221; button_url=&#8221;/contact/&#8221; /][/et_pb_column][/et_pb_row][/et_pb_section]</p>`

func TestConvertDiviFlat(t *testing.T) {
	raw := Convert(diviRawBody, true)
	rendered := Convert(diviRenderedBody, false)
	if normHTML(raw.HTML) != normHTML(rendered.HTML) {
		t.Errorf("raw and rendered differ:\n%s\n%s", raw.HTML, rendered.HTML)
	}
	for _, c := range []Converted{raw, rendered} {
		if strings.Contains(c.HTML, "[et_pb_") {
			t.Errorf("tag left: %s", c.HTML)
		}
		for _, want := range []string{"Our services", "We build websites.", "Ada Example", "Engineer", "Ada writes the code.", "Book a call", `src="https://example.com/a.jpg"`, `href="/contact/"`} {
			if !strings.Contains(c.HTML, want) {
				t.Errorf("missing %q in %s", want, c.HTML)
			}
		}
		if !reflect.DeepEqual(c.DiviUnknown, []string{"et_pb_team_member"}) || c.Divi == 0 || len(c.Shortcodes) != 0 {
			t.Errorf("unknown=%v divi=%d shortcodes=%v", c.DiviUnknown, c.Divi, c.Shortcodes)
		}
	}
}

func TestConvertDiviNamesConverted(t *testing.T) {
	for name, c := range map[string]Converted{"raw": Convert(diviRawBody, true), "rendered": Convert(diviRenderedBody, false)} {
		for _, want := range []string{"et_pb_section", "et_pb_row", "et_pb_column", "et_pb_text", "et_pb_image", "et_pb_button"} {
			if !slices.Contains(c.ShortcodesConverted, want) {
				t.Errorf("%s: %q not converted: %v", name, want, c.ShortcodesConverted)
			}
		}
		if slices.Contains(c.ShortcodesConverted, "et_pb_team_member") {
			t.Errorf("%s: unknown module listed as converted: %v", name, c.ShortcodesConverted)
		}
		if !slices.IsSorted(c.ShortcodesConverted) || len(slices.Compact(slices.Clone(c.ShortcodesConverted))) != len(c.ShortcodesConverted) {
			t.Errorf("%s: not sorted and unique: %v", name, c.ShortcodesConverted)
		}
		if len(c.Shortcodes) != 0 {
			t.Errorf("%s: shortcodes = %v", name, c.Shortcodes)
		}
	}
}

func TestConvertDiviNamesConvertedNeedOutput(t *testing.T) {
	for name, body := range map[string]string{
		"unmapped contact form": `[et_pb_contact_form contact_form_id="9"][et_pb_contact_field field_id="a" field_type="input"/][/et_pb_contact_form]`,
		"image unsafe src":      `[et_pb_image src="javascript:alert(1)" /]`,
		"blurb unsafe image":    `[et_pb_blurb image="javascript:alert(1)" /]`,
		"gallery missing ids":   `[et_pb_gallery gallery_ids="77,78" /]`,
	} {
		c := Convert(body, true)
		if len(c.ShortcodesConverted) != 0 {
			t.Errorf("%s: converted = %v", name, c.ShortcodesConverted)
		}
	}
}

func TestConvertDiviNamesWrappersWithChildOutput(t *testing.T) {
	for body, want := range map[string][]string{
		`[et_pb_accordion][et_pb_accordion_item title="Q1"]A1[/et_pb_accordion_item][/et_pb_accordion]`: {"et_pb_accordion", "et_pb_accordion_item"},
		`[et_pb_tabs][et_pb_tab title="T1"]B1[/et_pb_tab][/et_pb_tabs]`:                                 {"et_pb_tabs", "et_pb_tab"},
	} {
		c := Convert(body, true)
		for _, name := range want {
			if !slices.Contains(c.ShortcodesConverted, name) {
				t.Errorf("%s: converted = %v, want %s", body, c.ShortcodesConverted, name)
			}
		}
	}
}

func TestConvertDiviLimits(t *testing.T) {
	c := Convert(strings.Repeat("[et_pb_divider]", maxDiviTags+1)+"kept tail", true)
	if strings.Contains(c.HTML, "[et_pb_") || !strings.Contains(c.HTML, "kept tail") || !slices.Contains(c.Dropped, "Divi (too many shortcodes)") {
		t.Errorf("tag cap: %v %.80s", c.Dropped, c.HTML)
	}
	c = Convert(`[et_pb_contact_form title="x"]`+strings.Repeat(`[et_pb_contact_field field_id="a" field_type="input"/]`, maxDiviTags)+"tail after cap", true)
	if !strings.Contains(c.HTML, "tail after cap") || strings.Contains(c.HTML, "[et_pb_") {
		t.Errorf("tag cap inside a contact form: %.80s", c.HTML)
	}
	deep := strings.Repeat("[et_pb_section]", maxDiviDepth+1) + "deep text" + strings.Repeat("[/et_pb_section]", maxDiviDepth+1)
	c = Convert(deep, true)
	if strings.Contains(c.HTML, "[et_pb_") || !strings.Contains(c.HTML, "deep text") || !slices.Contains(c.Dropped, "Divi (nesting too deep)") {
		t.Errorf("depth cap: %v %.80s", c.Dropped, c.HTML)
	}
	c = Convert(`before [et_pb_text title=`+strings.Repeat("x", 100)+` and no end`, true)
	if strings.Contains(c.HTML, "[et_pb_") || !strings.Contains(c.HTML, "before") {
		t.Errorf("unterminated tag: %.80s", c.HTML)
	}
	c = Convert(`[[et_pb_[et_pb_text]text] x`, true)
	if strings.Contains(c.HTML, "[et_pb_") {
		t.Errorf("rebuilt tag: %s", c.HTML)
	}
}

func TestConvertDiviEscapesAttrs(t *testing.T) {
	c := Convert(`[et_pb_button button_text="<b>x</b>" button_url="javascript:alert(1)" /][et_pb_image src="javascript:alert(1)" /][et_pb_cta title="A &amp; B" button_text="Go" button_url="https://example.com/?a=1&b=2" /]`, true)
	if strings.Contains(c.HTML, "javascript:") || strings.Contains(c.HTML, "<b>") {
		t.Errorf("unsafe output: %s", c.HTML)
	}
	if !strings.Contains(c.HTML, "<h3>A &amp; B</h3>") || !strings.Contains(c.HTML, `<a href="https://example.com/?a=1&amp;b=2">Go</a>`) {
		t.Errorf("cta: %s", c.HTML)
	}
}

func TestConvertDiviContactForm(t *testing.T) {
	body := `[et_pb_section][et_pb_row][et_pb_column][et_pb_contact_form title="Contact"][et_pb_contact_field field_id="Name" field_type="input" field_title="Name" /][/et_pb_contact_form][/et_pb_column][/et_pb_row][/et_pb_section]`
	root, _, _ := parseDivi(body)
	var form *diviNode
	var find func(*diviNode)
	find = func(n *diviNode) {
		if n.Name == "et_pb_contact_form" {
			form = n
		}
		for _, k := range n.Kids {
			find(k)
		}
	}
	find(root)
	key := formKey(PluginDivi, diviFormID(form))
	c := Convert(body, true, WithForms(map[string]string{key: "contact"}))
	if !strings.Contains(c.HTML, `[form slug=&#34;contact&#34;]`) || c.FormsImported != 1 || !reflect.DeepEqual(c.FormRefs, []string{key}) {
		t.Errorf("imported: %+v", c)
	}
	c = Convert(body, true)
	if strings.Contains(c.HTML, "[form") || c.FormsImported != 0 || !reflect.DeepEqual(c.Forms, []string{"Divi"}) {
		t.Errorf("not imported: %+v", c)
	}
}

func TestConvertDiviGalleryAndVideo(t *testing.T) {
	c := Convert(`[et_pb_gallery gallery_ids="12,99,x"][et_pb_video src="https://www.youtube.com/watch?v=abcdefghijk"]`, true, WithMedia(testVCMedia))
	if !strings.Contains(c.HTML, "<img") || !reflect.DeepEqual(c.MissingImages, []string{"99", "invalid"}) || !strings.Contains(c.HTML, "<iframe") {
		t.Errorf("gallery/video: %+v", c)
	}
}

// TestDiviBoundKeepsAttributeText: a body over the tag cap still gives the
// attribute text of the modules read before the cut, and no shortcode.
func TestDiviBoundKeepsAttributeText(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxDiviTags+10; i++ {
		fmt.Fprintf(&b, `[et_pb_blurb title="Title %d" /]`, i)
	}
	out := Convert(b.String(), true).HTML
	if !strings.Contains(out, "Title 0") || !strings.Contains(out, "Title 100") {
		t.Errorf("attribute text lost: %.200s", out)
	}
	if strings.Contains(out, "[et_pb_") {
		t.Error("shortcode left")
	}
}

func TestDiviSafeURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://example.com/a":  true,
		"/relative":              true,
		"mailto:a@example.com":   true,
		"javascript:alert(1)":    false,
		" JavaScript:alert(1)":   false,
		"\x01javascript:x":       false,
		"\x00\x1fjava\tscript:x": false,
		"java\nscript:x":         false,
		"\u00a0data:text/html,x": false,
		"vbscript:x":             false,
		"\x01":                   false,
		"":                       false,
	} {
		if got := diviSafeURL(u); got != want {
			t.Errorf("diviSafeURL(%q) = %v, want %v", u, got, want)
		}
	}
}
