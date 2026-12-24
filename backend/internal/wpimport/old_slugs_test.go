package wpimport

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

func TestOldSlugsOfAnExportFile(t *testing.T) {
	meta := func(v string) string {
		return `<wp:postmeta><wp:meta_key>_wp_old_slug</wp:meta_key><wp:meta_value>` + v + `</wp:meta_value></wp:postmeta>`
	}
	d, err := ParseWXR(strings.NewReader(`<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>T</title><link>https://old.example</link>
<item><title>A</title><link>https://old.example/2024/05/spring/</link><wp:post_id>1</wp:post_id><wp:post_name>spring</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>`+
		meta("spring-1")+meta("spring-2")+meta("spring")+`</item></channel></rss>`), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	it := &d.Items[0]
	if got, want := oldSlugLinks(it), []string{"/2024/05/spring-1", "/2024/05/spring-2"}; !slices.Equal(got, want) {
		t.Fatalf("old links = %q, want %q", got, want)
	}

	r := &Runner{infos: map[string]*entInfo{"1": {item: it, ent: &entity.Entity{Locale: "en"}, newPath: "/2024/05/spring"}}}
	got := r.oldSlugPaths("en", map[string]uuid.UUID{"/2024/05/spring-2": uuid.New()})
	if len(got) != 1 || got[0].old != "/2024/05/spring-1" {
		t.Errorf("a live page keeps its path: %+v", got)
	}
	if got := r.oldSlugPaths("fr", nil); len(got) != 0 {
		t.Errorf("not public here: %+v", got)
	}
	if got := oldSlugLinks(&Item{Link: "https://old.example/archives/12", Slug: "spring", OldSlugs: []string{"x"}}); got != nil {
		t.Errorf("an address without the slug: %q", got)
	}
}
