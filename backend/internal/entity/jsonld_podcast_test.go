package entity

import (
	"reflect"
	"strings"
	"testing"
)

// episodeSchema is the .schema object of the publisher contract's episode
// schema, verbatim.
const episodeSchema = `{
  "type": "object",
  "title": "Episode",
  "description": "A podcast episode with an audio file and a transcript.",
  "x-schema-org-type": "PodcastEpisode",
  "properties": {
    "audio": {
      "type": "string",
      "format": "uri",
      "x-media": true,
      "title": "Audio file"
    },
    "duration": {
      "type": "integer",
      "minimum": 0,
      "title": "Duration (seconds)"
    },
    "episode_number": {
      "type": "integer",
      "minimum": 1,
      "title": "Episode number"
    },
    "season": {
      "type": "integer",
      "minimum": 1,
      "title": "Season"
    },
    "transcript": {
      "type": "string",
      "title": "Transcript",
      "x-hm-field": "richtext"
    }
  },
  "x-hm-order": [
    "audio",
    "duration",
    "episode_number",
    "season",
    "transcript"
  ]
}`

func podcastDoc(t *testing.T, schema, attrs string) map[string]any {
	t.Helper()
	ent := settingsTypedEntity("episode", `{}`, schema)
	ent.Attributes = []byte(attrs)
	doc, err := GenerateJSONLD(ent, "https://e.com")
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestSchemaOrgPodcastEpisode(t *testing.T) {
	if !IsAllowedSchemaOrgType("PodcastEpisode") {
		t.Fatal("PodcastEpisode is not an allowed schema.org type")
	}

	doc := podcastDoc(t, episodeSchema, `{"audio":"/media/ep1.mp3","duration":2530}`)
	if doc["@type"] != "PodcastEpisode" {
		t.Errorf("@type = %v", doc["@type"])
	}
	want := map[string]any{"@type": "AudioObject", "contentUrl": "https://e.com/media/ep1.mp3", "encodingFormat": "audio/mpeg"}
	if !reflect.DeepEqual(doc["associatedMedia"], want) {
		t.Errorf("associatedMedia = %v, want %v", doc["associatedMedia"], want)
	}
	if doc["duration"] != "PT42M10S" {
		t.Errorf("duration = %v", doc["duration"])
	}

	for _, tc := range []struct{ attrs, want string }{
		{`{"duration":3600}`, "PT1H"},
		{`{"duration":59}`, "PT59S"},
		{`{"duration":0}`, ""},
		{`{"duration":12.5}`, ""},
	} {
		got, _ := podcastDoc(t, episodeSchema, tc.attrs)["duration"].(string)
		if got != tc.want {
			t.Errorf("%s: duration = %q, want %q", tc.attrs, got, tc.want)
		}
	}

	doc = podcastDoc(t, episodeSchema, `{"audio":"https://cdn.example.org/x.m4a"}`)
	m, _ := doc["associatedMedia"].(map[string]any)
	if m["contentUrl"] != "https://cdn.example.org/x.m4a" || m["encodingFormat"] != "audio/mp4" {
		t.Errorf("absolute audio = %v", m)
	}
	if _, ok := podcastDoc(t, episodeSchema, `{"audio":""}`)["associatedMedia"]; ok {
		t.Error("empty audio produced associatedMedia")
	}

	// A string duration keeps the existing pass-through.
	if got := podcastDoc(t, episodeSchema, `{"duration":"PT5M"}`)["duration"]; got != "PT5M" {
		t.Errorf("string duration = %v", got)
	}

	// An explicit annotation wins over the defaults.
	explicit := strings.Replace(episodeSchema, `"x-media": true,`, `"x-media": true, "x-schema-org-property": "audio",`, 1)
	doc = podcastDoc(t, explicit, `{"audio":"/media/ep1.mp3"}`)
	if _, ok := doc["associatedMedia"]; ok || doc["audio"] != "/media/ep1.mp3" {
		t.Errorf("explicit annotation did not win: %v", doc)
	}
}
