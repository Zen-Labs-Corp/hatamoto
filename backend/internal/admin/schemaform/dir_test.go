package schemaform

import (
	"encoding/json/jsontext"
	"regexp"
	"strings"
	"testing"
)

const dirSchema = `{"type":"object","properties":{
	"title":{"type":"string"},
	"body":{"type":"string","format":"richtext"},
	"code":{"type":"string","format":"textarea","x-hm-field":"code"},
	"url":{"type":"string","format":"uri"},
	"count":{"type":"integer"},
	"list":{"type":"array","x-hm-field":"lines","items":{"type":"string"}}}}`

func TestRenderDirOnContentControls(t *testing.T) {
	out, err := Render(jsontext.Value(dirSchema), nil, Options{Dir: "rtl"})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	got := regexp.MustCompile(`<(?:input|textarea)[^>]* id="sf-(\w+)"[^>]* dir="rtl"`).FindAllStringSubmatch(html, -1)
	var ids []string
	for _, m := range got {
		ids = append(ids, m[1])
	}
	if want := "title body list"; strings.Join(ids, " ") != want {
		t.Errorf("dir on %v, want %q\n%s", ids, want, html)
	}
	if n := strings.Count(html, ` dir=`); n != 3 {
		t.Errorf("dir attributes = %d, want 3", n)
	}
}

func TestRenderWithoutDirAddsNone(t *testing.T) {
	out, err := Render(jsontext.Value(dirSchema), nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), ` dir=`) {
		t.Errorf("unexpected dir attribute:\n%s", out)
	}
}
