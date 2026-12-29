package wpimport

import "testing"

func TestLegacyWPDecision(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      SiteMode
		first, on bool
		turnOn    bool
		line      string
	}{
		{"first import into an empty site", ModeEmpty, true, false, true, legacyWPOnLine},
		{"re-sync after the owner turned it off", ModeEmpty, false, false, false, ""},
		{"already on", ModeEmpty, true, true, false, ""},
		{"site with content", ModeExisting, true, false, false, legacyWPExistingLine},
		{"site with content, already on", ModeExisting, true, true, false, ""},
	} {
		turnOn, line := legacyWPDecision(tc.mode, tc.first, tc.on)
		if turnOn != tc.turnOn || line != tc.line {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", tc.name, turnOn, line, tc.turnOn, tc.line)
		}
	}
}
