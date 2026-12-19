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

// The blocks below are as Divi 5.20 writes them when it converts a Divi 4 page.
func TestDivi5Modules(t *testing.T) {
	block := func(name, attrs string) string { return "<!-- wp:divi/" + name + " " + attrs + " /-->" }
	for name, c := range map[string]struct {
		in   string
		want string
	}{
		"pricing table": {block("pricing-table", `{"title":{"innerContent":{"desktop":{"value":"Basic"}}},"currencyFrequency":{"innerContent":{"desktop":{"value":{"currency":"$","per":"visit"}}}},"price":{"innerContent":{"desktop":{"value":"49"}}},"content":{"innerContent":{"desktop":{"value":"+Descale"}}}}`),
			`[et_pb_pricing_table title="Basic" currency="$" per="visit" sum="49"]+Descale[/et_pb_pricing_table]`},
		"counter":         {block("counter", `{"barProgress":{"innerContent":{"desktop":{"value":"85"}}},"title":{"innerContent":{"desktop":{"value":"Same day"}}}}`), `[et_pb_counter percent="85"]Same day[/et_pb_counter]`},
		"countdown":       {block("countdown-timer", `{"content":{"advanced":{"dateTime":{"desktop":{"value":"2027-06-30 17:00"}}}}}`), `[et_pb_countdown_timer date_time="2027-06-30 17:00"][/et_pb_countdown_timer]`},
		"social link":     {block("social-media-follow-network", `{"socialNetwork":{"innerContent":{"desktop":{"value":{"title":"facebook","link":"https://www.facebook.com/example","label":"facebook"}}}}}`), `[et_pb_social_media_follow_network social_network="facebook" url="https://www.facebook.com/example"]facebook[/et_pb_social_media_follow_network]`},
		"newsletter text": {block("signup", `{"title":{"innerContent":{"desktop":{"value":"Tips"}}},"content":{"desktop":{"value":"Monthly"}}}`), `[et_pb_signup title="Tips"]Monthly[/et_pb_signup]`},
		"gallery ids":     {block("gallery", `{"image":{"advanced":{"galleryIds":{"desktop":{"value":["5","6"]}}}}}`), `[et_pb_gallery gallery_ids="5,6"][/et_pb_gallery]`},
		"not on phones":   {block("text", `{"module":{"decoration":{"disabledOn":{"phone":{"value":"on"}}}}}`), `[et_pb_text disabled_on="on|off|off"][/et_pb_text]`},
		"not on desktop":  {block("text", `{"module":{"decoration":{"disabledOn":{"desktop":{"value":"on"},"phone":{"value":"off"}}}}}`), `[et_pb_text disabled_on="off|off|on"][/et_pb_text]`},
		"switched off":    {block("text", `{"module":{"decoration":{"disabledOn":{"phone":{"value":"on"},"tablet":{"value":"on"},"desktop":{"value":"on"}}}}}`), `[et_pb_text disabled="on"][/et_pb_text]`},
	} {
		if got := divi5Shortcodes(c.in); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

func TestDivi5ContactForm(t *testing.T) {
	body := `<!-- wp:divi/contact-form {"module":{"advanced":{"successMessage":{"desktop":{"value":"Thanks"}}}},"email":{"advanced":{"receiver":{"desktop":{"value":"owner@example.com"}}},"innerContent":{"desktop":{"value":"%%Name%%"}}},"title":{"innerContent":{"desktop":{"value":"Book"}}},"button":{"innerContent":{"desktop":{"value":{"text":"Send it"}}}}} -->` +
		`<!-- wp:divi/contact-field {"fieldItem":{"advanced":{"id":{"desktop":{"value":"Email"}},"type":{"desktop":{"value":"email"}}},"innerContent":{"desktop":{"value":"Email address"}}}} /-->` +
		`<!-- wp:divi/contact-field {"fieldItem":{"advanced":{"id":{"desktop":{"value":"Type"}},"type":{"desktop":{"value":"select"}},"required":{"desktop":{"value":"off"}},"selectOptions":{"desktop":{"value":[{"value":"Electric","checked":"0","dragID":"-1"},{"value":"Stove [gas]","checked":"0","dragID":"0"}]}}},"innerContent":{"desktop":{"value":"Kettle type"}}}} /-->` +
		`<!-- /wp:divi/contact-form -->`
	src, _, ok := diviSource(&Item{Raw: body}, false)
	root, _, _ := parseDivi(src)
	if !ok || len(root.Kids) != 1 {
		t.Fatalf("source = %s", src)
	}
	m := diviSourceForm(root.Kids[0], "rest", "").Mapped
	if len(m.Fields) != 2 || m.Fields[0].Type != "email" || !m.Fields[0].Required || m.Fields[1].Required || len(m.Fields[1].Options) != 2 || m.Fields[1].Options[1].Value != "Stove [gas]" || m.Submit != "Send it" {
		t.Errorf("form = %+v", m)
	}
	if strings.Contains(src, "owner@example.com") {
		t.Errorf("the notification address is in %s", src)
	}
}
