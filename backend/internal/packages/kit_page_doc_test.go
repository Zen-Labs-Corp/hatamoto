package packages

import (
	"strings"
	"testing"
)

func TestKitPageDocRules(t *testing.T) {
	const feat = `"requires":["kit.page-doc"],`
	const slots = `{"v":2,"nodes":[{"id":"s1","t":"container","p":{"tag":"section","v1":true},"c":[{"id":"k1","t":"component","p":{"type":"acme_slots","content":{"n":1}}}]}]}`
	page := func(extra string) string { return `"pages":[{"slug":"one","name":"One"` + extra + `}]` }
	big := `{"v":2,"nodes":[{"id":"t1","t":"text","p":{"content":"` + strings.Repeat("a", 70000) + `"}}]}`
	cases := []struct {
		name, json, errHas string
		ok                 bool
	}{
		{"ok", kitWith("," + feat + page(`,"page_doc":`+slots)), "", true},
		{"orphan widget", kitWith("," + feat + page(`,"page_doc":{"v":2,"nodes":[{"id":"w1","t":"acme_book-time","p":{}}]}`)), "", true},
		{"feature missing", kitWith("," + page(`,"page_doc":`+slots)), "kit.page-doc", false},
		{"blocks and doc", kitWith("," + feat + page(`,"blocks":[{"type":"hero"}],"page_doc":`+slots)), "cannot both", false},
		{"array", kitWith("," + feat + page(`,"page_doc":[]`)), "JSON object", false},
		{"bad version", kitWith("," + feat + page(`,"page_doc":{"v":9}`)), "pages[0].page_doc", false},
		{"too big", kitWith("," + feat + page(`,"page_doc":`+big)), "at most", false},
		{"duplicate anchor", kitWith("," + feat + page(`,"page_doc":{"v":2,"nodes":[{"id":"a1","t":"container","p":{"tag":"section","v1":true,"anchor":"dup"}},{"id":"a2","t":"container","p":{"tag":"section","v1":true,"anchor":"dup"}}]}`)), "pages[0].page_doc", false},
		{"slot", kitWith("," + feat + page(`,"page_doc":{"v":2,"nodes":[{"id":"s1","t":"slot","p":{}}]}`)), "pages[0].page_doc", false},
		{"null is absent", kitWith("," + page(`,"page_doc":null`)), "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k, err := parseKit([]byte(c.json))
			if c.ok {
				if err != nil {
					t.Fatalf("parseKit: %v", err)
				}
				if got := len(k.Pages[0].PageDoc) != 0; got != (c.name != "null is absent") {
					t.Fatalf("PageDoc kept = %v", got)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.errHas) {
				t.Fatalf("err = %v, want it to contain %q", err, c.errHas)
			}
		})
	}
}
