package wpimport

import (
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestDiviSource(t *testing.T) {
	tests := []struct {
		name     string
		it       Item
		rawBody  bool
		wantBody string
		wantRaw  bool
		wantOK   bool
	}{
		{"content", Item{Content: "[et_pb_section]a[/et_pb_section]"}, true, "[et_pb_section]a[/et_pb_section]", true, true},
		{"rendered content", Item{Content: "[et_pb_text]a[/et_pb_text]"}, false, "[et_pb_text]a[/et_pb_text]", false, true},
		{"raw when content is expanded", Item{Content: "<p>a</p>", Raw: "[et_pb_text]a[/et_pb_text]"}, false, "[et_pb_text]a[/et_pb_text]", true, true},
		{"none", Item{Content: "<p>a</p>", Raw: "plain"}, false, "", false, false},
	}
	for _, tt := range tests {
		body, raw, ok := diviSource(&tt.it, tt.rawBody)
		if body != tt.wantBody || raw != tt.wantRaw || ok != tt.wantOK {
			t.Errorf("%s: got (%q, %v, %v)", tt.name, body, raw, ok)
		}
	}
}

func TestDiviEligibleSchema(t *testing.T) {
	for _, tt := range []struct {
		name string
		sc   *entity.EntitySchema
		want bool
	}{
		{"nil", nil, false},
		{"page", &entity.EntitySchema{Slug: "page"}, true},
		{"post", &entity.EntitySchema{Slug: "post"}, false},
		{"person", &entity.EntitySchema{Slug: "person"}, false},
		{"post editor setting", &entity.EntitySchema{Slug: "news", Settings: []byte(`{"editor":"post"}`), Schema: []byte(`{"properties":{"page_sections":{}}}`)}, false},
		{"custom with sections", &entity.EntitySchema{Slug: "landing", Schema: []byte(`{"properties":{"page_sections":{"type":"array"}}}`)}, true},
		{"custom without sections", &entity.EntitySchema{Slug: "event", Schema: []byte(`{"properties":{"title":{}}}`)}, false},
	} {
		if got := diviEligibleSchema(tt.sc); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

func TestScanDiviClassification(t *testing.T) {
	d := &Dump{
		RawBodies: true,
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Title: "Layout", Content: `[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>Hi</p>[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`},
			{ID: "2", Type: "page", Status: "publish", Title: "Dropped", Content: `[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>Hi</p>[/et_pb_text][unknown_code a="1"][/et_pb_column][/et_pb_row][/et_pb_section]`},
		},
	}
	r := Scan(d, "test")
	if f := r.Fidelity; f.Medium != 1 || f.Low != 1 {
		t.Errorf("Fidelity = %+v", f)
	}
	reason := map[string]string{}
	for _, n := range r.LowFidelity {
		reason[n.ID] = n.Reason
	}
	if reason["1"] != diviReason {
		t.Errorf("reason 1 = %q", reason["1"])
	}
	if len(r.PageBuilders) != 1 || r.PageBuilders[0] != "Divi" {
		t.Errorf("PageBuilders = %v", r.PageBuilders)
	}
}
