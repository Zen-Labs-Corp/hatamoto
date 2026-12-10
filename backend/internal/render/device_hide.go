package render

import (
	"bytes"
	"html/template"
)

// hm-hide-desktop and hm-hide-mobile are a public contract (docs/THEMES.md):
// imported rows shown on one device only carry them, and core ships their rules
// on every theme, so a theme needs no CSS of its own. The phone breakpoint is
// the builder's (640px); the desktop query is the exact
// complement of the phone one, so no width (fractional ones included) falls in a
// gap or in both.
const (
	hideDesktopClass = "hm-hide-desktop"
	hideMobileClass  = "hm-hide-mobile"
	hideDesktopRule  = "@media not all and (max-width:640px){.hm-hide-desktop{display:none!important}}"
	hideMobileRule   = "@media (max-width:640px){.hm-hide-mobile{display:none!important}}"
)

var hmHidePrefix = []byte("hm-hide-")

// deviceHideHead returns the <style> for the device classes the rendered page
// uses, or "" when it uses none. A page without them costs one byte search and
// no allocation.
func deviceHideHead(page []byte) template.HTML {
	if !bytes.Contains(page, hmHidePrefix) {
		return ""
	}
	var rules string
	if bytes.Contains(page, []byte(hideDesktopClass)) {
		rules += hideDesktopRule
	}
	if bytes.Contains(page, []byte(hideMobileClass)) {
		rules += hideMobileRule
	}
	if rules == "" {
		return ""
	}
	return template.HTML("<style>" + rules + "</style>") // #nosec G203 -- constant CSS
}
