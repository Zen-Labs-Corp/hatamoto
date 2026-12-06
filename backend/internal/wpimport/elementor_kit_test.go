package wpimport

import (
	"fmt"
	"strings"
	"testing"
)

// phpS renders a PHP serialized string.
func phpS(s string) string { return fmt.Sprintf("s:%d:%q;", len(s), s) }

// kitEntries renders a PHP list of {_id, key: val} arrays.
func kitEntries(key string, pairs ...[2]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "a:%d:{", len(pairs))
	for i, p := range pairs {
		fmt.Fprintf(&b, "i:%d;a:2:{%s%s%s%s}", i, phpS("_id"), phpS(p[0]), phpS(key), phpS(p[1]))
	}
	b.WriteString("}")
	return b.String()
}

func kitSettings(colors, fonts string) string {
	return fmt.Sprintf("a:2:{%s%s%s%s}", phpS("system_colors"), colors, phpS("system_typography"), fonts)
}

func TestElementorKitProfile(t *testing.T) {
	tests := []struct {
		name                                 string
		in                                   string
		primary, accent, text, heading, body string
	}{
		{"colours and fonts",
			kitSettings(kitEntries("color", [2]string{"primary", "#ABC"}, [2]string{"secondary", "#112233"}, [2]string{"text", "#222222"}, [2]string{"accent", "#FF0000"}),
				kitEntries("typography_font_family", [2]string{"primary", "Sample Sans"}, [2]string{"text", "Sample Serif"})),
			"#aabbcc", "#ff0000", "#222222", "Sample Sans", "Sample Serif"},
		{"secondary stands in for accent, rgb accepted",
			kitSettings(kitEntries("color", [2]string{"primary", "rgb(30,111,217)"}, [2]string{"secondary", "#112233"}), kitEntries("x")),
			"#1e6fd9", "#112233", "", "", ""},
		{"translucent and junk colours dropped",
			kitSettings(kitEntries("color", [2]string{"primary", "rgba(0,0,0,0.5)"}, [2]string{"text", "red"}), kitEntries("x")),
			"", "", "", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, _, err := ProfileFromElementorKit(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{p.Colors.Primary, p.Colors.Accent, p.Colors.Text, p.HeadingFont.Family, p.BodyFont.Family}
			want := []string{tc.primary, tc.accent, tc.text, tc.heading, tc.body}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("field %d = %q, want %q", i, got[i], want[i])
				}
			}
		})
	}
}

func TestElementorKitProfileGarbage(t *testing.T) {
	for _, in := range []string{"", "not php", "a:1:{", "s:3:\"abc\";", `O:3:"Foo":0:{}`, "a:1:{i:0;a:1:{", strings.Repeat("a", elementorKitMax+1)} {
		if _, _, err := ProfileFromElementorKit(in); err == nil {
			t.Errorf("%.20q: want error", in)
		}
	}
}

const elementorKitWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Kit Site</title><link>https://old.example.test</link><description>Fixture</description><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
 <item>
  <title>Default Kit</title><link>https://old.example.test/?elementor_library=kit</link><dc:creator><![CDATA[editor]]></dc:creator>
  <content:encoded><![CDATA[]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>10</wp:post_id><wp:post_date_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_date_gmt><wp:post_modified_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_modified_gmt>
  <wp:post_name><![CDATA[default-kit]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type><![CDATA[elementor_library]]></wp:post_type>
  <wp:postmeta><wp:meta_key><![CDATA[_elementor_template_type]]></wp:meta_key><wp:meta_value><![CDATA[kit]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key><![CDATA[_elementor_page_settings]]></wp:meta_key><wp:meta_value><![CDATA[%s]]></wp:meta_value></wp:postmeta>
 </item>
 <item>
  <title>About</title><link>https://old.example.test/about/</link><dc:creator><![CDATA[editor]]></dc:creator>
  <content:encoded><![CDATA[<p>Hello</p>]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>11</wp:post_id><wp:post_date_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_date_gmt><wp:post_modified_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_modified_gmt>
  <wp:post_name><![CDATA[about]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type><![CDATA[page]]></wp:post_type>
 </item>
</channel>
</rss>`

func TestElementorKitWXR(t *testing.T) {
	settings := kitSettings(kitEntries("color", [2]string{"primary", "#123456"}), kitEntries("typography_font_family", [2]string{"primary", "Sample Sans"}))
	d := parseFixtureWXR(t, fmt.Sprintf(elementorKitWXR, settings))
	if d.Design == nil || d.Design.ElementorKit != settings {
		t.Fatalf("ElementorKit not captured: %+v", d.Design)
	}
	if len(d.Items) != 1 || d.Items[0].Slug != "about" {
		t.Fatalf("items = %+v, want only the page", d.Items)
	}
	p, _, err := ProfileFromElementorKit(d.Design.ElementorKit)
	if err != nil || p.Colors.Primary != "#123456" || p.HeadingFont.Family != "Sample Sans" {
		t.Fatalf("profile = %+v, err %v", p, err)
	}
}
