package searchreplace

import (
	"encoding/json/jsontext"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

const sample = `{
 "title":"Old shop",
 "price":9.90,
 "featured":true,
 "meta_title":"Old shop deals",
 "og_title":"Old shop og",
 "body":"<p>Visit the old shop</p>",
 "page_sections":[{"title":"old shop"}],
 "page_doc":{"v":2,"nodes":[
  {"id":"old","t":"container","s":{"base":{"color":"old"}},"c":[
    {"id":"n2","t":"heading","p":{"text":"old shop","level":2},"b":{"text":"old"}},
    {"id":"n3","t":"text","p":{"html":"<p>an <a href=\"/old\">old</a> one</p>"}}
  ]}
 ]}
}`

func TestWalkCollectsByScope(t *testing.T) {
	o := Options{Find: "old"}
	cases := []struct {
		scopes Scope
		want   []string
	}{
		{ScopeContent, []string{"/body", "/page_doc/nodes/0/c/0/p/text", "/page_doc/nodes/0/c/1/p/html", "/page_doc/nodes/0/c/1/p/html"}},
		{ScopeSEO, []string{"/meta_title", "/og_title"}},
		{ScopeOther, []string{"/title"}},
	}
	for _, c := range cases {
		_, hits, n, err := Walk(jsontext.Value(sample), o, c.scopes, nil, nil)
		if err != nil || n != 0 {
			t.Fatalf("scopes %d: err=%v n=%d", c.scopes, err, n)
		}
		var got []string
		for _, h := range hits {
			got = append(got, h.Path)
			if h.Scope != c.scopes {
				t.Errorf("hit %s scope %d want %d", h.Path, h.Scope, c.scopes)
			}
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("scopes %d: got %v want %v", c.scopes, got, c.want)
		}
	}
}

func TestWalkReplaceKeepsEverythingElse(t *testing.T) {
	o := Options{Find: "old", Replace: "new"}
	out, _, n, err := Walk(jsontext.Value(sample), o, ScopeContent|ScopeSEO|ScopeOther, nil, func(string, int) bool { return true })
	if err != nil || n != 7 {
		t.Fatalf("err=%v n=%d", err, n)
	}
	if !jsonx.Valid(out) {
		t.Fatalf("invalid json: %s", out)
	}
	if !strings.Contains(string(out), `"price":9.90`) {
		t.Errorf("number not preserved: %s", out)
	}
	if !strings.Contains(string(out), `"id":"old"`) || !strings.Contains(string(out), `"color":"old"`) || !strings.Contains(string(out), `"b":{"text":"old"}`) {
		t.Errorf("id, style or binding edited: %s", out)
	}
	if !strings.Contains(string(out), `"page_sections":[{"title":"old shop"}]`) {
		t.Errorf("page_sections edited: %s", out)
	}
	if !strings.Contains(string(out), `<a href=\"/new\">new</a>`) || !strings.Contains(string(out), `the new shop`) {
		t.Errorf("not replaced: %s", out)
	}
}

func TestWalkPickOne(t *testing.T) {
	o := Options{Find: "old", Replace: "new"}
	out, _, n, _ := Walk(jsontext.Value(sample), o, ScopeSEO, nil, func(path string, i int) bool { return path == "/og_title" })
	if n != 1 || !strings.Contains(string(out), `"og_title":"new shop og"`) || !strings.Contains(string(out), `"meta_title":"Old shop deals"`) {
		t.Fatalf("n=%d %s", n, out)
	}
}

func TestWalkNoReplaceKeepsInputBytes(t *testing.T) {
	in := jsontext.Value(`{"title":  "none",   "n": 1.0}`)
	out, hits, n, _ := Walk(in, Options{Find: "zzz", Replace: "x"}, ScopeOther, nil, func(string, int) bool { return true })
	if string(out) != string(in) || len(hits) != 0 || n != 0 {
		t.Fatalf("%s %v %d", out, hits, n)
	}
}

func TestComparePath(t *testing.T) {
	if comparePath("/a/2/p", "/a/10/p") >= 0 || comparePath("/a/b", "/a/b") != 0 || comparePath("/a", "/a/b") >= 0 {
		t.Fatal("order")
	}
}

func TestWalkPlainPropWithLessThan(t *testing.T) {
	attrs := jsontext.Value(`{"meta_description":"Compare old.example plans if a<b","page_doc":{"v":2,"nodes":[{"id":"a","t":"heading","p":{"text":"Kids <12 eat free at Joe's old.example & co"}}]}}`)
	out, _, n, err := Walk(attrs, Options{Find: "old.example", Replace: "new.example"}, ScopeContent|ScopeSEO, nil, func(string, int) bool { return true })
	if err != nil || n != 2 {
		t.Fatalf("err=%v n=%d", err, n)
	}
	for _, want := range []string{`Compare new.example plans if a<b`, `Kids <12 eat free at Joe's new.example & co`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestWalkOnlyEditsVisibleNodeText(t *testing.T) {
	attrs := jsontext.Value(`{"page_doc":{"v":2,"nodes":[
	 {"id":"hero","t":"component","p":{"type":"hero","title":"hero title","preset":"hero-dark","anchor":"hero","content":{"body":"the hero"}}},
	 {"id":"c","t":"container","p":{"tag":"section","rel":"hero","layout":"hero"},"c":[
	  {"id":"r","t":"ref","p":{"block":"hero"}},
	  {"id":"b","t":"button","p":{"text":"hero","href":"/hero","navlabel":"hero","aria":"hero","rel":"hero"}}]}]}}`)
	out, _, n, err := Walk(attrs, Options{Find: "hero", Replace: "banner"}, ScopeContent, nil, func(string, int) bool { return true })
	if err != nil || n != 5 {
		t.Fatalf("err=%v n=%d out=%s", err, n, out)
	}
	var doc struct {
		PageDoc struct {
			Nodes []map[string]any `json:"nodes"`
		} `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	comp := doc.PageDoc.Nodes[0]["p"].(map[string]any)
	if comp["type"] != "hero" || comp["preset"] != "hero-dark" || comp["anchor"] != "hero" || comp["title"] != "banner title" {
		t.Errorf("component props: %v", comp)
	}
	cont := doc.PageDoc.Nodes[1]["p"].(map[string]any)
	if cont["tag"] != "section" || cont["rel"] != "hero" || cont["layout"] != "hero" {
		t.Errorf("container props: %v", cont)
	}
	kids := doc.PageDoc.Nodes[1]["c"].([]any)
	if kids[0].(map[string]any)["p"].(map[string]any)["block"] != "hero" {
		t.Errorf("ref block changed")
	}
	btn := kids[1].(map[string]any)["p"].(map[string]any)
	if btn["text"] != "banner" || btn["href"] != "/banner" || btn["aria"] != "banner" || btn["navlabel"] != "hero" || btn["rel"] != "hero" {
		t.Errorf("button props: %v", btn)
	}
}

const richSchema = `{"type":"object","properties":{
 "intro":{"type":"string","format":"richtext"},
 "raw":{"type":"string","x-hm-field":"html"},
 "note":{"type":"string"},
 "faqs":{"type":"array","items":{"type":"object","properties":{"a":{"type":"string","format":"richtext"}}}}}}`

func TestWalkSchemaRichTextAttribute(t *testing.T) {
	kinds := &Kinds{Attr: schemaKinds(jsontext.Value(richSchema))}
	attrs := jsontext.Value(`{"intro":"<p>Joe&#39;s &amp; Co</p>","note":"Joe&#39;s &amp; Co","faqs":[{"a":"<strong>Strong</strong> a<b"}]}`)
	all := func(string, int) bool { return true }

	_, hits, _, _ := Walk(attrs, Options{Find: "Joe's & Co", Replace: "X"}, ScopeOther, kinds, nil)
	if len(hits) != 1 || hits[0].Path != "/intro" {
		t.Fatalf("hits %+v", hits)
	}
	out, _, n, err := Walk(attrs, Options{Find: "Strong", Replace: "Robust"}, ScopeOther, kinds, all)
	if err != nil || n != 1 || !strings.Contains(string(out), `<strong>Robust</strong>`) {
		t.Fatalf("err=%v n=%d out=%s", err, n, out)
	}
	// Without a kind the same field is plain text and the tag is hit too.
	_, hits, _, _ = Walk(attrs, Options{Find: "strong"}, ScopeOther, nil, nil)
	if len(hits) != 3 {
		t.Errorf("plain hits=%d", len(hits))
	}
}

func TestWalkThemeRichTextComponentContent(t *testing.T) {
	raw, err := os.ReadFile("../render/themes/default/schemas/faq.json")
	if err != nil {
		t.Fatal(err)
	}
	faq := schemaKinds(raw)
	kinds := &Kinds{Component: func(typ string, path []string) string {
		if typ != "faq" {
			return ""
		}
		return faq(path)
	}}
	attrs := jsontext.Value(`{"page_doc":{"v":2,"nodes":[{"id":"f","t":"component","p":{"type":"faq","content":{"items":[{"question":"Joe&#39;s?","answer":"<p><strong>Joe&#39;s &amp; Co</strong></p>"}]}}}]}}`)
	out, _, n, err := Walk(attrs, Options{Find: "Joe's & Co", Replace: "Max"}, ScopeContent, kinds, func(string, int) bool { return true })
	if err != nil || n != 1 || !strings.Contains(string(out), `<p><strong>Max</strong></p>`) || !strings.Contains(string(out), `Joe&#39;s?`) {
		t.Fatalf("err=%v n=%d out=%s", err, n, out)
	}
	out, _, n, _ = Walk(attrs, Options{Find: "STRONG", Replace: "b"}, ScopeContent, kinds, func(string, int) bool { return true })
	if n != 0 || string(out) != string(attrs) {
		t.Errorf("tag name edited: n=%d %s", n, out)
	}
}

func TestWalkReplacesRefPropValues(t *testing.T) {
	attrs := jsontext.Value(`{"page_doc":{"v":2,"nodes":[{"id":"a","t":"ref","p":{"block":"Pro-block","props":{"title":"Pro","featured":true}}}]}}`)
	o := Options{Find: "Pro", Replace: "Plus"}
	_, hits, _, err := Walk(attrs, o, ScopeContent, nil, nil)
	if err != nil || len(hits) != 1 || hits[0].Path != "/page_doc/nodes/0/p/props/title" {
		t.Fatalf("err=%v hits=%+v", err, hits)
	}
	out, _, n, err := Walk(attrs, o, ScopeContent, nil, func(string, int) bool { return true })
	if err != nil || n != 1 {
		t.Fatalf("err=%v n=%d", err, n)
	}
	for _, want := range []string{`"title":"Plus"`, `"featured":true`, `"block":"Pro-block"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}
