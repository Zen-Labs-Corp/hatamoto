package wpimport

import (
	"strings"
	"testing"
)

func TestConvertDiviButtonOnce(t *testing.T) {
	got := Convert(`[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_button button_text="Book" button_url="/contact/"][/et_pb_button][et_pb_text]<p>After</p>[/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`, true).HTML
	if strings.Count(got, "Book") != 1 || !strings.Contains(got, `<a href="/contact/">Book</a>`) || !strings.Contains(got, "After") {
		t.Errorf("html = %q, want the button once and the text after it", got)
	}
}
