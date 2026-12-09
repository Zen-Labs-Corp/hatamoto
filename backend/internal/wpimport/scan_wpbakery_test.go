package wpimport

import (
	"strconv"
	"strings"
	"testing"
)

func TestScanWPBakeryClassification(t *testing.T) {
	d := &Dump{
		RawBodies: true,
		Media:     []Media{{ID: "12", URL: "https://example.com/wp-content/uploads/a.jpg"}},
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Title: "Layout only", Content: `[vc_row][vc_column][vc_custom_heading text="Title"][vc_single_image image="12"][vc_empty_space][/vc_column][/vc_row]`},
			{ID: "2", Type: "page", Status: "publish", Title: "With form", Content: `[vc_row][vc_column][vc_column_text]Text [contact-form-7 id="1"][/vc_column_text][/vc_column][/vc_row]`},
			{ID: "3", Type: "page", Status: "publish", Title: "With slider", Content: `[vc_row][vc_column][vc_posts_slider count="3"][/vc_column][/vc_row]`},
			{ID: "4", Type: "page", Status: "publish", Title: "Missing image", Content: `[vc_row][vc_column][vc_single_image image="99"][/vc_column][/vc_row]`},
			{ID: "5", Type: "page", Status: "publish", Title: "Class only", Content: `<div class="vc_row wpb_row">text</div>`},
			{ID: "6", Type: "page", Status: "publish", Title: "Plain", Content: "Just text."},
		},
	}
	r := Scan(d, "test")
	if f := r.Fidelity; f.High != 1 || f.Medium != 1 || f.Low != 4 || f.Percent != 1*100/6 {
		t.Errorf("Fidelity = %+v", f)
	}
	reason := map[string]string{}
	for _, n := range r.LowFidelity {
		reason[n.ID] = n.Reason
	}
	if reason["1"] != "WPBakery: layout not kept, content converted" {
		t.Errorf("layout-only reason = %q", reason["1"])
	}
	for id, wants := range map[string][]string{
		"2": {"WPBakery: layout not kept, content converted", "form removed: Contact Form 7"},
		"3": {"WPBakery: layout not kept, content converted", "shortcodes removed: vc_posts_slider"},
		"4": {"WPBakery: layout not kept, content converted", "images not found in the media library: 99"},
		"5": {"page builder (WPBakery): layout is not kept, review the text"},
	} {
		for _, want := range wants {
			if !strings.Contains(reason[id], want) {
				t.Errorf("item %s: reason %q lacks %q", id, reason[id], want)
			}
		}
	}
	if _, ok := reason["6"]; ok {
		t.Error("a plain page must not be listed")
	}
	if len(r.PageBuilders) != 1 || r.PageBuilders[0] != "WPBakery" {
		t.Errorf("PageBuilders = %v", r.PageBuilders)
	}
}

func TestScanWPBakeryMissingImagesAreBounded(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		b.WriteString(`[vc_single_image image="` + strconv.Itoa(100+i) + `"]`)
	}
	b.WriteString("[vc_single_image image=\"x\x1b(2J\"][vc_single_image image=\"" + strings.Repeat("9", 21) + "\"]")
	r := Scan(&Dump{RawBodies: true, Items: []Item{{ID: "1", Type: "page", Status: "publish", Title: "Many", Content: b.String()}}}, "test")
	if len(r.LowFidelity) != 1 {
		t.Fatalf("LowFidelity = %+v", r.LowFidelity)
	}
	reason := r.LowFidelity[0].Reason
	if !strings.Contains(reason, "and 11 more") || strings.Contains(reason, "\x1b") || strings.Contains(reason, "999999") {
		t.Errorf("reason = %q", reason)
	}
}

func TestScanListsDeviceOnlyRows(t *testing.T) {
	d := &Dump{
		RawBodies: true,
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Title: "Device rows", Content: `[vc_row desktop_visibility="yes"][vc_column][vc_custom_heading text="Phone"][/vc_column][/vc_row]`},
			{ID: "2", Type: "page", Status: "publish", Title: "Rows and a form", Content: `[vc_row mobile_visibility="yes"][vc_column][vc_column_text]Text [contact-form-7 id="1"][/vc_column_text][/vc_column][/vc_row]`},
			{ID: "3", Type: "page", Status: "publish", Title: "Uncode", Content: `<div class="row-container desktop-hidden"><p>x</p></div>`},
		},
	}
	r := Scan(d, "test")
	reason := map[string]string{}
	for _, n := range r.LowFidelity {
		reason[n.ID] = n.Reason
	}
	if got, want := reason["1"], "WPBakery: layout not kept, content converted; "+deviceRowsReason; got != want {
		t.Errorf("device-only reason = %q, want %q", got, want)
	}
	if !strings.Contains(reason["2"], deviceRowsReason) || !strings.Contains(reason["2"], "form removed") {
		t.Errorf("rows and form reason = %q", reason["2"])
	}
	if !strings.Contains(reason["3"], deviceRowsReason) {
		t.Errorf("Uncode reason = %q", reason["3"])
	}
	if deviceRowsReason != "rows shown on one device only (kept, hidden by device)" {
		t.Errorf("reason wording changed: %q", deviceRowsReason)
	}
}
