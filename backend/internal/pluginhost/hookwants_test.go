package pluginhost

import (
	"testing"

	"hatamoto.dev/sdk"
)

// A render.page filter that is scoped to other paths is not "wanted" on this
// one, so the chain's deadline is not divided by it.
func TestRenderPageWantsOnlyItsPaths(t *testing.T) {
	r := &Runtime{}
	scoped := r.hookWants(sdk.Manifest{Name: "a", PagePaths: []string{"/agenda"}}, sdk.RenderPage.Name)
	if !scoped(sdk.PageContext{Path: "/agenda"}) || scoped(sdk.PageContext{Path: "/about"}) {
		t.Fatal("a page_paths filter must want /agenda and not /about")
	}
	if !r.hookWants(sdk.Manifest{Name: "b"}, sdk.RenderPage.Name)(sdk.PageContext{Path: "/about"}) {
		t.Fatal("a site-wide filter wants every page")
	}
	if r.hookWants(sdk.Manifest{Name: "c"}, sdk.RenderHead.Name) != nil {
		t.Fatal("render.head has no check")
	}
}
