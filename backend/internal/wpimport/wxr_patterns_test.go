package wpimport

import (
	"strings"
	"testing"
)

func patternWXRItem(id, typ, status, title, body string) string {
	return `<item><title>` + title + `</title><link>https://example.com/` + id + `/</link><content:encoded><![CDATA[` + body + `]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>item-` + id + `</wp:post_name><wp:status>` + status + `</wp:status>
<wp:post_type>` + typ + `</wp:post_type></item>`
}

// A page built in the block editor holds only a reference to a synced pattern
// (<!-- wp:block {"ref":20} /-->). The export carries the pattern as its own
// wp_block item; its content must reach every page that uses it.
func TestParseWXRExpandsSyncedPatterns(t *testing.T) {
	hours := `<!-- wp:heading {"level":3} -->
<h3 class="wp-block-heading">Opening hours</h3>
<!-- /wp:heading -->
<!-- wp:paragraph -->
<p>Tuesday to Saturday, 7 am to 3 pm.</p>
<!-- /wp:paragraph -->`
	doc := frontPageWXR("https://example.com",
		patternWXRItem("20", "wp_block", "publish", "Opening hours", hours),
		patternWXRItem("21", "wp_block", "publish", "Footer note", `<!-- wp:paragraph --><p>Order by phone.</p><!-- /wp:paragraph -->
<!-- wp:block {"ref":20} /-->`),
		patternWXRItem("22", "wp_block", "publish", "Loop", `<!-- wp:paragraph --><p>Loop text.</p><!-- /wp:paragraph --><!-- wp:block {"ref":22} /-->`),
		patternWXRItem("23", "wp_block", "draft", "Unfinished", `<!-- wp:paragraph --><p>Not shown yet.</p><!-- /wp:paragraph -->`),
		patternWXRItem("5", "page", "publish", "Home", `<!-- wp:paragraph --><p>Welcome.</p><!-- /wp:paragraph -->

<!-- wp:block {"ref":20} /-->`),
		patternWXRItem("6", "page", "publish", "About", `<!-- wp:block {"ref":21,"content":{"Note":{"content":"x"}}} /-->
<!-- wp:block {"ref":22} /-->
<!-- wp:block {"ref":23} /-->
<!-- wp:block {"ref":99} /-->`),
		patternWXRItem("7", "post", "publish", "News", `<p>No pattern here.</p>`),
	)
	d, err := ParseWXR(strings.NewReader(doc), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Item{}
	for _, it := range d.Items {
		byID[it.ID] = it
	}
	for _, id := range []string{"20", "21", "22", "23"} {
		if _, ok := byID[id]; ok {
			t.Errorf("synced pattern %s imported as an item of its own", id)
		}
	}
	if len(d.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(d.Items))
	}

	home := Convert(byID["5"].Content, true).HTML
	for _, want := range []string{"Welcome.", "<h3", "Opening hours", "Tuesday to Saturday, 7 am to 3 pm."} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q:\n%s", want, home)
		}
	}
	if byID["5"].Raw != byID["5"].Content {
		t.Errorf("home Raw not expanded with Content")
	}

	about := Convert(byID["6"].Content, true).HTML
	for _, want := range []string{"Order by phone.", "Opening hours", "Loop text."} {
		if !strings.Contains(about, want) {
			t.Errorf("about lacks %q (nested pattern):\n%s", want, about)
		}
	}
	if n := strings.Count(about, "Loop text."); n != 1 {
		t.Errorf("a pattern placed in itself shows %d times, want once", n)
	}
	if strings.Contains(about, "Not shown yet.") {
		t.Errorf("a draft pattern shows on the page; WordPress hides it:\n%s", about)
	}
	if byID["7"].Content != `<p>No pattern here.</p>` {
		t.Errorf("a body without patterns changed: %q", byID["7"].Content)
	}

	warn := strings.Join(d.Warnings, "\n")
	for _, want := range []string{
		`synced pattern "Opening hours" copied into 2 items`,
		`synced pattern "Footer note" copied into 1 item`,
		`synced pattern 99 is used by 1 item but is not in the export file`,
	} {
		if !strings.Contains(warn, want) {
			t.Errorf("warnings lack %q:\n%s", want, warn)
		}
	}
	if strings.Contains(warn, "Unfinished") {
		t.Errorf("a draft pattern is reported as copied:\n%s", warn)
	}
}
