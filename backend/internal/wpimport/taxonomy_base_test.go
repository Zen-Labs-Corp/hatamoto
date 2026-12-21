package wpimport

import (
	"maps"
	"testing"
)

// A custom taxonomy takes the address base of its WordPress archives as its
// kind, so /product-category/bikes/ stays where it was instead of moving to
// /product_cat/bikes/ behind a redirect.
func TestTaxonomyKindsKeepWordPressBase(t *testing.T) {
	d := &Dump{Site: Site{URL: "https://shop.example"}, Terms: []Term{
		{Taxonomy: "product_cat", Slug: "bikes", Link: "https://shop.example/product-category/bikes/"},
		{Taxonomy: "product_cat", Slug: "road-bikes", ParentSlug: "bikes", Link: "https://shop.example/product-category/bikes/road-bikes/"},
		{Taxonomy: "product_cat", Slug: "parts", Link: "https://shop.example/product-category/parts/"},
		{Taxonomy: "product_tag", Slug: "disc", Link: "https://shop.example/product-tag/disc/"},
		{Taxonomy: "ride_region", Slug: "coast", Link: "https://shop.example/region/coast/"},
		{Taxonomy: "genre", Slug: "jazz", Link: "https://shop.example/genre/jazz/"},                  // same as its name
		{Taxonomy: "category", Slug: "news", Link: "https://shop.example/topics/news/"},              // built-in: kept
		{Taxonomy: "plain_tax", Slug: "x", Link: "https://shop.example/?plain_tax=x"},                // plain permalinks
		{Taxonomy: "deep_tax", Slug: "y", Link: "https://shop.example/shop/kinds/y/"},                // two segments
		{Taxonomy: "long_tax", Slug: "z", Link: "https://shop.example/a-very-long-taxonomy-base/z/"}, // not a valid kind
		{Taxonomy: "feed_tax", Slug: "f", Link: "https://shop.example/feed/f/"},                      // reserved address
		{Taxonomy: "tagged", Slug: "t", Link: "https://shop.example/tag/t/"},                         // the built-in tag kind
		{Taxonomy: "mixed", Slug: "a", Link: "https://shop.example/one/a/"},                          // terms disagree
		{Taxonomy: "mixed", Slug: "b", Link: "https://shop.example/two/b/"},
	}}
	got := taxonomyKinds(d)
	want := map[string]string{"product_cat": "product-category", "product_tag": "product-tag", "ride_region": "region"}
	if !maps.Equal(got, want) {
		t.Errorf("kinds %v, want %v", got, want)
	}
}

// A base that is another taxonomy's own name, or the base of another, is left
// out: the two would share one kind and mix their terms.
func TestTaxonomyKindsAvoidClashes(t *testing.T) {
	d := &Dump{Site: Site{URL: "https://x.example/wp", HomePath: "/wp"}, Terms: []Term{
		{Taxonomy: "region", Slug: "north", Link: "https://x.example/wp/places/north/"},     // base "places"
		{Taxonomy: "places", Slug: "home", Link: "https://x.example/wp/where/home/"},        // its own name is the base of region
		{Taxonomy: "ride_region", Slug: "coast", Link: "https://x.example/wp/where/coast/"}, // same base as places
		{Taxonomy: "shop_cat", Slug: "bikes", Link: "https://x.example/wp/catalogue/bikes/"},
	}}
	got := taxonomyKinds(d)
	// places and ride_region share "where": both keep their names. Then
	// region's base "places" is places' own name: region keeps its name too.
	want := map[string]string{"shop_cat": "catalogue"}
	if !maps.Equal(got, want) {
		t.Errorf("kinds %v, want %v", got, want)
	}
}
