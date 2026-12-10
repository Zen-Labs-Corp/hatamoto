package entity

import (
	"reflect"
	"testing"
)

func TestSiteOrgProps(t *testing.T) {
	twelve := []any{"hiringOrganization", "organizer", "provider", "publisher", "author",
		"sponsor", "funder", "seller", "brand", "producer", "copyrightHolder"}
	tests := []struct {
		name string
		in   any
		want []string
	}{
		{"nil", nil, nil},
		{"string", "organizer", nil},
		{"mixed", []any{"organizer", 3, "bogus", "organizer", "provider"}, []string{"organizer", "provider"}},
		{"capped", twelve, []string{"hiringOrganization", "organizer", "provider", "publisher", "author", "sponsor", "funder", "seller"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := siteOrgProps(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestApplySiteOrgRefs(t *testing.T) {
	existing := map[string]any{"name": "Example Co"}
	doc := map[string]any{"provider": existing}
	applySiteOrgRefs(doc, []string{"provider", "organizer"}, "https://example.test")
	if !reflect.DeepEqual(doc["provider"], existing) {
		t.Fatalf("existing key replaced: %v", doc["provider"])
	}
	want := map[string]any{"@id": "https://example.test#organization"}
	if !reflect.DeepEqual(doc["organizer"], want) {
		t.Fatalf("organizer = %v, want %v", doc["organizer"], want)
	}
}
