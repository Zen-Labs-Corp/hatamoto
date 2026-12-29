package designcheck

import (
	"go/parser"
	"go/token"
	"testing"
)

// Self-tests of the TestPublicLiterals walkers on small in-memory inputs: each
// case names a shape the walker must report (or must let through).

type selfCase struct {
	name string
	src  string
	want []string // hit texts, in order
}

func hitTexts(hits []literalHit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Text)
	}
	return out
}

func checkSelf(t *testing.T, c selfCase, got []literalHit) {
	t.Helper()
	g := hitTexts(got)
	if len(g) != len(c.want) {
		t.Fatalf("%s: hits %q, want %q", c.name, g, c.want)
	}
	for i := range g {
		if g[i] != c.want[i] {
			t.Fatalf("%s: hits %q, want %q", c.name, g, c.want)
		}
	}
}

var selfCat = map[string]bool{"Close": true, "Can't see it?": true, "That password is not right. Try again.": true}

func goProseSelf(t *testing.T, src string) []literalHit {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return goProseFile(fset, f, "server/x.go", selfCat)
}

func TestPublicLiteralsSelfGoProse(t *testing.T) {
	for _, c := range []selfCase{
		{"catalog text is a hit", `package p
var _ = page{Error: "That password is not right. Try again."}`, []string{"That password is not right. Try again."}},
		{"Sprintf is scanned", `package p
func f() string { return fmt.Sprintf("Page %d of %d", 1, 2) }`, []string{"Page %d of %d"}},
		{"struct tag is skipped", "package p\ntype T struct {\n\tA string `Some words here`\n}", nil},
		{"literal next to a struct tag is a hit", "package p\ntype T struct {\n\tA string `Some words here`\n}\nvar _ = \"Another sentence here\"", []string{"Another sentence here"}},
		{"log call is skipped", `package p
func f() { log.Warn("Could not reach the server") }`, nil},
	} {
		checkSelf(t, c, goProseSelf(t, c.src))
	}
}

func TestPublicLiteralsSelfTemplates(t *testing.T) {
	for _, c := range []selfCase{
		{"catalog text in plain markup is a hit", `<button>Close</button>`, []string{"Close"}},
		{"catalog text in an attribute is a hit", `<a aria-label="Close">x</a>`, []string{"Close"}},
		{"attribute with an action and text is a hit", `<a aria-label="Close {{.Name}}">x</a>`, []string{"Close \x01"}},
		{"attribute with only an action passes", `<a aria-label="{{.Label}}" title="{{.A}} {{.B}}">x</a>`, nil},
		{"else branch of with is a fallback", `<p>{{with .X.CantSee}}{{.}}{{else}}Can't see it?{{end}}</p>`, nil},
		{"else branch of if is a fallback", `{{if .A}}{{.A}}{{else}}<b>Close</b>{{end}}`, nil},
		{"non-catalog text in else is a hit", `{{with .A}}{{.}}{{else}}Nothing here{{end}}`, []string{"Nothing here"}},
		{"catalog text in the with body is a hit", `{{with .A}}Close{{else}}{{.B}}{{end}}`, []string{"\x01Close"}},
		{"else of range is not a fallback", `{{range .A}}{{.}}{{else}}Close{{end}}`, []string{"Close\x01"}},
		{"text after the end is a hit", `{{with .A}}{{.}}{{else}}Close{{end}} Close`, []string{"Close"}},
	} {
		checkSelf(t, c, templateHits("t.html", 1, c.src, selfCat))
	}
}

func TestPublicLiteralsSelfJS(t *testing.T) {
	for _, c := range []selfCase{
		{"catalog text after || is a fallback", `el.textContent = T.close || 'Close';`, nil},
		{"catalog text in a sink is a hit", `el.textContent = 'Close';`, []string{"Close"}},
		{"catalog prose elsewhere is a hit", `var m = 'That password is not right. Try again.';`, []string{"That password is not right. Try again."}},
		{"template literal with text is a hit", "el.textContent = `Image ${i} of ${n}`;", []string{"Image \x01 of \x01"}},
		{"template literal without text passes", "el.textContent = `${i}/${n}`;", nil},
		{"template literal prose is a hit", "var m = `Hello ${name}, welcome back.`;", []string{"Hello \x01, welcome back."}},
		{"ternary branch after a sink", `btn.textContent = open ? 'Close' : 'Menu';`, []string{"Close", "Menu"}},
		{"ternary without a sink passes", `var x = open ? 'Close' : 'Menu';`, nil},
		{"ternary in setAttribute title", `el.setAttribute('title', open ? 'Hide' : 'Show');`, []string{"Hide", "Show"}},
		{"createTextNode", `document.createTextNode('Close');`, []string{"Close"}},
		{"innerHTML", `el.innerHTML = '<span>Close</span>';`, []string{"<span>Close</span>"}},
		{"alt", `img.alt = 'Photo';`, []string{"Photo"}},
		{"value", `input.value = 'Send';`, []string{"Send"}},
		{"+=", `el.textContent += 'Loading';`, []string{"Loading"}},
		{"comparison is not a sink", `if (el.value === 'send') go();`, nil},
	} {
		checkSelf(t, c, jsHits("x.js", c.src, selfCat))
	}
}

func TestPublicLiteralsSelfRowMatch(t *testing.T) {
	sub := literalRow{"a.go", "error", "api", "r"}
	exact := literalRow{"a.go", "=error", "api", "r"}
	for _, c := range []struct {
		row  literalRow
		hit  literalHit
		want bool
	}{
		{sub, literalHit{File: "a.go", Text: "an error occurred"}, true},
		{exact, literalHit{File: "a.go", Text: "error"}, true},
		{exact, literalHit{File: "a.go", Text: "an error occurred"}, false},
		{exact, literalHit{File: "b.go", Text: "error"}, false},
	} {
		if got := rowMatches(c.row, c.hit); got != c.want {
			t.Errorf("rowMatches(%q, %q) = %v, want %v", c.row.Needle, c.hit.Text, got, c.want)
		}
	}
}
