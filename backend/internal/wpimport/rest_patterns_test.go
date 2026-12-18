package wpimport

import (
	"slices"
	"strings"
	"testing"
)

// Over REST WordPress renders each synced pattern into the body, so its content
// comes across as a copy; the raw body (edit context) still names the pattern,
// and the scan says it was copied, as a WXR import does.
func TestRESTSyncedPatternsAreReportedAsCopies(t *testing.T) {
	const hours = `<div class="wp-block-group"><h3>Opening hours</h3><p>Tuesday to Saturday.</p></div>`
	routes := restRoutes(map[string]string{"/wp/v2/blocks": `[{"id":20,"title":{"raw":"Opening hours &amp; days"}}]`})
	for route, body := range map[string]string{ // after restRoutes, which empties these
		"/wp/v2/types": `{"page":{"name":"Pages","slug":"page","rest_base":"pages","hierarchical":true},"post":{"name":"Posts","slug":"post","rest_base":"posts"}}`,
		"/wp/v2/pages": `[
 {"id":21,"slug":"home","status":"publish","type":"page","link":"https://old.example/","title":{"rendered":"Home"},
  "content":{"rendered":` + jsonString(`<p>Welcome.</p>`+hours) + `,"raw":"<!-- wp:paragraph --><p>Welcome.</p><!-- /wp:paragraph -->\n<!-- wp:block {\"ref\":20} /-->"}},
 {"id":22,"slug":"about","status":"publish","type":"page","link":"https://old.example/about/","title":{"rendered":"About"},
  "content":{"rendered":` + jsonString(hours+hours) + `,"raw":"<!-- wp:block {\"ref\":20} /-->\n<!-- wp:block {\"ref\":20} /-->\n<!-- wp:core/block {\"ref\":31} /-->"}}
]`,
		"/wp/v2/posts": `[{"id":40,"slug":"rye","status":"publish","type":"post","link":"https://old.example/rye/","title":{"rendered":"Rye"},
  "content":{"rendered":"<p>New rye.</p>","raw":"<!-- wp:paragraph --><p>New rye.</p><!-- /wp:paragraph -->"}}]`,
	} {
		routes[route] = body
	}
	d := newFormsSite(t, `"wp/v2"`, routes).load(t, true)
	var got []string
	for _, w := range d.Warnings {
		if strings.HasPrefix(w, "synced pattern") {
			got = append(got, w)
		}
	}
	want := []string{
		`synced pattern "Opening hours & days" copied into 2 items: the copies are not linked, so change each one on its page`,
		`synced pattern "#31" copied into 1 item: the copies are not linked, so change each one on its page`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("warnings\n got %q\nwant %q", got, want)
	}
	if r := Scan(d, "rest"); !slices.Contains(r.Warnings, want[0]) {
		t.Errorf("scan warnings = %q", r.Warnings)
	}

	// Without the application password WordPress sends no raw body (view
	// context), so nothing is read, whatever a site sends.
	d = newFormsSite(t, `"wp/v2"`, routes).load(t, false)
	for _, w := range d.Warnings {
		if strings.HasPrefix(w, "synced pattern") {
			t.Errorf("unauthenticated load warns %q", w)
		}
	}
}

func jsonString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
