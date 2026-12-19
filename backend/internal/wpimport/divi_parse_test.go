package wpimport

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const diviSample = `[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="1_2"][et_pb_text]<h2>Our services</h2><p>We build websites.</p>[/et_pb_text][/et_pb_column][et_pb_column type="1_2"][et_pb_image src="https://example.com/a.jpg" alt="A" /][/et_pb_column][/et_pb_row][/et_pb_section]`

func TestParseDiviTreeShape(t *testing.T) {
	root, ok, dropped := parseDivi(diviSample)
	if !ok || len(dropped) != 0 || len(root.Kids) != 1 {
		t.Fatalf("ok=%v dropped=%v kids=%d", ok, dropped, len(root.Kids))
	}
	sec := root.Kids[0]
	row := sec.Kids[0]
	if sec.Name != "et_pb_section" || row.Name != "et_pb_row" || len(row.Kids) != 2 {
		t.Fatalf("section/row: %+v", sec)
	}
	c1, c2 := row.Kids[0], row.Kids[1]
	if c1.Attrs["type"] != "1_2" || len(c1.Kids) != 1 || c1.Kids[0].Name != "et_pb_text" {
		t.Fatalf("column 1: %+v", c1)
	}
	if got, want := c1.Kids[0].Inner, "<h2>Our services</h2><p>We build websites.</p>"; got != want {
		t.Errorf("text inner = %q", got)
	}
	img := c2.Kids[0]
	if img.Name != "et_pb_image" || img.Attrs["src"] != "https://example.com/a.jpg" || img.Attrs["alt"] != "A" || len(img.Kids) != 0 {
		t.Errorf("image: %+v", img)
	}
}

func TestParseDiviRenderedEqualsRaw(t *testing.T) {
	raw := `[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_text title="Say "hi"" ]Hello[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`
	rendered := `<p>[et_pb_section][et_pb_row][et_pb_column type=&#8221;4_4&#8221;]</p>
<p>[et_pb_text title=&#8221;Say %22hi%22&#8221; ]Hello[/et_pb_text]</p>
<p>[/et_pb_column][/et_pb_row][/et_pb_section]</p>`
	r1, ok1, _ := parseDivi(strings.Replace(raw, `"Say "hi""`, `"Say %22hi%22"`, 1))
	r2, ok2, _ := parseDivi(rendered)
	if !ok1 || !ok2 || !reflect.DeepEqual(r1, r2) {
		t.Errorf("trees differ:\nraw      %s\nrendered %s", dumpDivi(r1), dumpDivi(r2))
	}
	txt := r2.Kids[0].Kids[0].Kids[0].Kids[0]
	if txt.Attrs["title"] != `Say "hi"` || txt.Inner != "Hello" {
		t.Errorf("text module: %+v", txt)
	}
}

func dumpDivi(n *diviNode) string {
	var b strings.Builder
	var walk func(*diviNode, int)
	walk = func(n *diviNode, d int) {
		b.WriteString(strings.Repeat(" ", d) + n.Name + " " + n.Inner + "\n")
		for _, k := range n.Kids {
			walk(k, d+1)
		}
	}
	walk(n, 0)
	return b.String()
}

func TestParseDiviAttrEscapes(t *testing.T) {
	root, ok, _ := parseDivi(`[et_pb_code title="a%22b%91c%93d"]x[/et_pb_code]`)
	if !ok || root.Kids[0].Attrs["title"] != `a"b[c]d` {
		t.Errorf("attrs = %v", root.Kids[0].Attrs)
	}
}

func TestParseDiviKeepsStrayText(t *testing.T) {
	root, _, _ := parseDivi(`before [et_pb_section]lead<p>[et_pb_row][/et_pb_row]</p>stray [/et_pb_section] after`)
	sec := root.Kids[0]
	if root.Inner != "before" || sec.Inner != "lead" || len(sec.Kids) != 2 || sec.Kids[1].Name != "" || sec.Kids[1].Inner != "stray" {
		t.Errorf("tree:\n%s", dumpDivi(root))
	}
	if last := root.Kids[len(root.Kids)-1]; last.Inner != "after" {
		t.Errorf("tail = %+v", last)
	}
}

