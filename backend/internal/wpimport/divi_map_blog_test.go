package wpimport

import (
	"slices"
	"strings"
	"testing"
)

func diviOneColumn(inner string) string {
	return `[et_pb_section][et_pb_row][et_pb_column type="4_4"]` + inner + `[/et_pb_column][/et_pb_row][/et_pb_section]`
}

func TestDiviDocMap(t *testing.T) {
	const pin = `[et_pb_map_pin pin_address="1 Beach Rd, Melbourne" title="Workshop"]<p>Rear entry.</p>[/et_pb_map_pin]`
	for name, attrs := range map[string]string{"own address": ` address="1 Beach Rd, Melbourne"`, "address of the pin": ""} {
		doc, st := diviTestDoc(t, diviOneColumn(`[et_pb_map`+attrs+`]`+pin+`[/et_pb_map]`), diviEnv{})
		m, got := diviFind(doc.Nodes, "map"), mustJSON(t, doc.Nodes)
		if len(m) != 1 || m[0].P["query"] != "1 Beach Rd, Melbourne" || !strings.Contains(got, "Workshop") || !strings.Contains(got, "Rear entry.") || len(st.Dropped) != 0 {
			t.Errorf("%s: %s, dropped %v", name, got, st.Dropped)
		}
	}
}

func TestDiviDocBlog(t *testing.T) {
	doc, st := diviTestDoc(t, diviOneColumn(`[et_pb_blog posts_number="3" show_pagination="off"][/et_pb_blog]`), diviEnv{})
	l := diviFind(doc.Nodes, "loop")
	if len(l) != 1 || l[0].P["limit"] != 3 || l[0].P["paging"] != "none" || l[0].P["schema"] != "post" || len(st.Dropped) != 0 {
		t.Fatalf("doc = %s, dropped %v", mustJSON(t, doc.Nodes), st.Dropped)
	}
	if h := diviFind(l[0].C, "heading"); len(h) != 1 || h[0].B["text"] != "loop.item.title" {
		t.Errorf("item = %s", mustJSON(t, l[0].C))
	}
	// Chosen categories and other types are ids and names of the old site: reported, not shown as every post.
	for _, attrs := range []string{`include_categories="3,4"`, `post_type="project"`} {
		doc, st := diviTestDoc(t, diviOneColumn(`[et_pb_text]<p>x</p>[/et_pb_text][et_pb_blog `+attrs+`][/et_pb_blog]`), diviEnv{})
		if len(diviFind(doc.Nodes, "loop")) != 0 || !slices.Contains(st.Dropped, "et_pb_blog") {
			t.Errorf("%s: %s, dropped %v", attrs, mustJSON(t, doc.Nodes), st.Dropped)
		}
	}
}
