package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestLatestPostsDateHasItsOwnLine(t *testing.T) {
	in := `<ul class="wp-block-latest-posts__list has-dates wp-block-latest-posts"><li><a class="wp-block-latest-posts__post-title" href="/a/">The last pour of the year</a><time datetime="2026-12-20T09:00:00+11:00" class="wp-block-latest-posts__post-date">December 20, 2026</time></li></ul><p>Open from <time datetime="09:00">nine</time>.</p>`
	got := entity.SanitizeRichText(Convert(in, false).HTML)
	if !strings.Contains(got, `</a><div class="wp-block-latest-posts__post-date">December 20, 2026</div>`) {
		t.Errorf("the date sticks to the title: %s", got)
	}
	if !strings.Contains(got, "<p>Open from nine.</p>") {
		t.Errorf("another <time> changed: %s", got)
	}
}
