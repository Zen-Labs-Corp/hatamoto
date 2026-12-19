package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

func TestDiviDocModulesKeepTheirParts(t *testing.T) {
	const img = "https://old.example.test/p.jpg"
	build := func(inner string) ([]*builder.Node, diviStats) {
		doc, st := diviTestDoc(t, `[et_pb_section][et_pb_row][et_pb_column type="4_4"]`+inner+`[/et_pb_column][/et_pb_row][/et_pb_section]`, diviEnv{})
		return doc.Nodes, st
	}
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"bar counters":   {`[et_pb_counters][et_pb_counter percent="85"]Same day[/et_pb_counter][et_pb_counter percent="60%"]Same week[/et_pb_counter][/et_pb_counters]`, []string{`"value":"85"`, `"label":"Same day"`, `"value":"60"`, `"suffix":"%"`, `"t":"columns"`}},
		"circle counter": {`[et_pb_circle_counter title="Happy" number="97"][/et_pb_circle_counter]`, []string{`"value":"97"`, `"label":"Happy"`, `"suffix":"%"`}},
		"countdown":      {`[et_pb_countdown_timer title="Sale ends" date_time="2027-06-30 17:00"][/et_pb_countdown_timer]`, []string{"Sale ends", "2027-06-30 17:00"}},
		"team member":    {`[et_pb_team_member name="Alex" position="Owner" image_url="` + img + `" facebook_url="https://www.facebook.com/example"]<p>Bio</p>[/et_pb_team_member]`, []string{`"alt":"Alex"`, `"text":"Alex"`, "Owner", "Bio", "https://www.facebook.com/example"}},
		"slider":         {`[et_pb_slider][et_pb_slide heading="Open" button_text="Hours" button_link="/contact/" image="` + img + `"]<p>From nine</p>[/et_pb_slide][et_pb_slide heading="Second"]<p>Parking</p>[/et_pb_slide][/et_pb_slider]`, []string{`"text":"Open"`, "From nine", `"href":"/contact/"`, img, `"text":"Second"`, "Parking"}},
		"social links":   {`[et_pb_social_media_follow][et_pb_social_media_follow_network social_network="facebook" url="https://www.facebook.com/example"]facebook[/et_pb_social_media_follow_network][et_pb_social_media_follow_network social_network="x" url="javascript:alert(1)"]x[/et_pb_social_media_follow_network][/et_pb_social_media_follow]`, []string{"https://www.facebook.com/example", "Facebook"}},
		"audio":          {`[et_pb_audio title="Whistle" artist_name="Bayside" audio="https://old.example.test/w.mp3"][/et_pb_audio]`, []string{`"text":"Whistle"`, "Bayside", "https://old.example.test/w.mp3"}},
		"testimonial":    {`[et_pb_testimonial author="Sam" portrait_url="` + img + `"]<p>Good</p>[/et_pb_testimonial]`, []string{img, `"alt":"Sam"`, `"w":"96px"`, `"text":"Good"`}},
	} {
		nodes, st := build(c.body)
		got := strings.ReplaceAll(mustJSON(t, nodes), `\u0026`, "&")
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s lost %s: %s", name, w, got)
			}
		}
		if len(st.Dropped) != 0 || strings.Contains(got, "javascript:") {
			t.Errorf("%s: dropped %v in %s", name, st.Dropped, got)
		}
	}
}

func TestDiviDocContactFormTitle(t *testing.T) {
	root, _, _ := parseDivi(`[et_pb_contact_form title="Book a repair"][et_pb_contact_field field_id="Name" field_title="Name" field_type="input"][/et_pb_contact_field][/et_pb_contact_form]`)
	forms := map[string]string{formRef{Plugin: PluginDivi, ID: diviFormID(root.Kids[0])}.Key(): "book"}
	doc, _, reason := diviDoc(root, diviEnv{forms: forms})
	if reason != "" || len(doc.Nodes) != 2 || doc.Nodes[0].T != "heading" || doc.Nodes[0].P["text"] != "Book a repair" || doc.Nodes[1].P["slug"] != "book" {
		t.Errorf("form = %s (%s)", mustJSON(t, doc), reason)
	}
}
