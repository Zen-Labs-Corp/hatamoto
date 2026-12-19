package wpimport

import (
	"strings"
	"testing"
)

func TestDiviDocPricingTables(t *testing.T) {
	// As Divi 4.27 stores it: the price in attributes, one feature per line.
	table := func(title, sum string) string {
		return `[et_pb_pricing_table title="` + title + `" subtitle="Most kettles" currency="$" per="visit" sum="` + sum +
			`" button_text="Book" button_url="/contact/" _builder_version="4.27.9"]+Descale` + "\n" + `-New element[/et_pb_pricing_table]`
	}
	wrap := func(s string) string {
		return `[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="4_4"][et_pb_pricing_tables]` + s + `[/et_pb_pricing_tables][/et_pb_column][/et_pb_row][/et_pb_section]`
	}
	body := wrap(table("Basic", "49") + table("Full", "89"))
	doc, st := diviTestDoc(t, body, diviEnv{})
	cols := diviFind(doc.Nodes, "columns")
	if len(cols) != 1 || len(cols[0].C) != 2 || len(st.Dropped) != 0 {
		t.Fatalf("doc = %s, dropped %v", mustJSON(t, doc.Nodes), st.Dropped)
	}
	rich := diviFind(cols[0].C[:1], "richtext")
	const want = "<p>Most kettles</p><p><strong>$49</strong> / visit</p><ul><li>Descale</li><li><s>New element</s></li></ul>"
	if len(rich) != 1 || rich[0].P["html"] != want {
		t.Errorf("text = %s, want %s", mustJSON(t, rich), want)
	}
	if h := diviFind(cols[0].C[:1], "heading"); len(h) != 1 || h[0].P["text"] != "Basic" {
		t.Errorf("heading = %s", mustJSON(t, h))
	}
	if b := diviFind(cols[0].C[:1], "button"); len(b) != 1 || b[0].P["href"] != "/contact/" {
		t.Errorf("button = %s", mustJSON(t, b))
	}
	// One table stays in the flow, and one without a price gets no empty line.
	doc, _ = diviTestDoc(t, wrap(table("Only", "")), diviEnv{})
	if got := mustJSON(t, doc.Nodes); len(diviFind(doc.Nodes, "columns")) != 0 || strings.Contains(got, "visit") || !strings.Contains(got, "Only") {
		t.Errorf("single table = %s", got)
	}
	flat := Convert(body, false)
	for _, w := range []string{"<h3>Basic</h3>", "Most kettles", "$49", "/ visit", "<li>Descale</li>", "$89", `href="/contact/"`} {
		if !strings.Contains(flat.HTML, w) {
			t.Errorf("flat body lost %q: %s", w, flat.HTML)
		}
	}
	if len(flat.DiviUnknown) != 0 {
		t.Errorf("unknown = %v", flat.DiviUnknown)
	}
}
