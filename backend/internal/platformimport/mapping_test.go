package platformimport

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestSchemaProps(t *testing.T) {
	got := SchemaProps(jsontext.Value(`{"type":"object","properties":{
		"title":{"type":"string"},"season":{"type":"integer"},
		"episode":{"type":["null","integer"]},"explicit":{"type":"boolean"},"loose":{}}}`))
	var parts []string
	for _, p := range got {
		parts = append(parts, p.Name+":"+p.Type)
	}
	if want := "episode:integer,explicit:boolean,loose:,season:integer,title:string"; strings.Join(parts, ",") != want {
		t.Errorf("props = %s, want %s", strings.Join(parts, ","), want)
	}
	if SchemaProps(jsontext.Value(`not json`)) != nil {
		t.Error("an invalid schema has props")
	}
}

func TestCoerce(t *testing.T) {
	cases := []struct {
		key, raw, typ string
		want          any
		fail          bool
	}{
		{FieldDuration, "01:02:03", "integer", 3723, false},
		{FieldDuration, "754", "integer", 754, false},
		{FieldDuration, "12:34", "integer", 754, false},
		{FieldDuration, "1:2:3:4", "integer", nil, true},
		{FieldSeason, "2", "number", 2, false},
		{FieldSeason, "abc", "integer", nil, true},
		{FieldExplicit, "Yes", "boolean", true, false},
		{FieldExplicit, "clean", "boolean", false, false},
		{FieldExplicit, "maybe", "boolean", nil, true},
		{FieldGUID, " item-1 ", "string", "item-1", false},
		{FieldGUID, "item-1", "", "item-1", false},
		{FieldGUID, "item-1", "array", nil, true},
	}
	for _, c := range cases {
		got, err := coerce(c.key, c.raw, c.typ)
		if (err != nil) != c.fail || got != c.want {
			t.Errorf("coerce(%s, %q, %s) = %v, %v", c.key, c.raw, c.typ, got, err)
		}
	}
}

func TestBuildItemMapsFields(t *testing.T) {
	exp := readFixtureFeed(t, "audio.xml")
	r := &Runner{exp: exp, res: &Result{}, mediaURLs: map[string]string{},
		opts:     Options{SchemaSlug: "episode-test"},
		props:    map[string]string{"guid": "string", "season": "integer", "explicit": "boolean", "length": "integer", "notes": "string"},
		fieldMap: map[string]string{FieldGUID: "guid", FieldSeason: "season", FieldExplicit: "explicit", FieldAudioLength: "length", FieldEpisode: "notes"}}
	ii, err := r.buildItem(&exp.Posts[0])
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]any
	if err := jsonx.Unmarshal(ii.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if ii.SchemaSlug != "episode-test" || attrs["guid"] != "item-0001" || attrs["explicit"] != false || attrs["notes"] != "7" ||
		attrs["length"] != float64(1234567) {
		t.Errorf("item = %s %s", ii.SchemaSlug, ii.Attributes)
	}
	if _, ok := attrs["content"]; ok {
		t.Error("content written to a type that does not declare it")
	}
	if attrs["season"] != float64(2) {
		t.Errorf("season = %v", attrs["season"])
	}
	r.fieldMap = map[string]string{FieldGUID: "guid", FieldAudioType: "season"}
	exp.Posts[0].Fields[FieldAudioType] = "audio/mpeg"
	r.res = &Result{}
	// the body warning (the type has no content attribute) comes first
	if _, err := r.buildItem(&exp.Posts[0]); err != nil || len(r.res.Warnings) != 2 || !strings.Contains(r.res.Warnings[1], "whole number") {
		t.Errorf("err = %v, warnings = %v", err, r.res.Warnings)
	}
}

func TestSuggestFeedMapping(t *testing.T) {
	props := SchemaProps(jsontext.Value(`{"properties":{
		"Audio":{"type":"string"},"audio_bytes":{"type":"integer"},"number":{"type":"integer"},
		"guid":{"type":"string"},"duration":{"type":"string"},"season":{"type":"string"},
		"type":{"type":"string"},"explicit":{"type":"boolean"},"size":{"type":"integer"}}}`))
	all := []string{FieldAudioURL, FieldAudioLength, FieldAudioType, FieldGUID, FieldDuration, FieldSeason, FieldEpisode, FieldEpisodeType, FieldExplicit}
	got := SuggestFeedMapping(props, all)
	want := map[string]string{
		FieldAudioURL: "Audio", FieldAudioLength: "audio_bytes", FieldGUID: "guid", FieldDuration: "duration",
		FieldEpisode: "number", FieldEpisodeType: "type", FieldExplicit: "explicit",
	}
	if len(got) != len(want) {
		t.Errorf("suggestions = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s -> %q, want %q", k, got[k], v)
		}
	}
	// season is a string attribute: a number cannot be put in it, so no suggestion.
	if _, ok := got[FieldSeason]; ok {
		t.Error("season suggested for a string attribute")
	}
	if got := SuggestFeedMapping(props, []string{FieldGUID}); len(got) != 1 {
		t.Errorf("only wanted fields are suggested, got %v", got)
	}
}
