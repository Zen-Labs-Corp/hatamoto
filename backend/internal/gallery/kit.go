package gallery

import (
	"fmt"
	"net/http"
)

// KitLedgerKey is the ledger theme key of a kit. The ledger has no kind column, so kit rows use
// kit-<name>, which fits the column's name check.
func KitLedgerKey(kit string) string { return "kit-" + kit }

// KitPage is one page a kit declares, with the public path it is served at.
type KitPage struct {
	Slug, Name, Path string
	// Home marks the page the kit sets as the homepage; it is probed at "/".
	Home bool
}

// KitProbes builds one probe per declared page plus the 404 probe. The second result holds one
// failure reason for each page that has no public path.
func KitProbes(pages []KitPage) ([]Probe, []string) {
	var probes []Probe
	var reasons []string
	for _, p := range pages {
		kind := Kind("page:" + p.Slug)
		switch {
		case p.Home:
			probes = append(probes, Probe{Kind: kind, Path: "/", Status: http.StatusOK})
		case p.Path == "":
			reasons = append(reasons, fmt.Sprintf("%s: no public path", kind))
		default:
			probes = append(probes, Probe{Kind: kind, Path: p.Path, Status: http.StatusOK, Want: p.Name})
		}
	}
	probes = append(probes, Probe{Kind: KindNotFound, Path: "/404.html", Status: http.StatusNotFound})
	return probes, reasons
}
