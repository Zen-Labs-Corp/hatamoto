package render

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestEntryListThemeOverride(t *testing.T) {
	render := func(e *Engine) string {
		t.Helper()
		v := minimalView()
		v.Sections = []Section{{ID: "sec-el", Type: "entry_list", Content: map[string]any{"schema": "post"}}}
		var buf bytes.Buffer
		if err := e.RenderPage(&buf, v); err != nil {
			t.Fatal(err)
		}
		return mainInner(t, buf.String())
	}
	override := os.DirFS("testdata/themes/entry-list-override")

	over, err := New(Options{Layers: []fs.FS{override}, Data: &loopData{n: 2}})
	if err != nil {
		t.Fatal(err)
	}
	got := render(over)
	if !strings.Contains(got, `class="custom-entries"`) || strings.Count(got, `class="custom-entry"`) != 2 || strings.Contains(got, "hm-entry-list") {
		t.Fatalf("override not used:\n%s", got)
	}

	def, err := New(Options{Data: &loopData{n: 3}})
	if err != nil {
		t.Fatal(err)
	}
	got = render(def)
	if !strings.Contains(got, "hm-entry-list") || strings.Contains(got, "custom-entries") {
		t.Fatalf("default not used:\n%s", got)
	}

	th, err := LoadTheme(Chain{override, DefaultFS()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(th.Sections["entry_list"].Template, "custom-entries") || th.Sections["entry_list"].Schema == nil {
		t.Fatal("override template with the default schema expected")
	}
	th, err = LoadTheme(Chain{DefaultFS()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(th.Sections["entry_list"].Template, "hm-entry-list") {
		t.Fatal("default template expected")
	}
}
