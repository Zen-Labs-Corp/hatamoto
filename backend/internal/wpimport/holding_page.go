package wpimport

import (
	"fmt"
	"strings"
)

// dropHoldingPageSEO clears SEO data that is not the items' own. Without REST
// fields for it, the SEO data is read from the head of the public pages, and a
// "coming soon" plugin answers every one of them with the same page and status
// 200: its title, and often its noindex, would become those of every item. A
// title and description that at least half of the pages read share, over items
// of different names, is such a page. It returns the report line, "" when
// nothing was cleared.
func dropHoldingPageSEO(d *Dump) string {
	type head struct{ title, desc string }
	same := map[head][]*Item{}
	read := 0
	for i := range d.Items {
		it := &d.Items[i]
		if it.SEO.Title == "" {
			continue
		}
		read++
		k := head{it.SEO.Title, it.SEO.Description}
		same[k] = append(same[k], it)
	}
	for k, items := range same {
		if len(items) < 2 || len(items)*2 < read {
			continue
		}
		names := map[string]bool{}
		for _, it := range items {
			names[strings.ToLower(strings.TrimSpace(it.Title))] = true
		}
		if len(names) < 2 {
			continue
		}
		for _, it := range items {
			it.SEO = SEO{}
		}
		return fmt.Sprintf("The SEO titles and descriptions of %d items were left out: their public pages all show %q, as a coming soon page does. "+
			"Switch it off in WordPress and scan again to bring them over.", len(items), k.title)
	}
	return ""
}
