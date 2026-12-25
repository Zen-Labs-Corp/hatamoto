package entity

import (
	"encoding/json/jsontext"

	"hatamoto.dev/core/internal/jsonx"
)

// CrawlerVersionOn reports whether the editor turned on the crawler version of
// a page (attributes.seo.crawler_version). Absent, non-bool or unreadable = off.
func CrawlerVersionOn(attrs jsontext.Value) bool {
	var m struct {
		SEO map[string]any `json:"seo"`
	}
	if len(attrs) == 0 || jsonx.Unmarshal(attrs, &m, jsonx.StoredLoose) != nil {
		return false
	}
	v, _ := m.SEO["crawler_version"].(bool)
	return v
}
