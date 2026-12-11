package server

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seo"
)

func TestSitemapImagesOmitGatedMedia(t *testing.T) {
	t.Parallel()
	e := entry("post", "a", "2025-01-01", func(e *entity.SitemapEntry) {
		e.Attrs = map[string]string{"og_image": "/media/private.png", "featured_image": "/media/open.png"}
	})
	in := smInput(t, smSettings(seo.Sitemap{Images: true}), e)
	in.GatedMedia = func(u string) bool { return strings.HasSuffix(u, "/media/private.png") }
	u, _ := planSitemap(in).GroupURLs("post")
	if want := []ImageRef{{Loc: "http://example.test/media/open.png"}}; !reflect.DeepEqual(u[1].Images, want) {
		t.Errorf("images = %v, want %v", u[1].Images, want)
	}
}
