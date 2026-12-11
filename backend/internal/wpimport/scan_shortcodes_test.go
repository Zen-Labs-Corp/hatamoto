package wpimport

import (
	"hatamoto.dev/core/internal/jsonx"
	"strings"
	"testing"
)

func TestScanShortcodesConvertedVsRemoved(t *testing.T) {
	d := &Dump{RawBodies: true, Items: []Item{
		{ID: "1", Type: "page", Status: "publish", Title: "A", Content: `[vc_custom_heading text="A"][/vc_custom_heading][vc_foo]x[/vc_foo]`},
	}}
	r := Scan(d, "test")
	if r.ShortcodesConverted["vc_custom_heading"] != 1 || len(r.ShortcodesConverted) != 1 {
		t.Errorf("converted = %v", r.ShortcodesConverted)
	}
	if r.Shortcodes["vc_foo"] != 1 || len(r.Shortcodes) != 1 {
		t.Errorf("removed = %v", r.Shortcodes)
	}
	sum := r.Summary()
	for _, want := range []string{"Shortcodes (converted): [vc_custom_heading] x1", "Shortcodes (removed): [vc_foo] x1"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary lacks %q:\n%s", want, sum)
		}
	}
	if strings.Index(sum, "(converted)") > strings.Index(sum, "(removed)") {
		t.Error("converted line must come before removed")
	}
	js, err := jsonx.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"shortcodes_converted":{"vc_custom_heading":1}`, `"shortcodes":{"vc_foo":1}`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("json lacks %s: %s", want, js)
		}
	}
}

func TestScanShortcodesOnlyConverted(t *testing.T) {
	d := &Dump{RawBodies: true, Items: []Item{
		{ID: "1", Type: "page", Status: "publish", Title: "A", Content: `[vc_custom_heading text="A"][/vc_custom_heading]`},
	}}
	r := Scan(d, "test")
	sum := r.Summary()
	if !strings.Contains(sum, "Shortcodes (converted)") || strings.Contains(sum, "removed") {
		t.Errorf("summary:\n%s", sum)
	}
	if js, _ := jsonx.Marshal(r); strings.Contains(string(js), `"shortcodes":`) {
		t.Errorf("removed map should be omitted: %s", js)
	}
}

func TestScanConvertedOnlyShortcodesAreFullFidelity(t *testing.T) {
	d := &Dump{RawBodies: true, Items: []Item{
		{ID: "1", Type: "page", Status: "publish", Title: "A",
			Content: "Intro\n\n[caption id=\"a\"]<img src=\"/x.png\" alt=\"\"> A caption[/caption]\n\n[embed]https://www.youtube.com/watch?v=abc[/embed]"},
	}}
	r := Scan(d, "test")
	if r.Fidelity.High != 1 || r.Fidelity.Medium != 0 || r.Fidelity.Low != 0 || r.Fidelity.Percent != 100 {
		t.Errorf("fidelity = %+v", r.Fidelity)
	}
	if len(r.LowFidelity) != 0 {
		t.Errorf("notes = %v", r.LowFidelity)
	}
	if len(r.Shortcodes) != 0 {
		t.Errorf("removed = %v", r.Shortcodes)
	}
	if r.ShortcodesConverted["caption"] != 1 || r.ShortcodesConverted["embed"] != 1 || len(r.ShortcodesConverted) != 2 {
		t.Errorf("converted = %v", r.ShortcodesConverted)
	}
}
