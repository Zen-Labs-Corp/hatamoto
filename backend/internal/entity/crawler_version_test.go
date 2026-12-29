package entity

import (
	"encoding/json/jsontext"
	"testing"
)

func TestCrawlerVersionOn(t *testing.T) {
	cases := []struct {
		name  string
		attrs jsontext.Value
		want  bool
	}{
		{"empty object", jsontext.Value(`{}`), false},
		{"empty seo", jsontext.Value(`{"seo":{}}`), false},
		{"false", jsontext.Value(`{"seo":{"crawler_version":false}}`), false},
		{"string", jsontext.Value(`{"seo":{"crawler_version":"true"}}`), false},
		{"true", jsontext.Value(`{"seo":{"crawler_version":true}}`), true},
		{"nil", nil, false},
		{"bad json", jsontext.Value(`not json`), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CrawlerVersionOn(c.attrs); got != c.want {
				t.Fatalf("CrawlerVersionOn(%s) = %v, want %v", c.attrs, got, c.want)
			}
		})
	}
}
