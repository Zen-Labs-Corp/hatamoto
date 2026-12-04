package wpimport

import (
	"os"
	"strings"
	"testing"
)

func TestParseWXRWPFormsItems(t *testing.T) {
	f, err := os.Open("testdata/forms/wpforms.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := ParseWXR(f, WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Forms) != 1 {
		t.Fatalf("Forms = %d, want 1", len(d.Forms))
	}
	sf := d.Forms[0]
	if sf.Plugin != PluginWPForms || sf.Via != ViaWXR || sf.ID != "12" || len(sf.Mapped.Fields) == 0 {
		t.Errorf("form = %+v", sf)
	}
	if len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], "WPForms") {
		t.Errorf("Warnings = %v, want one WPForms warning", d.Warnings)
	}
	for _, it := range d.Items {
		if it.Type == PluginWPForms {
			t.Errorf("a wpforms item was imported as content: %+v", it.ID)
		}
	}
	if len(d.Items) != 1 {
		t.Errorf("Items = %d, want 1 (the page)", len(d.Items))
	}
}
