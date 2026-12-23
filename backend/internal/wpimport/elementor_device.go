package wpimport

import (
	"slices"

	"hatamoto.dev/core/internal/builder"
)

// Elementor's Responsive settings hide an element per device. Sites keep one
// banner for desktops and another for phones this way; without them both show.

// elHidden reads the devices e is hidden on. Elementor's extra breakpoints
// (laptop, widescreen, tablet_extra, mobile_extra) lie between the three the
// builder has and are left out.
func elHidden(set map[string]any) (desktop, tablet, phone bool) {
	return setStr(set, "hide_desktop") != "", setStr(set, "hide_tablet") != "", setStr(set, "hide_mobile") != ""
}

// elShown drops the elements hidden on every device, with all they hold.
func elShown(els []elElement) []elElement {
	out := make([]elElement, 0, len(els))
	for _, e := range els {
		if desktop, tablet, phone := elHidden(e.Settings); desktop && tablet && phone {
			continue
		}
		e.Elements = elShown(e.Elements)
		out = append(out, e)
	}
	return out
}

// elDeviceOnly counts the elements shown on some devices but not all, for the
// import report. One inside another counts once (the outer one).
func elDeviceOnly(els []elElement) int {
	n := 0
	for _, e := range els {
		if desktop, tablet, phone := elHidden(e.Settings); desktop || tablet || phone {
			n++
			continue
		}
		n += elDeviceOnly(e.Elements)
	}
	return n
}

// elHideOn hides nodes on the devices of set. A narrower breakpoint inherits
// the wider one, so what is hidden on desktop gets its own display back below.
func elHideOn(set map[string]any, nodes []*builder.Node) []*builder.Node {
	desktop, tablet, phone := elHidden(set)
	if !desktop && !tablet && !phone {
		return nodes
	}
	for _, n := range nodes {
		s := make(map[string]map[string]string, len(n.S)+1) // nodes of one widget may share a style map
		for bp, v := range n.S {
			s[bp] = cloneStyle(v)
		}
		put := func(bp string, hidden bool) {
			if s[bp] == nil {
				s[bp] = map[string]string{}
			}
			s[bp]["display"] = "none"
			if !hidden {
				s[bp]["display"] = elDisplay(n)
			}
		}
		if desktop {
			put("base", true)
		}
		if tablet != desktop {
			put("md", tablet)
		}
		if phone != tablet {
			put("sm", phone)
		}
		n.S = s
	}
	return nodes
}

// elDisplay is the CSS display n has when it is shown.
func elDisplay(n *builder.Node) string {
	if n.T == "container" && n.P["layout"] == "grid" {
		return "grid"
	}
	for _, k := range builder.Kinds() {
		if k.Kind == n.T && k.Display != "" {
			return k.Display
		}
	}
	return "block"
}

// elRowOnPhones gives a row container its phone layout. Below 768px Elementor
// makes every container as wide as its parent and lets rows wrap, so boxes
// stand one under the other and small widgets flow on. Kept as a row, the
// content ran out of the screen. What the owner set for phones wins.
func elRowOnPhones(e elElement, st map[string]map[string]string) {
	sm := map[string]string{}
	if d := setStr(e.Settings, "flex_direction_tablet"); slices.Contains(elDirections, d) {
		if st["md"] == nil {
			st["md"] = map[string]string{}
		}
		st["md"]["dir"] = d
	}
	switch d := setStr(e.Settings, "flex_direction_mobile"); {
	case slices.Contains(elDirections, d):
		sm["dir"] = d
	case slices.ContainsFunc(e.Elements, func(k elElement) bool { return k.ElType != "widget" }):
		sm["dir"] = "column"
	}
	if d := sm["dir"]; (d == "" || d == "row" || d == "row-reverse") && setStr(e.Settings, "flex_wrap_mobile") != "nowrap" {
		sm["wrap"] = "wrap"
	}
	if len(sm) == 0 {
		return
	}
	if st["sm"] == nil {
		st["sm"] = map[string]string{}
	}
	for k, v := range sm {
		st["sm"][k] = v
	}
}

// elShrinkImages lets images in a row get narrower than their file, as they do
// in Elementor; a flex item does not by itself, and a row of logos ran out of
// the screen.
func elShrinkImages(kids []*builder.Node) {
	for _, n := range kids {
		if n.T != "image" {
			continue
		}
		base := cloneStyle(n.S["base"])
		base["minw"] = "0"
		delete(base, "as") // a sized image's centring: in a row align-self is vertical
		s := map[string]map[string]string{"base": base}
		for bp, v := range n.S {
			if bp != "base" {
				s[bp] = v
			}
		}
		n.S = s
	}
}

var elDirections = []string{"row", "column", "row-reverse", "column-reverse"}