func TestParseDiviLimits(t *testing.T) {
	root, ok, dropped := parseDivi(strings.Repeat("[et_pb_divider]", maxDiviTags+1) + "tail")
	if ok || !slices.Equal(dropped, []string{"Divi (too many shortcodes)"}) || len(root.Kids) != maxDiviTags+1 { // the tail text is a kid too
		t.Errorf("tag cap: ok=%v %v kids=%d", ok, dropped, len(root.Kids))
	}
	deep := strings.Repeat("[et_pb_section]", maxDiviDepth+1) + "deep text" + strings.Repeat("[/et_pb_section]", maxDiviDepth+1)
	_, ok, dropped = parseDivi(deep)
	if ok || !slices.Equal(dropped, []string{"Divi (nesting too deep)"}) {
		t.Errorf("depth cap: ok=%v %v", ok, dropped)
	}
	_, ok, _ = parseDivi(strings.Repeat("[et_pb_section]", maxDiviDepth) + "x")
	if !ok {
		t.Error("exact depth must be accepted")
	}
	_, ok, dropped = parseDivi(`[et_pb_text title="` + strings.Repeat("a", maxDiviSpan+1) + `"]x[/et_pb_text]`)
	if ok || !slices.Equal(dropped, []string{"Divi (shortcode too large)"}) {
		t.Errorf("span cap: ok=%v %v", ok, dropped)
	}
}

func TestParseDiviUnbalancedRecovers(t *testing.T) {
	var b strings.Builder
	for range 40 {
		b.WriteString(`[et_pb_row][et_pb_column][et_pb_text]Row[et_pb_divider][/et_pb_column][/et_pb_row]`) // text closer missing
	}
	b.WriteString("[/et_pb_column][/et_pb_nothing]")
	root, ok, dropped := parseDivi(b.String())
	if !ok || len(dropped) != 0 || len(root.Kids) != 40 {
		t.Errorf("ok=%v dropped=%v kids=%d", ok, dropped, len(root.Kids))
	}
}

func TestParseDiviStaysFast(t *testing.T) {
	start := time.Now()
	parseDivi(strings.Repeat("[et_pb_text title=", 60000))
	parseDivi(strings.Repeat("[et_pb_text]"+strings.Repeat("x", 100), 4000))
	parseDivi(" " + strings.Repeat(`[et_pb_text a="x `, 70000))
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("parseDivi took %s", d)
	}
}

// Stray closing tags leave the stack as it is: the text between them must be
// gathered in linear time, not re-copied for every tag.
func TestParseDiviStrayTagsStayFast(t *testing.T) {
	body := strings.Repeat(strings.Repeat("A", 2000)+"[/et_pb_x]", maxDiviTags-1)
	start := time.Now()
	root, _, _ := parseDivi(body)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("parseDivi took %s", d)
	}
	if want := 2000 * (maxDiviTags - 1); len(root.Inner) != want {
		t.Errorf("text kept: %d bytes, want %d", len(root.Inner), want)
	}
}

func TestDiviFormID(t *testing.T) {
	a, _, _ := parseDivi(`[et_pb_contact_form title="Contact &amp; us"][et_pb_contact_field field_id="Name" field_type="input" field_title="Name" /][/et_pb_contact_form]`)
	b, _, _ := parseDivi(`<p>[et_pb_contact_form title=&#8221;Contact & us&#8221;]</p><p>[et_pb_contact_field field_id=&#8221;Name&#8221; field_type=&#8221;input&#8221; field_title=&#8221;Name&#8221; /]</p><p>[/et_pb_contact_form]</p>`)
	c, _, _ := parseDivi(`[et_pb_contact_form title="Other"][/et_pb_contact_form]`)
	ia, ib, ic := diviFormID(a.Kids[0]), diviFormID(b.Kids[0]), diviFormID(c.Kids[0])
	if len(ia) != 12 || ia != ib || ia == ic {
		t.Errorf("ids %q %q %q", ia, ib, ic)
	}
}

func TestParseDiviSwitchedOff(t *testing.T) {
	// The attributes Divi 4.27 writes for a module hidden on every device.
	const off = ` disabled_on="on|on|on" _builder_version="4.27.9" disabled="on"`
	body := `[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="4_4"]` +
		`[et_pb_text` + off + `]<p>Old offer</p>[/et_pb_text]` +
		`[et_pb_text disabled="off"]<p>Shown</p>[/et_pb_text]` +
		`[et_pb_image src="https://old.example.test/off.jpg" disabled="on"]` +
		`[et_pb_text]<p>After the image</p>[/et_pb_text]` +
		`[/et_pb_column][/et_pb_row][/et_pb_section]` +
		`[et_pb_section` + off + `][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>In an old section</p>[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`
	doc, _ := diviTestDoc(t, body, diviEnv{})
	flat := Convert(body, false).HTML
	for name, got := range map[string]string{"builder page": mustJSON(t, doc.Nodes), "flat body": flat} {
		for _, gone := range []string{"Old offer", "off.jpg", "In an old section"} {
			if strings.Contains(got, gone) {
				t.Errorf("%s shows the switched-off %q: %s", name, gone, got)
			}
		}
		for _, kept := range []string{"Shown", "After the image"} {
			if !strings.Contains(got, kept) {
				t.Errorf("%s lost %q: %s", name, kept, got)
			}
		}
	}
}
