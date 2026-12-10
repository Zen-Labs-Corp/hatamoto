package render

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

// An entity document may point a property at the site organisation
// ({"@id": "<base>#organization"}). The same head must carry the node that
// reference resolves to.
func TestSEOSiteOrgReferenceResolves(t *testing.T) {
	t.Parallel()
	h := seoHead(&PageView{
		Site:    SiteView{Name: "S"},
		BaseURL: "https://x.io",
		JSONLD:  []jsontext.Value{jsontext.Value(`{"@context":"https://schema.org","@type":"JobPosting","title":"Example role","hiringOrganization":{"@id":"https://x.io#organization"}}`)},
	}, false)

	var docs []map[string]any
	for _, s := range h.Scripts {
		body := strings.TrimSuffix(strings.TrimPrefix(string(s), `<script type="application/ld+json">`), "</script>")
		var m map[string]any
		if err := jsonx.Unmarshal([]byte(body), &m); err != nil {
			t.Fatalf("invalid JSON-LD: %v: %s", err, body)
		}
		docs = append(docs, m)
	}

	var ref string
	for _, d := range docs {
		if d["@type"] != "JobPosting" {
			continue
		}
		org, _ := d["hiringOrganization"].(map[string]any)
		ref, _ = org["@id"].(string)
	}
	if ref == "" {
		t.Fatalf("entity document has no organisation reference: %v", docs)
	}

	for _, d := range docs {
		nodes, _ := d["@graph"].([]any)
		for _, n := range nodes {
			node, _ := n.(map[string]any)
			if node["@id"] == ref && node["@type"] == "Organization" {
				return
			}
		}
	}
	t.Fatalf("no Organization node with @id %q in the head: %v", ref, docs)
}
