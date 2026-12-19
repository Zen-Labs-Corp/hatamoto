package wpimport

import (
	"maps"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

func TestDiviDocHiddenOnDevices(t *testing.T) {
	display := func(n *builder.Node) map[string]string {
		out := map[string]string{}
		for bp, s := range n.S {
			if v, ok := s["display"]; ok {
				out[bp] = v
			}
		}
		return out
	}
	for _, c := range []struct {
		name, on string
		want     map[string]string
	}{
		{"shown everywhere", "", map[string]string{}},
		{"all off, as Divi writes it", "off|off|off", map[string]string{}},
		{"not on phones", "on|off|off", map[string]string{"sm": "none"}},
		{"not on phones and tablets", "on|on|off", map[string]string{"md": "none"}},
		{"not on desktop", "off|off|on", map[string]string{"base": "none", "md": "flex"}},
		{"on phones only", "|on|on", map[string]string{"base": "none", "sm": "flex"}},
		{"on tablets only", "on||on", map[string]string{"base": "none", "md": "flex", "sm": "none"}},
		{"nowhere", "on|on|on", map[string]string{"base": "none"}},
	} {
		doc, _ := diviTestDoc(t, `[et_pb_section disabled_on="`+c.on+`"][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>Hi</p>[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`, diviEnv{})
		if got := display(doc.Nodes[0]); !maps.Equal(got, c.want) {
			t.Errorf("%s: display = %v, want %v", c.name, got, c.want)
		}
	}
	// A column and a module on their own; a toggle hidden on phones leaves the accordion of its neighbours.
	doc, _ := diviTestDoc(t, `[et_pb_section][et_pb_row][et_pb_column type="1_2"][et_pb_text disabled_on="off|off|on"]<p>Hi</p>[/et_pb_text][/et_pb_column][et_pb_column type="1_2" disabled_on="on|off|off"][et_pb_toggle title="A"]a[/et_pb_toggle][et_pb_toggle title="B" disabled_on="on|off|off"]b[/et_pb_toggle][et_pb_toggle title="C"]c[/et_pb_toggle][/et_pb_column][/et_pb_row][/et_pb_section]`, diviEnv{})
	if got := display(diviFind(doc.Nodes, "richtext")[0]); got["base"] != "none" || got["md"] != "block" {
		t.Errorf("text = %v", got)
	}
	if got := display(diviFind(doc.Nodes, "columns")[0].C[1]); got["sm"] != "none" {
		t.Errorf("column = %v", got)
	}
	acc := diviFind(doc.Nodes, "accordion")
	if len(acc) != 3 || display(acc[0])["sm"] != "" || display(acc[1])["sm"] != "none" || display(acc[2])["sm"] != "" {
		t.Errorf("accordions = %s", mustJSON(t, acc))
	}
}
