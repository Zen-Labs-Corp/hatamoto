package wpimport

import (
	"net/url"
	"strings"
	"testing"
)

func TestDiviInternalTypesAreNotContent(t *testing.T) {
	for _, n := range []string{"et_pb_layout", "et_tb_item", "et_theme_builder", "et_template", "et_header_layout", "et_body_layout", "et_footer_layout", "et_theme_options", "et_code_snippet"} {
		if !skipType(n) {
			t.Errorf("%s is imported as content", n)
		}
	}
	if skipType("project") {
		t.Error("Divi projects are content")
	}
}

func TestWXRDiviThemeBuilderLayouts(t *testing.T) {
	item := func(id, typ, status, content string) string {
		return `<item><title>Global</title><link>https://old.example.test/` + typ + `/` + id + `/</link><content:encoded><![CDATA[` + content + `]]></content:encoded><wp:post_id>` + id +
			`</wp:post_id><wp:post_name>global-` + id + `</wp:post_name><wp:status>` + status + `</wp:status><wp:post_type>` + typ + `</wp:post_type></item>`
	}
	const text = `[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>ABN</p>[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`
	dump := parseFixtureWXR(t, `<rss xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/"><channel><wp:wxr_version>1.2</wp:wxr_version>`+item("5", "page", "publish", text)+item("6", "et_footer_layout", "publish", text)+item("7", "et_footer_layout", "draft", text)+
		item("8", "et_header_layout", "publish", "")+item("11", "et_body_layout", "publish", text)+item("9", "et_template", "publish", "")+item("10", "et_pb_layout", "publish", text)+`</channel></rss>`)
	if len(dump.Items) != 1 || dump.Items[0].Type != "page" {
		t.Errorf("items = %+v, want the page only", dump.Items)
	}
	got := strings.Join(dump.Warnings, "\n")
	if !strings.Contains(got, "Divi Theme Builder: 1 page template not imported") || strings.Contains(got, "1 footer") {
		t.Errorf("warnings = %s", got)
	}
	if len(dump.DiviParts) != 1 || dump.DiviParts[0].ID != "6" || !strings.Contains(dump.DiviParts[0].Content, "ABN") {
		t.Errorf("parts = %+v, want the published footer", dump.DiviParts)
	}
}

func TestDiviThemeBuilderNote(t *testing.T) {
	base, _ := url.Parse("https://old.example.test/")
	notes := func(page string) string {
		_, n := ProfileFromStatic(ParseHomepage([]byte(page), base), nil)
		return strings.Join(n, "\n")
	}
	// The page body and the footer as Divi 4.27 renders them.
	const body = `<html><body><div class="et_pb_section et_pb_section_0 et_section_regular"><p>Hi</p></div>`
	if got := notes(body + `<div class="et_pb_section et_pb_section_0_tb_footer et_section_regular" ><div class="et_pb_row et_pb_row_0_tb_footer">ABN</div></div></body></html>`); !strings.Contains(got, "Divi Theme Builder: 1 footer not imported") {
		t.Errorf("notes = %q", got)
	}
	if got := notes(body + `</body></html>`); strings.Contains(got, "Theme Builder") {
		t.Errorf("notes without a Theme Builder = %q", got)
	}
}
