package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/render"
)

// TestRenderPrefillNotShared pins that a prefilled form is never served from
// the page cache to another visitor: query requests are not cached, so each
// request renders its own value.
func TestRenderPrefillNotShared(t *testing.T) {
	srv, _ := newTypesServer(t, &form.Form{Name: "Enquire", Fields: []form.FormField{
		{ID: "d", Type: form.FieldTypeDate, Name: "date", Label: "Date", Position: 1,
			Prefill: &form.PrefillSpec{Param: "date"}},
	}})
	f := newRenderFixture(t)
	f.next = okPage("Enquire")
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v := pageViewFromRoute(rr, "https://x.io", requestPath(r))
		v.Site = render.SiteView{Name: "Fixture Site"}
		v.Params = r.URL.Query()
		v.Sections = []render.Section{{Type: "contact_form", Content: map[string]any{"form_slug": "t"}}}
		v.Forms = srv.formsForSections(ctx, v.Sections, v.Params)
		return v, nil
	}

	a := f.get("/enquire?date=2027-05-01").Body.String()
	b := f.get("/enquire?date=2027-06-02").Body.String()
	if len(f.cache.sets) != 0 {
		t.Errorf("prefilled request cached: %v", f.cache.sets)
	}
	c := f.get("/enquire").Body.String()

	if !strings.Contains(a, `value="2027-05-01"`) || strings.Contains(a, "2027-06-02") {
		t.Errorf("first visitor does not see only their own value")
	}
	if !strings.Contains(b, `value="2027-06-02"`) || strings.Contains(b, "2027-05-01") {
		t.Errorf("second visitor does not see only their own value")
	}
	if !strings.Contains(c, `type="date"`) || strings.Contains(c, "2027-0") {
		t.Errorf("query-less request carries a prefilled value")
	}
}
