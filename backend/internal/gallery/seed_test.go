package gallery

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestSeedLoad_FileAndDirForms(t *testing.T) {
	for _, path := range []string{"testdata/seed", "testdata/seed/seed.json"} {
		s, err := LoadSeed(path)
		if err != nil {
			t.Fatalf("LoadSeed(%q): %v", path, err)
		}
		if s.Site.Name != "Sample Journal" || len(s.Posts) != 3 || len(s.Pages) != 2 || len(s.Categories) != 2 {
			t.Errorf("%q: unexpected content: %+v", path, s.Site)
		}
		if !s.Pages[0].Home || len(s.Pages[0].Sections) != 1 {
			t.Errorf("%q: home page not read: %+v", path, s.Pages[0])
		}
		if s.Posts[0].DaysAgo == nil || *s.Posts[0].DaysAgo != 3 {
			t.Errorf("%q: days_ago not read", path)
		}
		if s.Menus["header"][1].Children[0].URL != "https://example.test/" {
			t.Errorf("%q: menu children not read", path)
		}
		if filepath.Base(s.Dir) != "seed" || !filepath.IsAbs(s.Dir) {
			t.Errorf("%q: Dir = %q", path, s.Dir)
		}
	}
}

func TestSeedLoad_SkippedListsUnsupportedKeys(t *testing.T) {
	s, err := LoadSeed("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"schemas", "comments"}; !reflect.DeepEqual(s.Skipped, want) {
		t.Errorf("Skipped = %v, want %v", s.Skipped, want)
	}
}

func TestSeedLoad_Errors(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) string {
		p := filepath.Join(dir, "seed.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := LoadSeed(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing path must fail")
	}
	if _, err := LoadSeed(write(`{not json`)); err == nil {
		t.Error("bad json must fail")
	}
	if _, err := LoadSeed(write(`{"owner":{},"site":{}}`)); err == nil {
		t.Error("missing owner email and site name must fail")
	}
	big := `{"owner":{"email":"a@b.test"},"site":{"name":"x"},"pad":"` + strings.Repeat("a", maxSeedBytes) + `"}`
	if _, err := LoadSeed(write(big)); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("oversized seed error = %v", err)
	}
	s, err := LoadSeed(write(`{"owner":{"email":"a@b.test"},"site":{"name":"x"},"mystery":1}`))
	if err != nil || !reflect.DeepEqual(s.Skipped, []string{"mystery"}) {
		t.Errorf("unknown key: %v, %v", s, err)
	}
}

func TestSeedMediaBytes_GeneratedPNGHasSize(t *testing.T) {
	s, err := LoadSeed("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"arcs", "dots", "stripes", "grid", ""} {
		m := s.Media[0]
		m.Style = style
		b, mime, err := s.MediaBytes(m)
		if err != nil || mime != "image/png" {
			t.Fatalf("%q: %v %q", style, err, mime)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width != 64 || cfg.Height != 40 {
			t.Fatalf("%q: decoded %+v, %v", style, cfg, err)
		}
	}
	if _, _, err := s.MediaBytes(SeedMedia{Name: "x", W: 10, H: 10, Colours: []string{"red"}}); err == nil {
		t.Error("bad colour must fail")
	}
	if _, _, err := s.MediaBytes(SeedMedia{Name: "x", W: 99999, H: 10, Colours: []string{"#000000"}}); err == nil {
		t.Error("huge size must fail")
	}
}

func TestSeedMediaBytes_FileConfinedToBundle(t *testing.T) {
	s, err := LoadSeed("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	b, mime, err := s.MediaBytes(s.Media[1])
	if err != nil || mime != "image/png" {
		t.Fatalf("file media: %v %q", err, mime)
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Errorf("committed file is not a PNG: %v", err)
	}
	for _, bad := range []string{"../seed.json", "/etc/passwd", "media/../../seed_test.go", "media/missing.png"} {
		if _, _, err := s.MediaBytes(SeedMedia{Name: "x", File: bad}); err == nil {
			t.Errorf("file %q must be refused", bad)
		}
	}
}

func TestSubstitute_Nested(t *testing.T) {
	in := map[string]any{
		"a": "x {{media:one.png}} y {{media:missing.png}}",
		"b": []any{"{{media:one.png}}", map[string]any{"c": "{{media:one.png}}"}, 7.0},
	}
	got := Substitute(in, map[string]string{"one.png": "/m/one.png"})
	want := map[string]any{
		"a": "x /m/one.png y ",
		"b": []any{"/m/one.png", map[string]any{"c": "/m/one.png"}, 7.0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if in["a"] != "x {{media:one.png}} y {{media:missing.png}}" {
		t.Error("input was modified")
	}
}

func TestPageDoc_Shape(t *testing.T) {
	doc := PageDoc([]SeedSection{{ID: "hero", Type: "hero", Content: map[string]any{"title": "T"}}, {Type: "text"}})
	raw, _ := jsonx.Marshal(doc)
	const want = `{"nodes":[` +
		`{"c":[{"id":"hero","p":{"content":{"title":"T"},"type":"hero"},"t":"component"}],"id":"c-hero","p":{"tag":"section","v1":true},"t":"container"},` +
		`{"c":[{"id":"s2","p":{"content":{},"type":"text"},"t":"component"}],"id":"c-s2","p":{"tag":"section","v1":true},"t":"container"}],"v":2}`
	if string(raw) != want {
		t.Errorf("PageDoc =\n%s\nwant\n%s", raw, want)
	}
}
