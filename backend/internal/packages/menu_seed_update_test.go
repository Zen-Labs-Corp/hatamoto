package packages

import (
	"slices"
	"testing"

	"hatamoto.dev/core/internal/menu"
)

func TestNewDeclLocations(t *testing.T) {
	t.Parallel()
	items := []menu.DeclItem{{Label: "A", URL: "/a"}}
	prev := []menu.DeclLocation{
		{Name: "follow", Default: items}, // had defaults: an update never re-seeds it
		{Name: "topbar"},                 // declared empty
		{Name: "aside"},                  // declared empty, still empty
	}
	next := []menu.DeclLocation{
		{Name: "follow", Default: items},
		{Name: "topbar", Default: items},
		{Name: "aside"},
		{Name: "legal", Default: items}, // new
	}
	var got []string
	for _, l := range newDeclLocations(prev, next) {
		got = append(got, l.Name)
	}
	if want := []string{"topbar", "legal"}; !slices.Equal(got, want) {
		t.Errorf("newDeclLocations = %v, want %v", got, want)
	}
}
