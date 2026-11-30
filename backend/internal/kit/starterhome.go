package kit

import (
	"reflect"

	"hatamoto.dev/core/internal/admin/starter"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/firstboot"
	"hatamoto.dev/core/internal/jsonx"
)

// starterDocs lists every first-boot home page ever shipped, as builders of the
// page_doc for a site name. A stored seed is the doc of the version that first
// booted the install, so a reworded firstboot.HomeDoc must keep its previous
// version here (see TestCurrentStarterDocIsPinned), or older installs' unedited
// home pages would count as edited.
var starterDocs = []func(siteName string) *builder.Doc{
	firstboot.HomeDoc,
}

// untouchedStarter reports a page that is still the first-boot home word for
// word: the seed's section IDs (starter.IsSeed) and a page_doc equal to the one
// first boot writes for the page's name (its headline is the site name). Any
// edited text, image or setting makes it the owner's page. The old one-section
// legacy seed has no doc to compare, so it counts as edited.
func untouchedStarter(e *entity.Entity) bool {
	if !starter.IsSeed(e) {
		return false
	}
	var attrs struct {
		Doc any `json:"page_doc"`
	}
	if jsonx.Unmarshal(e.Attributes, &attrs, jsonx.StoredLoose) != nil || attrs.Doc == nil {
		return false
	}
	for _, home := range starterDocs {
		raw, err := jsonx.Marshal(home(e.Name))
		if err != nil {
			continue
		}
		var want any
		if jsonx.Unmarshal(raw, &want) == nil && reflect.DeepEqual(attrs.Doc, want) {
			return true
		}
	}
	return false
}
