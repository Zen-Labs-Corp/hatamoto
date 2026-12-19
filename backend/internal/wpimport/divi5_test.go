package wpimport

import (
	"strings"
	"testing"
)

// divi5Body is a page in the shape Divi 5 saves it, block JSON escapes included.
const divi5Body = `<!-- wp:divi/placeholder -->` +
	`<!-- wp:divi/section {"module":{"decoration":{"background":{"desktop":{"value":{"color":"#1b4d6b"}}},"spacing":{"desktop":{"value":{"padding":{"top":"64px","right":"","bottom":"64px","left":"","syncVertical":"on"}}}}}},"builderVersion":"5.1.0"} -->` +
	`<!-- wp:divi/row {"builderVersion":"5.1.0"} -->` +
	`<!-- wp:divi/column {"module":{"advanced":{"type":{"desktop":{"value":"1_2"}}}}} -->` +
	`<!-- wp:divi/heading {"title":{"innerContent":{"desktop":{"value":"Kettles \u0026 urns"}},"decoration":{"font":{"font":{"desktop":{"value":{"headingLevel":"h1","color":"$variable({\u0022type\u0022:\u0022color\u0022,\u0022value\u0022:{\u0022name\u0022:\u0022gcid-x\u0022}})$"}}}}}}} /-->` +
	`<!-- wp:divi/text {"content":{"innerContent":{"desktop":{"value":"\u003cp\u003eFixed \u003ca href=\u0022/services/\u0022\u003ethe same day\u003c/a\u003e\u003c/p\u003e"}}}} /-->` +
	`<!-- wp:divi/button {"button":{"innerContent":{"desktop":{"value":{"linkUrl":"/contact/","text":"Book \u0022now\u0022","linkTarget":"on"}}}}} /-->` +
	`<!-- /wp:divi/column -->` +
	`<!-- wp:divi/column {"module":{"advanced":{"type":{"desktop":{"value":"1_2"}}}}} -->` +
	`<!-- wp:divi/image {"image":{"innerContent":{"desktop":{"value":{"src":"https://old.example.test/k.jpg","alt":"Kettle","id":"7"}}}}} /-->` +
	`<!-- wp:divi/group {"module":{"decoration":{"background":{"desktop":{"value":{"color":"#ffffff"}}}}}} -->` +
	`<!-- wp:divi/blurb {"title":{"innerContent":{"desktop":{"value":{"text":"Electric"}}}},"content":{"innerContent":{"desktop":{"value":"\u003cp\u003eElements [large]\u003c/p\u003e"}}},"imageIcon":{"innerContent":{"desktop":{"value":{"useIcon":"on","icon":{"unicode":"\u0026#xe035;","type":"divi"}}}}}} /-->` +
	`<!-- wp:divi/icon {"icon":{"innerContent":{"desktop":{"value":{"unicode":"\u0026#xe035;","type":"divi","weight":"400"}}}}} /-->` +
	`<!-- wp:divi/link {"content":{"innerContent":{"desktop":{"value":{"text":"Price list","linkUrl":"/prices/"}}}}} /-->` +
	`<!-- /wp:divi/group -->` +
	`<!-- /wp:divi/column --><!-- /wp:divi/row -->` +
	`<!-- wp:divi/row --><!-- wp:divi/column {"module":{"advanced":{"type":{"desktop":{"value":"4_4"}}}}} -->` +
	`<!-- wp:divi/accordion --><!-- wp:divi/accordion-item {"title":{"innerContent":{"desktop":{"value":"How long?"}}},"content":{"innerContent":{"desktop":{"value":"\u003cp\u003eOne hour.\u003c/p\u003e"}}}} /--><!-- /wp:divi/accordion -->` +
	`<!-- wp:divi/global-layout {"globalModule":"12","blockName":"divi/button","localAttrs":{"button":{"innerContent":{"desktop":{"value":{"linkUrl":"/hours/","text":"Hours"}}}}}} /-->` +
	`<!-- wp:divi/unheard-of {"title":{"innerContent":{"desktop":{"value":"New module"}}},"caption":{"innerContent":{"desktop":{"value":"Its words"}}}} /-->` +
	`<!-- /wp:divi/column --><!-- /wp:divi/row --><!-- /wp:divi/section --><!-- /wp:divi/placeholder -->`

func TestDivi5BecomesABuilderPage(t *testing.T) {
	body, raw, ok := diviSource(&Item{Content: divi5Body}, true)
	if !ok || !raw {
		t.Fatal("a Divi 5 body is not seen as Divi")
	}
	doc, st := diviTestDoc(t, body, diviEnv{raw: raw})
	got := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(mustJSON(t, doc.Nodes))
	for _, w := range []string{`"bg":"#1b4d6b"`, `"pt":"space-10"`, `"t":"columns"`, `"level":1`, `Kettles & urns`, `the same day</a>`, `"href":"/contact/"`,
		`https://old.example.test/k.jpg`, `"alt":"Kettle"`, `"bg":"#ffffff"`, `"text":"Electric"`, "Elements [large]", "Price list</a>", "/prices/",
		`"t":"accordion"`, "How long?", "One hour.", `"text":"Hours"`, "New module", "Its words"} {
		if !strings.Contains(got, w) {
			t.Errorf("lost %s in %s", w, got)
		}
	}
	for _, bad := range []string{"$variable", "wp:divi", "[et_pb", "%22", "e035"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q left in %s", bad, got)
		}
	}
	if sec, box := doc.Nodes[0], diviFind(doc.Nodes[0].C, "container"); sec.S["base"]["color"] != "#ffffff" || !strings.Contains(mustJSON(t, box), `"bg":"#ffffff","color":"#111827"`) {
		t.Errorf("text on the dark section, then in the white box: %v, %s", sec.S, mustJSON(t, box))
	}
	if len(st.Dropped) != 1 || st.Dropped[0] != "et_pb_unheard_of" {
		t.Errorf("dropped = %v, want the unknown module only", st.Dropped)
	}
}

func TestDivi5PostKeepsItsText(t *testing.T) {
	got := Convert(divi5Body, true).HTML
	for _, w := range []string{"<h1>Kettles", "the same day</a>", `href="/contact/"`, "k.jpg", "Electric", "Price list", "How long?", "One hour.", "Its words"} {
		if !strings.Contains(got, w) {
			t.Errorf("lost %s in %s", w, got)
		}
	}
	if strings.Contains(got, "wp:divi") || strings.Contains(got, "et_pb") {
		t.Errorf("source markup left in %s", got)
	}
}

func TestDivi5OddInput(t *testing.T) {
	for _, s := range []string{
		`<!-- wp:divi/text {"content": -->`, `<!-- wp:divi/text {"content":"x"} /-->`, `<!-- /wp:divi/section -->`, `<!-- wp:divi/section -->`,
		`<!-- wp:divi/global-layout {"blockName":"divi/global-layout"} /-->`, `<!-- wp:divi/text {"content":{"innerContent":{"desktop":{"value":7}}}} /-->`,
	} {
		if got := Convert(s, true).HTML; strings.Contains(got, "[et_pb") {
			t.Errorf("Convert(%q) = %q", s, got)
		}
	}
	core := "<!-- wp:paragraph --><p>Kept</p><!-- /wp:paragraph -->"
	if got := Convert(core+`<!-- wp:divi/text {"content":{"innerContent":{"desktop":{"value":"\u003cp\u003eToo\u003c/p\u003e"}}}} /-->`, true).HTML; !strings.Contains(got, "Kept") || !strings.Contains(got, "Too") {
		t.Errorf("mixed body = %q", got)
	}
}
