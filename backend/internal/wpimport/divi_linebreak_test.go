package wpimport

import (
	"strings"
	"testing"
)

func TestParseDiviCodeLineBreaks(t *testing.T) {
	// A code module as Divi 4.27 stores it: each line break is a placeholder.
	const br = "<!-- [et_pb_line_break_holder] -->"
	body := `[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="4_4"][et_pb_code _builder_version="4.27.9"]` +
		`<table class="prices">` + br + `<tr><td>Handle</td><td>$15</td></tr>` + br + `</table>[/et_pb_code]` +
		`[/et_pb_column][/et_pb_row][/et_pb_section]`
	doc, st := diviTestDoc(t, body, diviEnv{})
	code := diviFind(doc.Nodes, "html")
	if len(code) != 1 {
		t.Fatalf("html nodes = %s", mustJSON(t, doc.Nodes))
	}
	if got := code[0].P["html"].(string); !strings.Contains(got, "<td>Handle</td><td>$15</td></tr>") || strings.Contains(got, "-->") || !strings.HasSuffix(got, "</table>") {
		t.Errorf("code module = %q", got)
	}
	if len(st.Dropped) != 0 {
		t.Errorf("dropped = %v", st.Dropped)
	}
	res := Convert(body, false)
	if strings.Contains(res.HTML, "--") || len(res.DiviUnknown) != 0 {
		t.Errorf("flat = %q, unknown %v", res.HTML, res.DiviUnknown)
	}
	for in, want := range map[string]string{
		"a<!\u2013 [et_pb_line_break_holder] \u2013>b": "a\nb",
		"a||et_pb_line_break_holder||b":                "a\nb",
		"a<!\u2013- [et_pb_br_holder] -\u2013>b":       "a<br />b",
	} {
		root, _, _ := parseDivi("[et_pb_code]" + in + "[/et_pb_code]")
		if len(root.Kids) != 1 || root.Kids[0].Inner != want {
			t.Errorf("parseDivi(%q) = %s, want %q", in, mustJSON(t, root), want)
		}
	}
}
