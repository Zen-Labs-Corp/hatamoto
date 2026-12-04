package designprofile

import (
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
)

func schemaFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/contract-schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// a1 and a2 mirror the block-theme and classic-theme profiles the importer produces.
var (
	profileA1 = Profile{
		Theme:       "Example Block",
		Colors:      Colors{Primary: "#1e6fd9", Accent: "#f59e0b", Text: "#1f2937", Background: "#ffffff"},
		HeadingFont: Font{Family: "Merriweather", Provider: "google"}, BodyFont: Font{Family: "Inter", Provider: "google"},
		ContainerPx: 1200,
	}
	profileA2 = Profile{
		Theme: "GeneratePress", Header: "centered", FooterColumns: 4, Sidebar: true, Dark: true,
		Colors:      Colors{Primary: "#1e6fd9", HeaderBG: "#111111", FooterBG: "#222222"},
		BodyFont:    Font{Family: "Proxima Nova", Provider: "adobe"},
		ContainerPx: 1400, ButtonRadiusPx: 0, ButtonRadiusSet: true,
	}
	profileHostile = Profile{
		Header: "<script>", FooterColumns: 9, ContainerPx: -5, ButtonRadiusPx: 500, ButtonRadiusSet: true,
		Colors:      Colors{Primary: "red", Accent: "#12345", Text: "url(x)", Background: "rgba(1,2,3,0.2)"},
		HeadingFont: Font{Family: `"; drop table`, Provider: "evil"}, BodyFont: Font{Family: strings.Repeat("x", 5000)},
	}
)

func TestMapValidatesAgainstTheContractSchema(t *testing.T) {
	sch, err := pluginhost.CompileSchema(schemaFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]Profile{"empty": {}, "a1": profileA1, "a2": profileA2, "hostile": profileHostile} {
		m, _ := Map(p)
		if len(m) != len(Contract()) {
			t.Errorf("%s: %d values, want one per contract key", name, len(m))
		}
		raw, err := jsonx.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if errs := pluginhost.Validate(sch, raw); len(errs) != 0 {
			t.Errorf("%s: %+v\n%s", name, errs, raw)
		}
	}
}

func TestMapValues(t *testing.T) {
	m, notes := Map(profileA1)
	want := map[string]any{
		"color_primary": "#1e6fd9", "color_accent": "#f59e0b", "color_text": "#1f2937", "color_background": "#ffffff",
		"color_header_bg": "", "font_heading": "merriweather", "font_body": "inter", "container_width": "normal",
		"color_mode": "light", "header_layout": "logo-left", "footer_columns": 3, "button_radius": "soft",
		"blog_sidebar": false, "density": "comfortable",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
	if len(notes) != 0 {
		t.Errorf("notes for exact fonts: %v", notes)
	}

	m, notes = Map(profileA2)
	for k, v := range map[string]any{
		"color_mode": "dark", "header_layout": "centered", "footer_columns": 4, "blog_sidebar": true,
		"font_body": "montserrat", "container_width": "wide", "button_radius": "square",
	} {
		if m[k] != v {
			t.Errorf("a2 %s = %v, want %v", k, m[k], v)
		}
	}
	if len(notes) != 1 || notes[0] != `"Proxima Nova" (Adobe Fonts) approximated as Montserrat` {
		t.Errorf("a2 notes = %q", notes)
	}

	m, notes = Map(profileHostile)
	if m["footer_columns"] != 4 || m["button_radius"] != "round" || m["header_layout"] != "logo-left" ||
		m["color_primary"] != "" || m["color_background"] != "" || m["container_width"] != "normal" {
		t.Errorf("hostile mapped to %v", m)
	}
	if !slices.ContainsFunc(notes, func(s string) bool { return strings.Contains(s, "9 footer columns") }) {
		t.Errorf("no clamp note: %q", notes)
	}
}

func TestMergeKeepsOtherSettings(t *testing.T) {
	got := Merge(map[string]any{"extra": 1, "color_primary": "#000000"}, map[string]any{"color_primary": "#1e6fd9"})
	if got["extra"] != 1 || got["color_primary"] != "#1e6fd9" {
		t.Fatalf("Merge = %v", got)
	}
}

func TestEveryTransformKnown(t *testing.T) {
	// Map panics on a transform it does not know, so mapping a full profile proves them all.
	if _, _ = Map(profileA2); len(Contract()) != 15 {
		t.Fatalf("contract has %d keys, want 15", len(Contract()))
	}
}

func TestSupports(t *testing.T) {
	if !Supports(schemaFixture(t)) {
		t.Error("the contract fixture must be supported")
	}
	if Supports([]byte(`{"properties":{"accent":{}}}`)) {
		t.Error("a schema without the contract keys must not be supported")
	}
	if Supports([]byte(`not json`)) || Supports(nil) {
		t.Error("garbage must not be supported")
	}
}

func TestContractMatchesTheSchemaFixture(t *testing.T) {
	var s struct {
		Properties map[string]struct {
			Type    string   `json:"type"`
			Enum    []string `json:"enum"`
			Pattern string   `json:"pattern"`
			Min     *int     `json:"minimum"`
			Max     *int     `json:"maximum"`
		} `json:"properties"`
	}
	if err := jsonx.Unmarshal(schemaFixture(t), &s, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, k := range Contract() {
		keys[k.Key] = true
		p, ok := s.Properties[k.Key]
		if !ok {
			t.Errorf("%s is missing from the schema", k.Key)
			continue
		}
		if p.Type != k.Type || !slices.Equal(p.Enum, k.Enum) || p.Pattern != k.Pattern {
			t.Errorf("%s differs: schema %+v, contract %+v", k.Key, p, k)
		}
		if k.Type == "integer" && (p.Min == nil || *p.Min != k.Min || p.Max == nil || *p.Max != k.Max) {
			t.Errorf("%s range differs", k.Key)
		}
		if strings.HasPrefix(k.Key, "font_") && !slices.Equal(k.Enum, ContractFonts) {
			t.Errorf("%s enum differs from ContractFonts", k.Key)
		}
	}
	for name := range s.Properties {
		if !keys[name] {
			t.Errorf("%s is in the schema but not in the contract", name)
		}
	}
}

func TestStarter(t *testing.T) {
	if name, title := Starter(); name != "ikigai" || title != "Starter" {
		t.Fatalf("Starter() = %q, %q", name, title)
	}
}

func TestMapDetectedLeavesOutWhatTheProfileLacks(t *testing.T) {
	got, _ := MapDetected(Profile{Colors: Colors{Primary: "#1e6fd9"}, FooterColumns: 2})
	if len(got) != 2 || got["color_primary"] != "#1e6fd9" || got["footer_columns"] != 2 {
		t.Errorf("MapDetected = %v", got)
	}
	if empty, _ := MapDetected(Profile{}); len(empty) != 0 {
		t.Errorf("an empty profile detects nothing: %v", empty)
	}
}
