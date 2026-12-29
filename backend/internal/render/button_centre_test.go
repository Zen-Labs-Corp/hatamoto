package render

import (
	"io/fs"
	"strings"
	"testing"
)

// cssDecls is the cascade of the plain rules in css whose selector list has
// exactly "."+class, in source order: later declarations win.
func cssDecls(css, class string, into map[string]string) {
	for _, rule := range strings.Split(minifyCSS(css), "}") {
		sel, body, ok := strings.Cut(rule, "{")
		if !ok || strings.HasPrefix(strings.TrimSpace(sel), "@") {
			continue
		}
		match := false
		for _, s := range strings.Split(sel, ",") {
			match = match || strings.TrimSpace(s) == "."+class
		}
		if !match {
			continue
		}
		for _, d := range strings.Split(body, ";") {
			if k, v, ok := strings.Cut(d, ":"); ok {
				into[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
}

// A builder button is <a class="hm-btn hm-w-btn">: the theme's pill rule, then
// the builder's sheet, which loads after it. Whatever display wins, the label
// must sit in the middle of the pill, not at its top edge.
func TestBuilderButtonTextCentredInThemePill(t *testing.T) {
	theme, err := fs.ReadFile(DefaultFS(), "assets/css/base.css")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	cssDecls(string(theme), "hm-btn", got)
	if got["min-height"] == "" && got["height"] == "" {
		t.Fatalf("the default theme's .hm-btn has no height: %v", got)
	}
	cssDecls(BaseCSS, "hm-w-btn", got)
	switch d := got["display"]; d {
	case "flex", "inline-flex", "grid", "inline-grid":
		if got["align-items"] != "center" {
			t.Errorf("display %s without align-items:center: %v", d, got)
		}
	case "block", "inline-block":
		if got["align-content"] != "center" {
			t.Errorf("display %s: the label sits at the top of the %s pill without align-content:center: %v", d, got["min-height"], got)
		}
	default:
		t.Errorf("unexpected display %q", d)
	}
	if got["text-align"] != "center" {
		t.Errorf("a button wider than its label must centre it, text-align = %q", got["text-align"])
	}
}
