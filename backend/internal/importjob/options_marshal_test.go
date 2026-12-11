package importjob

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

// nil Types means "all post types" and must stay absent in the stored column;
// an empty, non-nil list means "none" and must be written as [].
func TestStoredOptionsKeepTypesMeaning(t *testing.T) {
	all := DefaultOptions()
	b, err := jsonx.Marshal(stored{Kind: KindREST, Options: &all})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"kind":"rest","url":"","user":"","wizard":{"drafts":true,"media":true,"menus":true,"keep_patterns":false,"keep_edited":false,"no_seo_live":false}}`; string(b) != want {
		t.Fatalf("all types = %s\nwant %s", b, want)
	}
	none := Options{Types: []string{}}
	b, err = jsonx.Marshal(stored{Kind: KindREST, Options: &none})
	if err != nil {
		t.Fatal(err)
	}
	var back stored
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if back.Options == nil || back.Options.Types == nil || len(back.Options.Types) != 0 {
		t.Fatalf("none did not survive: %s -> %#v", b, back.Options)
	}
}

// The feed choices survive the stored column, and an old row without them
// reads back as the defaults.
func TestStoredOptionsKeepFeedChoices(t *testing.T) {
	o := DefaultOptions()
	o.Schema, o.Fields, o.CopyAudio = "episode", map[string]string{"guid": "guid", "season": "season"}, true
	b, err := jsonx.Marshal(stored{Kind: KindFile, Options: &o})
	if err != nil {
		t.Fatal(err)
	}
	var back stored
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if got := back.Options; got == nil || got.Schema != "episode" || !got.CopyAudio || got.Fields["season"] != "season" || len(got.Fields) != 2 {
		t.Fatalf("feed choices did not survive: %s -> %#v", b, got)
	}
	def := DefaultOptions()
	b, err = jsonx.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"schema"`, `"fields"`, `"copy_audio"`} {
		if strings.Contains(string(b), k) {
			t.Errorf("default options carry %s: %s", k, b)
		}
	}
}
