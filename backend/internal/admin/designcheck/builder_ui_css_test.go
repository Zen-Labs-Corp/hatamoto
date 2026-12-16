package designcheck

import (
	"regexp"
	"strings"
	"testing"
)

// builderui.css is the builder chrome layer: the icon rail, the panel header and the canvas dock. Interactive classes
// keep a visible focus ring and a forced-colors cue, the dock sits in the canvas grid column, motion respects the
// reduced-motion preference, and (like the other editor sheets) nothing is uppercased.
func TestBuilderUICSS(t *testing.T) {
	t.Parallel()

	css := adminAsset(t, "css", "pages", "builderui.css")

	if !strings.Contains(css, ".hm-bs__rtab:focus-visible") {
		t.Error("the rail tab needs a :focus-visible rule")
	}
	if !regexp.MustCompile(`@media \(forced-colors: active\)[^\n]*\.hm-bs__rtab`).MatchString(css) {
		t.Error("the rail tab needs a forced-colors rule")
	}
	desk := regexp.MustCompile(`@media \(min-width: 960px\) \{ \.hm-bs__cdock \{([^}]*)\}`).FindStringSubmatch(css)
	if desk == nil || !strings.Contains(desk[1], "grid-column: 4") || !strings.Contains(desk[1], "align-self: end") {
		t.Errorf("on desktop the canvas dock sits in grid column 4, at the bottom of the canvas cell: %v", desk)
	}
	if !strings.Contains(css, "@media (prefers-reduced-motion: reduce)") {
		t.Error("the rail tab transition needs a prefers-reduced-motion rule")
	}
	if strings.Contains(css, "text-transform") {
		t.Error("text-transform is not used in the editors; captions are sentence case")
	}
}
