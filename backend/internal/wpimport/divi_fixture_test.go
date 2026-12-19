package wpimport

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func diviFixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/divi/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func diviWXRDump(t *testing.T) *Dump {
	t.Helper()
	d, err := ParseWXR(bytes.NewReader(diviFixtureBytes(t, "divi.wxr.xml")), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func diviRESTDump(t *testing.T) *Dump {
	t.Helper()
	routes := map[string][]byte{
		"/wp/v2/pages": diviFixtureBytes(t, "rest-pages.json"),
		"/wp/v2/posts": diviFixtureBytes(t, "rest-posts.json"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		switch route {
		case "/", "":
			fmt.Fprint(w, `{"name":"Site","url":"http://x","namespaces":["wp/v2"]}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","rest_base":"posts"},"page":{"slug":"page","rest_base":"pages"}}`)
		case "/wp/v2/taxonomies":
			fmt.Fprint(w, `{}`)
		default:
			if b, ok := routes[route]; ok && r.URL.Query().Get("page") != "2" {
				_, _ = w.Write(b)
				return
			}
			fmt.Fprint(w, `[]`)
		}
	}))
	t.Cleanup(srv.Close)
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func diviItemByID(t *testing.T, d *Dump, id string) *Item {
	t.Helper()
	for i := range d.Items {
		if d.Items[i].ID == id {
			return &d.Items[i]
		}
	}
	t.Fatalf("item %s not in the dump (%d items, warnings %q)", id, len(d.Items), d.Warnings)
	return nil
}

// diviFixtureEnv resolves media against a fake library, so a source URL maps
// to /media/<file> whatever the source.
func diviFixtureEnv(media map[string]Media, forms map[string]string) diviEnv {
	return diviEnv{
		media:    media,
		forms:    forms,
		mediaURL: func(u string) string { return "/media/" + path.Base(u) },
		rewrite:  func(h string) string { return h },
		href:     func(u string) string { return u },
	}
}

// diviPageDoc builds the page doc of the item as the importer does and
// returns it as JSON with the stats.
func diviPageDoc(t *testing.T, d *Dump, media map[string]Media, wpID string) ([]byte, diviStats) {
	t.Helper()
	it := diviItemByID(t, d, wpID)
	body, raw, ok := diviSource(it, d.RawBodies)
	if !ok {
		t.Fatalf("item %s has no Divi body", wpID)
	}
	root, parsed, _ := parseDivi(body)
	if !parsed {
		t.Fatalf("item %s does not parse", wpID)
	}
	forms := map[string]string{}
	var walk func(*diviNode)
	walk = func(n *diviNode) {
		for _, k := range n.Kids {
			if k.Name == "et_pb_contact_form" {
				forms[formRef{Plugin: PluginDivi, ID: diviFormID(k)}.Key()] = "contact"
			}
			walk(k)
		}
	}
	walk(root)
	env := diviFixtureEnv(media, forms)
	env.raw = raw
	doc, st, reason := diviDoc(root, env)
	if reason != "" {
		t.Fatalf("item %s: reason %q", wpID, reason)
	}
	if err := diviCheckDoc(doc); err != nil {
		t.Fatalf("item %s: %v", wpID, err)
	}
	out, err := jsonx.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out, st
}

// A2: the REST and the WXR import of the same site give the same page docs.
func TestDiviFixtureRESTEqualsWXR(t *testing.T) {
	wxr, rest := diviWXRDump(t), diviRESTDump(t)
	media := MediaByID(wxr.Media)
	for _, id := range []string{"10", "11", "12"} {
		a, _ := diviPageDoc(t, wxr, media, id)
		b, _ := diviPageDoc(t, rest, media, id)
		if !bytes.Equal(a, b) {
			t.Errorf("page %s differs:\nwxr:  %s\nrest: %s", id, a, b)
		}
	}
}

// A1: the About page becomes sections of columns, text, an image and a button.
func TestDiviFixtureAboutShape(t *testing.T) {
	wxr := diviWXRDump(t)
	raw, st := diviPageDoc(t, wxr, MediaByID(wxr.Media), "10")
	var doc struct {
		Nodes []struct {
			T string           `json:"t"`
			C []map[string]any `json:"c"`
		} `json:"nodes"`
	}
	if err := jsonx.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Nodes) < 3 || doc.Nodes[0].T != "container" {
		t.Fatalf("doc = %s", raw)
	}
	var first []map[string]any // what the section's centred box holds
	if len(doc.Nodes[0].C) == 1 {
		box, _ := doc.Nodes[0].C[0]["c"].([]any)
		for _, x := range box {
			m, _ := x.(map[string]any)
			first = append(first, m)
		}
	}
	if len(first) != 2 || first[0]["t"] != "columns" || first[1]["t"] != "button" {
		t.Fatalf("first section = %v", first)
	}
	cols, _ := first[0]["c"].([]any)
	if p, _ := first[0]["p"].(map[string]any); len(cols) != 2 || p["count"] != float64(2) {
		t.Fatalf("columns = %v", first[0])
	}
	s := string(raw)
	for _, want := range []string{`"t":"heading"`, `"t":"richtext"`, `"t":"image"`, `"t":"button"`, `"t":"accordion"`, "/media/hero.jpg"} {
		if !strings.Contains(s, want) {
			t.Errorf("doc lacks %s", want)
		}
	}
	if strings.Contains(s, "[et_pb_") || strings.Contains(s, "old.example.test") {
		t.Errorf("source markup or host left: %s", s)
	}
	if len(st.Dropped) != 0 {
		t.Errorf("dropped = %v, want none", st.Dropped)
	}
}

// A3: an unknown module keeps its text and is named in the report.
func TestDiviFixtureUnknownModuleText(t *testing.T) {
	wxr := diviWXRDump(t)
	raw, st := diviPageDoc(t, wxr, MediaByID(wxr.Media), "12")
	if !strings.Contains(string(raw), `"t":"html"`) || !strings.Contains(string(raw), "Ada Example") || !strings.Contains(string(raw), "Ada writes the code.") {
		t.Errorf("doc = %s", raw)
	}
	if len(st.Dropped) != 1 || st.Dropped[0] != "et_pb_team_member" {
		t.Fatalf("dropped = %v", st.Dropped)
	}
	d := &DiviResult{}
	d.add(DiviPage{Path: "/team", Mapped: st.Mapped, Dropped: st.Dropped, Layout: true})
	var b strings.Builder
	WriteReportText(&b, &Result{Divi: d})
	if got := b.String(); !strings.Contains(got, "/team") || !strings.Contains(got, "et_pb_team_member (text kept)") {
		t.Errorf("report:\n%s", got)
	}
}

// A5: a post has no builder, so its body is clean HTML with the text kept.
func TestDiviFixturePostIsCleanHTML(t *testing.T) {
	wxr := diviWXRDump(t)
	body, raw, _ := diviSource(diviItemByID(t, wxr, "20"), wxr.RawBodies)
	out := Convert(body, raw).HTML
	if strings.Contains(out, "[et_pb_") || !strings.Contains(out, "Post text kept") || !strings.Contains(out, "Bo Example") {
		t.Errorf("html = %q", out)
	}
}
