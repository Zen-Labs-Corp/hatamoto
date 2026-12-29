package wpimport

import (
	"fmt"
	"strconv"
	"strings"
)

// stickyListMax is how many sticky posts the warning names.
const stickyListMax = 5

// noteSticky warns about the posts WordPress pinned to the top of the blog
// (sticky posts). Hatamoto has no pinned or featured flag to map it to, so the
// posts are listed by their date like the others; the flag is kept in each
// post's import metadata. Without the warning the owner found the pinned post
// gone from the top with nothing in the scan or the report.
func noteSticky(d *Dump) {
	var titles []string
	for _, it := range d.Items {
		if it.Sticky && it.Type == "post" && it.Status != wpTrash && it.Status != "auto-draft" {
			titles = append(titles, strconv.Quote(truncateRunes(firstNonEmpty(it.Title, it.Slug, "#"+it.ID), 60)))
		}
	}
	if len(titles) == 0 {
		return
	}
	shown := titles[:min(len(titles), stickyListMax)]
	list := strings.Join(shown, ", ")
	if more := len(titles) - len(shown); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	w := fmt.Sprintf("%d posts were sticky in WordPress (pinned to the top of the blog): %s. Hatamoto has no pinned posts, so the blog lists them by their date like the others.", len(titles), list)
	if len(titles) == 1 {
		w = fmt.Sprintf("1 post was sticky in WordPress (pinned to the top of the blog): %s. Hatamoto has no pinned posts, so the blog lists it by its date like the others.", list)
	}
	d.Warnings = append(d.Warnings, w)
}
