package wpimport

import "testing"

// Divi keeps its default spacing in its stylesheet, so a page whose owner
// never touched it has no spacing attributes at all.
func TestDiviDocDefaultSpacing(t *testing.T) {
	const row = `[et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>Hi</p>[/et_pb_text][/et_pb_column][/et_pb_row]`
	doc, _ := diviTestDoc(t, `[et_pb_section fb_built="1"]`+row+`[/et_pb_section][et_pb_section custom_padding="0px||10px|"]`+row+`[/et_pb_section]`, diviEnv{})
	plain, own := doc.Nodes[0], doc.Nodes[1]
	if plain.S["base"]["pt"] != "space-9" || plain.S["base"]["pb"] != "space-9" || plain.S["base"]["pl"] != "" {
		t.Errorf("default section = %v", plain.S)
	}
	if box := plain.C[0]; box.S["base"]["maxw"] != "container" || box.S["base"]["w"] != "100%" || box.S["base"]["pl"] == "" || box.S["base"]["gap"] == "" {
		t.Errorf("row box = %v", box.S)
	}
	if own.S["base"]["pt"] != "space-0" || own.S["base"]["pb"] == "space-9" {
		t.Errorf("the owner's padding was replaced: %v", own.S)
	}
}

func TestDiviDocLightText(t *testing.T) {
	sec := func(attrs, inner string) string {
		return `[et_pb_section ` + attrs + `][et_pb_row][et_pb_column type="4_4"]` + inner + `[/et_pb_column][/et_pb_row][/et_pb_section]`
	}
	const dark = `[et_pb_text background_layout="dark"]<p>Hi</p>[/et_pb_text]`
	for name, c := range map[string]struct{ body, kind, want string }{
		"light text on a dark section": {sec(`background_color="#0f172a"`, dark), "richtext", "#ffffff"},
		"no background came across":    {sec(``, dark), "richtext", ""},
		"dark text is the default":     {sec(`background_color="#f4f1ea"`, `[et_pb_text]<p>Hi</p>[/et_pb_text]`), "richtext", ""},
	} {
		doc, _ := diviTestDoc(t, c.body, diviEnv{})
		if got := diviFind(doc.Nodes, c.kind)[0].S["base"]["color"]; got != c.want {
			t.Errorf("%s: colour = %q, want %q", name, got, c.want)
		}
	}
}

func TestDiviDocFullwidthHeader(t *testing.T) {
	head := func(attrs string) string {
		return `[et_pb_section fullwidth="on"][et_pb_fullwidth_header title="Hi" ` + attrs + `]<p>Text</p>[/et_pb_fullwidth_header][/et_pb_section]`
	}
	const img = `header_image_url="https://old.example.test/h.jpg" image_alt_text="Shop" `
	doc, _ := diviTestDoc(t, head(img+`background_color="#1b4d6b"`), diviEnv{})
	h := doc.Nodes[0].C[0]
	if h.S["base"]["color"] != "#ffffff" || h.S["base"]["pt"] != "space-9" {
		t.Errorf("header style = %v, want white text (Divi's default there) and room", h.S)
	}
	if cols := diviFind(h.C, "columns"); len(cols) != 1 || len(diviFind(cols[0].C[1].C, "image")) != 1 || diviFind(h.C, "image")[0].P["alt"] != "Shop" {
		t.Errorf("header = %s", mustJSON(t, h))
	}
	doc, _ = diviTestDoc(t, head(`background_color="#ffffff" background_layout="light"`), diviEnv{})
	if c := doc.Nodes[0].C[0].S["base"]["color"]; c != "" {
		t.Errorf("a header with dark text got %q", c)
	}
	doc, _ = diviTestDoc(t, head(``), diviEnv{})
	if c := doc.Nodes[0].C[0].S["base"]["color"]; c != "" {
		t.Errorf("a header without a background got %q text", c)
	}
}
