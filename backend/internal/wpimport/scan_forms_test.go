package wpimport

import (
	"strings"
	"testing"
)

func TestScanFormSources(t *testing.T) {
	d := &Dump{
		Detect: Detection{Namespaces: []string{"contact-form-7/v1", "gf/v2", "wpforms/v1"}},
		Forms: []SourceForm{
			{Plugin: PluginCF7, Via: ViaREST, ID: "7", Hash: "a1b2c3d", Title: "Contact"},
			{Plugin: PluginCF7, Via: ViaREST, ID: "8", Title: "Quote"},
		},
		FormNeedsExport: []string{PluginGF},
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Content: `[contact-form-7 id="7"] [contact-form-7 id="8"]`},
			{ID: "2", Type: "page", Status: "publish", Content: `[wpforms id="12"]`},
		},
	}
	r := Scan(d, "test")
	want := []FormSource{
		{Plugin: PluginCF7, Count: 2, Via: ViaREST},
		{Plugin: PluginGF, Count: 0, Via: ViaExport},
		{Plugin: PluginWPForms, Count: 1, Via: ViaExport},
	}
	if len(r.FormSources) != len(want) {
		t.Fatalf("FormSources = %+v, want %+v", r.FormSources, want)
	}
	for i, w := range want {
		if r.FormSources[i] != w {
			t.Errorf("FormSources[%d] = %+v, want %+v", i, r.FormSources[i], w)
		}
	}
	if r.FormsImported != 2 {
		t.Errorf("FormsImported = %d, want the two Contact Form 7 shortcodes", r.FormsImported)
	}
	for _, f := range r.Forms {
		if f == "Contact Form 7" {
			t.Errorf("Forms = %v lists a plugin whose forms are imported", r.Forms)
		}
	}
	if s := r.Summary(); strings.Contains(s, "Contact Form 7 shortcodes") {
		t.Errorf("summary names one plugin:\n%s", s)
	}
}

func TestScanGravityShortcodesAreReplacedWhenTheFormIsKnown(t *testing.T) {
	d := &Dump{
		Forms: []SourceForm{{Plugin: PluginGF, Via: ViaWXR, ID: "3", Title: "Quote"}},
		Items: []Item{{ID: "1", Type: "page", Status: "publish", Content: `<p>[gravityform id="3"]</p>`}},
	}
	r := Scan(d, "test")
	if r.FormsImported != 1 || len(r.Forms) != 0 || r.Fidelity.High != 1 {
		t.Errorf("report = %+v", r)
	}
	if len(r.FormSources) != 1 || r.FormSources[0].Via != ViaWXR {
		t.Errorf("FormSources = %+v", r.FormSources)
	}
}
