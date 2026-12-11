package wpimport

import (
	"strings"
	"testing"
)

func TestConvertUncodeDeviceClasses(t *testing.T) {
	in := `<div class="vc_row row-container desktop-hidden"><p>D</p></div><div class="vc_row mobile-hidden"><p>M</p></div>`
	c := Convert(in, false)
	for _, want := range []string{`class="vc_row row-container desktop-hidden hm-hide-desktop"`, `class="vc_row mobile-hidden hm-hide-mobile"`} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("missing %s in %s", want, c.HTML)
		}
	}
	if c.DeviceRows != 2 {
		t.Errorf("DeviceRows = %d", c.DeviceRows)
	}
}

func TestConvertUncodeDeviceCountIsRowsOnly(t *testing.T) {
	in := `<div class="vc_row mobile-hidden"><div class="uncol desktop-hidden"><p>a</p></div></div>`
	c := Convert(in, false)
	if strings.Count(c.HTML, "hm-hide-") != 2 {
		t.Errorf("both elements keep their class: %s", c.HTML)
	}
	if c.DeviceRows != 1 {
		t.Errorf("DeviceRows = %d, want 1 (the column is not a row)", c.DeviceRows)
	}
}

func TestConvertUncodeDeviceClassesMatchWholeTokens(t *testing.T) {
	in := `<div class="my-desktop-hiddenx tablet-hidden"><p>a</p></div><div class="hm-hide-desktop desktop-hidden"><p>b</p></div>`
	c := Convert(in, false)
	if strings.Count(c.HTML, "hm-hide-desktop") != 1 || strings.Contains(c.HTML, "hm-hide-mobile") {
		t.Errorf("unexpected classes: %s", c.HTML)
	}
	if c.DeviceRows != 0 {
		t.Errorf("DeviceRows = %d", c.DeviceRows)
	}
}

func TestConvertUncodeDeviceOnlyColumnIsNotARow(t *testing.T) {
	c := Convert(`<div class="vc_row"><div class="uncol desktop-hidden"><p>a</p></div></div>`, false)
	if c.DeviceRows != 0 {
		t.Errorf("DeviceRows = %d, want 0: a hidden column is not a hidden row", c.DeviceRows)
	}
	if !strings.Contains(c.HTML, "hm-hide-desktop") {
		t.Errorf("class dropped: %s", c.HTML)
	}
}
