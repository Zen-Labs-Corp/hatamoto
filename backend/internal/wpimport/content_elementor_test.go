package wpimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"hatamoto.dev/core/internal/entity"
)

func readElementorFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "elementor", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// textWords lists the words of every text node, nodes kept apart.
func textWords(n *xhtml.Node) []string {
	var out []string
	if n.Type == xhtml.TextNode {
		out = strings.Fields(n.Data)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, textWords(c)...)
	}
	return out
}

func TestElementorUnwrapKeepsText(t *testing.T) {
	for _, name := range []string{"page-rest-sections.html", "page-rest-containers.html"} {
		in := readElementorFixture(t, name)
		doc, err := xhtml.Parse(strings.NewReader(in))
		if err != nil {
			t.Fatal(err)
		}
		words := textWords(doc)
		if len(words) < 10 {
			t.Fatalf("%s: fixture has no text", name)
		}
		c := Convert(in, false)
		if len(c.Builders) == 0 || c.Builders[0] != "Elementor" {
			t.Errorf("%s: builders = %v", name, c.Builders)
		}
		clean := entity.SanitizeRichText(c.HTML)
		for _, w := range words {
			if !strings.Contains(clean, w) {
				t.Errorf("%s: word %q lost in %s", name, w, clean)
			}
		}
		for _, bad := range []string{`class="elementor`, "e-con", "elementor-", "<div></div>", "<div>\n</div>"} {
			if strings.Contains(c.HTML, bad) || strings.Contains(clean, bad) {
				t.Errorf("%s: %q left in %s", name, bad, clean)
			}
		}
	}
}

func TestElementorUnwrapKeepsPlainDivs(t *testing.T) {
	got := elementorUnwrap(`<div class="elementor-section note"><div class="keep elementor-x"><p>Hi</p></div></div>`)
	if want := `<div class="keep"><p>Hi</p></div>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func elKinds(els []elElement) []string {
	var out []string
	for _, e := range els {
		out = append(out, e.ElType+":"+e.WidgetType)
	}
	return out
}

func TestElementorFromHTMLSections(t *testing.T) {
	tree, err := elementorFromHTML(readElementorFixture(t, "page-rest-sections.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || tree[0].ElType != "section" || tree[0].ID != "a1b2c3d" || tree[0].IsInner {
		t.Fatalf("top level = %v", elKinds(tree))
	}
	cols := tree[0].Elements
	if len(cols) != 2 || cols[0].ElType != "column" || cols[0].Settings["_column_size"] != 50 {
		t.Fatalf("columns = %v %v", elKinds(cols), cols[0].Settings)
	}
	h := cols[0].Elements[0]
	if h.WidgetType != "heading" || h.Settings["title"] != "Our workshop services" || h.Settings["header_size"] != "h2" {
		t.Errorf("heading = %+v", h)
	}
	if ed, _ := cols[0].Elements[1].Settings["editor"].(string); !strings.Contains(ed, "<p>We build reliable") {
		t.Errorf("editor = %v", cols[0].Elements[1].Settings)
	}
	img := cols[1].Elements[0].Settings["image"].(map[string]any)
	if img["url"] != "https://old.example.test/wp-content/uploads/2025/01/workshop.jpg" || img["alt"] != "Potter at the wheel" {
		t.Errorf("image = %v", img)
	}
	btn := cols[1].Elements[1].Settings
	if btn["text"] != "Book a call" || btn["link"].(map[string]any)["url"] != "https://old.example.test/contact/" {
		t.Errorf("button = %v", btn)
	}
	rest := tree[1].Elements[0].Elements
	if got := strings.Join(elKinds(rest), ","); got != "widget:posts,widget:slides,widget:form" {
		t.Fatalf("widgets = %s", got)
	}
	if html, _ := rest[0].Settings["_html"].(string); !strings.Contains(html, "Kiln notes from spring") {
		t.Errorf("posts = %v", rest[0].Settings)
	}
	if html, _ := rest[1].Settings["_html"].(string); !strings.Contains(html, "Walk in any Saturday morning") {
		t.Errorf("slides = %v", rest[1].Settings)
	}
	if html, _ := rest[2].Settings["_html"].(string); !strings.Contains(html, "Full name") {
		t.Errorf("form = %v", rest[2].Settings)
	}
}

func TestElementorFromHTMLContainers(t *testing.T) {
	tree, err := elementorFromHTML(readElementorFixture(t, "page-rest-containers.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].ElType != "container" || tree[0].IsInner || tree[0].Settings["content_width"] != "full" {
		t.Fatalf("top level = %v %v", elKinds(tree), tree[0].Settings)
	}
	kids := tree[0].Elements
	if len(kids) != 2 || kids[0].WidgetType != "heading" || kids[0].Settings["header_size"] != "h1" || kids[1].ElType != "container" || !kids[1].IsInner {
		t.Fatalf("children = %v", elKinds(kids))
	}
	if kids[1].Settings["content_width"] != "boxed" || kids[1].Settings["flex_direction"] != "column" {
		t.Errorf("inner settings = %v", kids[1].Settings)
	}
	w := kids[1].Elements
	if got := strings.Join(elKinds(w), ","); got != "widget:text-editor,widget:icon-list,widget:counter,widget:accordion" {
		t.Fatalf("widgets = %s", got)
	}
	items := w[1].Settings["icon_list"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["text"] != "Free parking nearby" {
		t.Errorf("icon list = %v", items)
	}
	if w[2].Settings["ending_number"] != "250" || w[2].Settings["title"] != "Happy potters" {
		t.Errorf("counter = %v", w[2].Settings)
	}
	tabs := w[3].Settings["tabs"].([]any)
	if len(tabs) != 2 || tabs[1].(map[string]any)["tab_title"] != "Glazing days" ||
		!strings.Contains(tabs[1].(map[string]any)["tab_content"].(string), "Kiln firing") {
		t.Errorf("tabs = %v", tabs)
	}
}

func TestElementorFromHTMLBounds(t *testing.T) {
	if _, err := elementorFromHTML(`<p>no builder here</p>`); err == nil {
		t.Error("plain html: want an error")
	}
	deep := strings.Repeat(`<div class="e-con">`, 200) + "x" + strings.Repeat("</div>", 200)
	tree, err := elementorFromHTML(deep)
	if err == nil {
		d := 0
		for n := tree; len(n) > 0; n = n[0].Elements {
			d++
		}
		if d > maxElementorHTMLDepth+1 {
			t.Errorf("walked %d levels", d)
		}
	}
	_ = elementorUnwrap(deep)
	big := `<div class="elementor-section">` + strings.Repeat("a ", 3<<19) + `</div>`
	if _, err := elementorFromHTML(big); err == nil {
		t.Error("3 MiB page: want an error")
	}
	if got := elementorUnwrap(big); got != big {
		t.Error("3 MiB page: want it returned unchanged")
	}
}
