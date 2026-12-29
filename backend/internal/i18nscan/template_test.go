package i18nscan

import (
	"reflect"
	"strings"
	"testing"
)

func scanTpl(t *testing.T, src string) ([]Literal, []Ref) {
	t.Helper()
	l, r, err := ScanTemplate("web/admin/pages/x.html", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return l, r
}

func kinds(l []Literal) []string {
	var k []string
	for _, x := range l {
		k = append(k, x.Kind)
	}
	return k
}

func TestScanTemplateText(t *testing.T) {
	l, _ := scanTpl(t, `<p>Hello {{.Name}}</p>`)
	if len(l) != 1 || l[0].Kind != "text" || l[0].Text != "Hello {{}}" || l[0].Line != 1 {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateAttrs(t *testing.T) {
	l, _ := scanTpl(t, `<input placeholder="Search" title="{{.T}}" class="wide">`)
	if len(l) != 1 || l[0].Kind != "attr:placeholder" || l[0].Text != "Search" {
		t.Fatalf("literals = %+v", l)
	}
	l, _ = scanTpl(t, `<a title="Open {{.X}}" {{if .On}}data-label="On"{{end}}>x1</a>`)
	if got := kinds(l); !reflect.DeepEqual(got, []string{"attr:data-label", "attr:title", "text"}) {
		t.Fatalf("kinds = %v", got)
	}
}

func TestScanTemplateBranches(t *testing.T) {
	l, _ := scanTpl(t, `{{if .X}}<b>On</b>{{else}}<b>Off</b>{{end}}`)
	if len(l) != 2 {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateSkipsScriptStyleAndEntities(t *testing.T) {
	l, _ := scanTpl(t, `<script>var a = "x y";</script><style>.a{}</style><p>&middot;</p><!-- Some comment -->`)
	if len(l) != 0 {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateDefine(t *testing.T) {
	l, _ := scanTpl(t, `{{define "x"}}<h1>Title</h1>{{end}}`)
	if len(l) != 1 || l[0].Text != "Title" {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateArgs(t *testing.T) {
	l, _ := scanTpl(t, `{{template "hm/field" dict "ID" "a-b" "Label" "Save draft" "Kind" "Primary" "Href" "/x y" "Name" (dict "Label" "Nested")}}`)
	if got := kinds(l); !reflect.DeepEqual(got, []string{"arg:Label", "arg:Label"}) {
		t.Fatalf("kinds = %v (%+v)", got, l)
	}
	l, _ = scanTpl(t, `{{printf "%d items" .N}}`)
	if len(l) != 1 || l[0].Kind != "printf" {
		t.Fatalf("printf = %+v", l)
	}
	l, _ = scanTpl(t, `{{if eq .Kind "draft"}}{{end}}{{printf "%d" .N}}`)
	if len(l) != 0 {
		t.Fatalf("technical strings counted: %+v", l)
	}
}

func TestScanTemplateRefs(t *testing.T) {
	l, r := scanTpl(t, "<p>\n{{tr . \"admin.t.save\"}}{{trData . \"admin.t.more\"}}{{trText . \"admin.t.it\"}}</p>")
	if len(l) != 0 {
		t.Fatalf("literals = %+v", l)
	}
	want := []Ref{{ID: "admin.t.save", File: "web/admin/pages/x.html", Line: 2}, {ID: "admin.t.more", File: "web/admin/pages/x.html", Line: 2}, {ID: "admin.t.it", File: "web/admin/pages/x.html", Line: 2}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("refs = %+v", r)
	}
}

func TestScanTemplateLine(t *testing.T) {
	l, _ := scanTpl(t, "<div>\n  {{.A}}\n  <p>\n   Third</p></div>")
	if len(l) != 1 || l[0].Line != 4 {
		t.Fatalf("literals = %+v", l)
	}
	l, _ = scanTpl(t, "<div>\n\n<p>Third</p></div>")
	if len(l) != 1 || l[0].Line != 3 {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateParseError(t *testing.T) {
	_, _, err := ScanTemplate("web/admin/pages/bad.html", []byte(`{{if .X}}<p>x</p>`))
	if err == nil || !strings.Contains(err.Error(), "web/admin/pages/bad.html") {
		t.Fatalf("err = %v", err)
	}
}

func TestScanTemplatesCountByDir(t *testing.T) {
	root := t.TempDir()
	write(t, root, "web/admin/pages/a.html", `<p>Hi</p>`)
	write(t, root, "web/admin/pages/b.html", `<p>Yo</p><p>Hey</p>`)
	write(t, root, "web/admin/partials/c.html", `<p>Ok</p>`)
	write(t, root, "web/admin/js/ignored.js", `"Not scanned"`)
	l, _, err := ScanTemplates(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"web/admin/pages": 3, "web/admin/partials": 1}
	if got := CountByDir(l); !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %v", got)
	}
	l2, _, _ := ScanTemplates(root)
	if !reflect.DeepEqual(l, l2) {
		t.Fatal("two runs differ")
	}
	if l, r, err := ScanTemplates(t.TempDir()); l != nil || r != nil || err != nil {
		t.Fatalf("missing dir: %v %v %v", l, r, err)
	}
}

func TestScanTemplateNoscript(t *testing.T) {
	l, _ := scanTpl(t, "<noscript>\n<meta http-equiv=\"refresh\" content=\"{{.R}}\"><p title=\"Wait\">Please wait</p></noscript>")
	if got := kinds(l); !reflect.DeepEqual(got, []string{"attr:title", "text"}) || l[0].Line != 2 {
		t.Fatalf("literals = %+v", l)
	}
}

func TestScanTemplateProseContext(t *testing.T) {
	for _, c := range []struct {
		src   string
		kinds []string
	}{
		{`{{template "hm/field" dict "Help" (or (and .Lost "Enter it again.") "Stays on the server.")}}`, []string{"arg:Help", "arg:Help"}},
		{`{{template "x" dict "Label" (cond (eq .S "spam") "Not spam" "Mark as spam")}}`, []string{"arg:Label", "arg:Label"}},
		{`{{$f := .F}}{{or $f.Title $f.Name "New field"}}`, []string{"action"}},
		{`{{template "hm/secretgone" "This key was shown once."}}`, []string{"template"}},
		{`{{$t := "Switch theme"}}`, []string{"action"}},
		{`{{if eq .Kind "Draft"}}{{end}}`, nil},
		{`{{if or .A "Yes"}}{{end}}`, nil},
		{`{{template "x" dict "Class" (or .C "Big Box")}}`, nil},
		{`{{icon (or .Icon "Check")}}`, nil},
		{`{{template "x" (or .A "Some text")}}`, []string{"template"}},
		{`{{(cond .A "Enabled" "Disabled")}}`, []string{"action", "action"}},
		{`{{with (or .Note "No note yet.")}}{{end}}`, []string{"action"}},
		{`{{if (or .A "Yes")}}{{end}}`, nil},
		{`{{.Vals.Get "Some key"}}`, nil},
		{`{{(index .Cols 0).Label}}`, nil},
	} {
		l, _ := scanTpl(t, c.src)
		if got := kinds(l); !reflect.DeepEqual(got, c.kinds) {
			t.Errorf("%s: kinds = %v, want %v", c.src, got, c.kinds)
		}
	}
}

func TestScanTemplateScriptRefs(t *testing.T) {
	_, r := scanTpl(t, `<p{{with trScript . "admin.t.a" "admin.t.b"}} data-hm-t="{{.}}"{{end}}></p>`)
	want := []Ref{{ID: "admin.t.a", File: "web/admin/pages/x.html", Line: 1, Script: true}, {ID: "admin.t.b", File: "web/admin/pages/x.html", Line: 1, Script: true}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("refs = %+v", r)
	}
}
