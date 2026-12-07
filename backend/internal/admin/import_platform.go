package admin

import (
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/platformimport"
)

const (
	platformUploadPath = "/settings/import/platforms"
	// platformBodyLimit bounds an upload of an export file and a little more.
	platformBodyLimit = platformimport.MaxFileBytes + 1<<20
	// platformFormLimit bounds the start and cancel forms.
	platformFormLimit = 64 << 10
)

// platformSourceDef is how an import source is named on screen.
type platformSourceDef struct{ Label string }

// platformSources are the sources the wizard takes, by importer name.
var platformSources = map[string]platformSourceDef{
	platformimport.SourceSubstack: {"Substack"},
	platformimport.SourceGhost:    {"Ghost"},
	platformimport.SourceFeed:     {"RSS or Atom feed"},
}

var platformSteps = []string{"Source", "Scan report", "Import", "URL check"}

func platformStepList(current int) []ui.Step {
	out := make([]ui.Step, len(platformSteps))
	for i, l := range platformSteps {
		out[i] = ui.Step{Label: l, Current: i == current, Done: i < current}
	}
	return out
}

// platformImportPath splits p (below the admin prefix) when it belongs to the
// platform import: the upload page gives source "" and rest ""; a registered
// source gives its name and what follows it ("", "/<id>", "/<id>/start", ...).
func platformImportPath(p, prefix string) (source, rest string, ok bool) {
	tail, found := strings.CutPrefix(p, prefix+"/settings/import/")
	if !found {
		return "", "", false
	}
	name, rest, _ := strings.Cut(tail, "/")
	if name == "platforms" {
		return "", rest, rest == ""
	}
	if _, reg := platformSources[name]; !reg {
		return "", "", false
	}
	if rest != "" {
		rest = "/" + rest
	}
	return name, rest, true
}
