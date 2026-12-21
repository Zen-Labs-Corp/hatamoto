package wpimport

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/menu"
)

// WordPress leaves a page menu item's own title empty and shows the page title:
// the imported item takes that title instead of rendering an empty link.
func TestMenuItemLabelFromTarget(t *testing.T) {
	page := &entity.Entity{ID: uuid.New(), Name: "Contact Us"}
	r := &Runner{infos: map[string]*entInfo{"64": {ent: page}}, hosts: map[string]bool{"example.com": true}}
	cases := []struct {
		name string
		it   MenuItem
		want string
	}{
		{"empty title takes the page title", MenuItem{ID: "1", Type: "post_type", ObjectID: "64"}, "Contact Us"},
		{"blank title too", MenuItem{ID: "2", Title: "  ", Type: "post_type", ObjectID: "64"}, "Contact Us"},
		{"own title wins", MenuItem{ID: "3", Title: "Get in touch", Type: "post_type", ObjectID: "64"}, "Get in touch"},
		{"custom link keeps its title", MenuItem{ID: "4", Title: "Blog", Type: "custom", URL: "https://example.com/blog/"}, "Blog"},
	}
	for _, c := range cases {
		ri, ok := r.menuItem(context.Background(), c.it)
		if !ok {
			t.Fatalf("%s: item left out", c.name)
		}
		if ri.Label != c.want {
			t.Errorf("%s: label %q, want %q", c.name, ri.Label, c.want)
		}
		if c.it.Type == "post_type" && (ri.LinkType != menu.LinkTypeEntity || ri.EntityID == nil || *ri.EntityID != page.ID) {
			t.Errorf("%s: not linked to the page: %+v", c.name, ri)
		}
	}
}

// A parent item with no link, or "#", only opens its submenu in WordPress: it
// is imported as plain text, not as a link to the home page.
func TestMenuItemWithoutLinkIsAHeading(t *testing.T) {
	r := &Runner{hosts: map[string]bool{"example.com": true}}
	for _, u := range []string{"", "#", " # "} {
		ri, ok := r.menuItem(context.Background(), MenuItem{ID: "9", Title: "About", Type: "custom", URL: u})
		if !ok || ri.LinkType != menu.LinkTypeNone || ri.URL != nil || ri.Label != "About" {
			t.Errorf("URL %q: ok=%v %+v, want a plain-text item", u, ok, ri)
		}
	}
	ri, ok := r.menuItem(context.Background(), MenuItem{ID: "10", Title: "Team", Type: "custom", URL: "#team"})
	if !ok || ri.LinkType == menu.LinkTypeNone || ri.URL == nil || *ri.URL != "#team" {
		t.Errorf("an anchor link stays a link: ok=%v %+v", ok, ri)
	}
}
