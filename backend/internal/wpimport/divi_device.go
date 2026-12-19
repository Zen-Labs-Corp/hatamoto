package wpimport

import (
	"strings"

	"hatamoto.dev/core/internal/builder"
)

// diviHidden reads disabled_on, the devices the owner hid a module on. Divi
// stores it as "phone|tablet|desktop" with "on" for each hidden one.
func diviHidden(n *diviNode) (phone, tablet, desktop bool) {
	parts := strings.Split(n.Attrs["disabled_on"], "|")
	on := func(i int) bool { return i < len(parts) && strings.TrimSpace(parts[i]) == "on" }
	return on(0), on(1), on(2)
}

// diviSomeDevices reports whether n is hidden on at least one device.
func diviSomeDevices(n *diviNode) bool {
	phone, tablet, desktop := diviHidden(n)
	return phone || tablet || desktop
}

// diviHideOn hides the nodes of n on the devices the owner hid it on. Sites
// keep one section for phones and another for desktop this way; without it
// both show. A narrower breakpoint inherits the wider one, so a module hidden
// on desktop only gets its own display back below it.
func diviHideOn(n *diviNode, nodes []*builder.Node) []*builder.Node {
	phone, tablet, desktop := diviHidden(n)
	if !phone && !tablet && !desktop {
		return nodes
	}
	for _, x := range nodes {
		set := func(bp string, hidden bool) {
			v := "none"
			if !hidden {
				v = diviDisplay(x)
			}
			if x.S == nil {
				x.S = map[string]map[string]string{}
			}
			if x.S[bp] == nil {
				x.S[bp] = map[string]string{}
			}
			x.S[bp]["display"] = v
		}
		if desktop {
			set("base", true)
		}
		if tablet != desktop {
			set("md", tablet)
		}
		if phone != tablet {
			set("sm", phone)
		}
	}
	return nodes
}

// diviDisplay is the CSS display a shown x has.
func diviDisplay(x *builder.Node) string {
	if x.T == "container" && x.P["layout"] == "grid" {
		return "grid"
	}
	for _, k := range builder.Kinds() {
		if k.Kind == x.T && k.Display != "" {
			return k.Display
		}
	}
	return "block"
}
