package schemaimpact

import (
	"slices"
	"testing"
	"testing/fstest"
)

func scan(t *testing.T, files map[string]string) []Ref {
	t.Helper()
	m := fstest.MapFS{}
	for k, v := range files {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	refs, err := ScanFS(m)
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

func has(refs []Ref, want Ref) bool { return slices.Contains(refs, want) }

func TestScanFSScopedLayout(t *testing.T) {
	refs := scan(t, map[string]string{
		"layouts/single-event.html": "<h1>{{.Title}}</h1>\n<p>{{.Attrs.venue}} {{index .Attrs \"seats\"}}</p>\n",
	})
	if !has(refs, Ref{File: "layouts/single-event.html", Line: 2, Field: "venue", Schema: "event", Certain: true}) {
		t.Fatalf("venue missing: %+v", refs)
	}
	if !has(refs, Ref{File: "layouts/single-event.html", Line: 2, Field: "seats", Schema: "event", Certain: true}) {
		t.Fatalf("seats missing: %+v", refs)
	}
}

func TestScanFSUnscoped(t *testing.T) {
	refs := scan(t, map[string]string{
		"layouts/single.html":  "{{.Attrs.venue}}",
		"partials/jobs.html":   "{{range $j := .Items}}{{$j.Attrs.version}}{{end}}",
		"layouts/archive-a.go": "{{.Attrs.skipped}}",
	})
	if !has(refs, Ref{File: "layouts/single.html", Line: 1, Field: "venue"}) {
		t.Fatalf("%+v", refs)
	}
	if !has(refs, Ref{File: "partials/jobs.html", Line: 1, Field: "version"}) {
		t.Fatalf("%+v", refs)
	}
	if len(refs) != 2 {
		t.Fatalf("non-html file was read: %+v", refs)
	}
}

func TestScanFSQueries(t *testing.T) {
	refs := scan(t, map[string]string{
		"layouts/home.html": "a\n{{query (dict \"schema\" \"event\" \"attr\" \"city\" \"order\" \"attr:starts\")}}\n{{attrValues \"job\" \"remote\"}}",
	})
	for _, w := range []Ref{
		{File: "layouts/home.html", Line: 2, Field: "city", Schema: "event", Certain: true},
		{File: "layouts/home.html", Line: 2, Field: "starts", Schema: "event", Certain: true},
		{File: "layouts/home.html", Line: 3, Field: "remote", Schema: "job", Certain: true},
	} {
		if !has(refs, w) {
			t.Errorf("missing %+v in %+v", w, refs)
		}
	}
}

func TestScanFSOptOut(t *testing.T) {
	refs := scan(t, map[string]string{
		"layouts/single-event.html": "{{.Attrs.a}}\n{{.Attrs.b}} {{/* hm:schema-impact ignore */}}\n{{.Attrs.c}}",
		"layouts/single-job.html":   "{{/* hm:schema-impact ignore-file */}}\n{{.Attrs.x}}",
	})
	if len(refs) != 2 || refs[0].Field != "a" || refs[1].Field != "c" {
		t.Fatalf("%+v", refs)
	}
}
