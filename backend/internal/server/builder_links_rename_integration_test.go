//go:build integration

package server

import (
	"encoding/json/jsontext"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// A page whose builder layout links to another page in rich text (as an
// imported Elementor page does) follows that page's rename like a page body:
// the link resolves to the new path, not to the old one and its redirect.
func TestBuilderLayoutLinksFollowRename_Integration(t *testing.T) {
	r := newNestedRig(t)
	contact := r.page("contact", nil)
	body := r.page("about", nil)
	tour, err := r.svc.CreateEntity(r.ctx, nil, &entity.CreateEntityInput{SchemaID: r.pageSch, Name: "tour", Slug: "tour", Attributes: jsontext.Value(
		`{"page_doc":{"v":2,"nodes":[{"id":"sec","t":"container","p":{"tag":"section"},"c":[` +
			`{"id":"r1","t":"richtext","p":{"html":"<ul><li><a data-entity-id=\"` + contact.ID.String() + `\" href=\"/contact\">Ask about group bookings</a></li></ul>"}}]}]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.UpdateEntityStatus(r.ctx, tour.ID, nil, entity.StatusPublished); err != nil {
		t.Fatal(err)
	}
	renamed := "get-in-touch"
	if _, err := r.svc.UpdateEntity(r.ctx, contact.ID, nil, &entity.UpdateEntityInput{Slug: &renamed}); err != nil {
		t.Fatal(err)
	}
	res := r.expect("/tour", 200)
	v := pageViewFromRoute(res, "https://example.test", "/tour")
	if v.Doc == nil {
		t.Fatal("the tour page has no builder layout")
	}
	links := r.srv.entityLinkTargets(r.ctx, v)
	if got := links[contact.ID.String()]; got != "/get-in-touch" {
		t.Errorf("link to the renamed page resolves to %q, want /get-in-touch (all: %v)", got, links)
	}
	_ = body
}
