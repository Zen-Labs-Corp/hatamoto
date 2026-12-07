package server

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

const accessFAQ = `<div class="faq"><div class="faq-item"><h3 class="faq-q">%s</h3><div class="faq-a"><p>Answer.</p></div></div></div>`

func accessFAQContent(cut bool) string {
	q := func(s string) string { return strings.Replace(accessFAQ, "%s", s, 1) }
	sep := ""
	if cut {
		sep = `<hr class="hm-cut">`
	}
	return q("Open question?") + sep + q("Hidden question?")
}

func ldJSONString(t *testing.T, attrs string) (map[string]any, []string) {
	t.Helper()
	e := pageLDEntity("post", `{}`, attrs)
	doc, _, err := buildPageJSONLD(context.Background(), e, pageLDBase, "/hello", pageFAQItems(e), noBylines())
	if err != nil {
		t.Fatal(err)
	}
	var qs []string
	for _, it := range pageFAQItems(e) {
		qs = append(qs, it.Question)
	}
	return doc, qs
}

// ldNodeWith returns the node that carries the entity properties: the document
// itself or the first @graph node holding the key.
func ldNodeWith(doc map[string]any, key string) map[string]any {
	if _, ok := doc[key]; ok {
		return doc
	}
	if g, ok := doc["@graph"].([]map[string]any); ok {
		for _, n := range g {
			if _, ok := n[key]; ok {
				return n
			}
		}
	}
	return nil
}

func TestAccessJSONLD(t *testing.T) {
	t.Parallel()
	content := mustJSONString(t, accessFAQContent(true))
	doc, qs := ldJSONString(t, `{"title":"Hello","access":"members","content":`+content+`}`)
	n := ldNodeWith(doc, "isAccessibleForFree")
	if n == nil || n["isAccessibleForFree"] != false {
		t.Fatalf("gated doc lacks isAccessibleForFree=false: %v", doc)
	}
	parts, _ := n["hasPart"].([]map[string]any)
	if len(parts) != 1 || parts[0]["@type"] != "WebPageElement" || parts[0]["isAccessibleForFree"] != false || parts[0]["cssSelector"] != ".hm-gated" {
		t.Errorf("hasPart = %v", n["hasPart"])
	}
	if len(qs) != 1 || qs[0] != "Open question?" {
		t.Errorf("FAQ questions = %v, want only the one before the cut", qs)
	}

	pub, qs := ldJSONString(t, `{"title":"Hello","content":`+mustJSONString(t, accessFAQContent(false))+`}`)
	if ldNodeWith(pub, "isAccessibleForFree") != nil || ldNodeWith(pub, "hasPart") != nil {
		t.Errorf("public doc carries paywall markup: %v", pub)
	}
	if len(qs) != 2 {
		t.Errorf("public FAQ questions = %v", qs)
	}
}

func mustJSONString(t *testing.T, s string) string {
	t.Helper()
	b, err := jsonx.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
