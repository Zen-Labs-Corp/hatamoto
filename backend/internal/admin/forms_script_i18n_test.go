package admin

import (
	"regexp"
	"strings"
	"testing"
)

// Forms designer script strings (#792): the hidden element in partials/formsdesigner-strings
// lists every id the js/forms scripts read, on both designer tabs that boot them.

var formsDataHMT = regexp.MustCompile(`data-hm-fd-t data-hm-t="([^"]*)"`)

var formsScriptIDs = []string{
	"admin.js.fd_hint_text", "admin.js.fd_hint_email", "admin.js.fd_hint_phone", "admin.js.fd_hint_textarea", "admin.js.fd_hint_url", "admin.js.fd_hint_number", "admin.js.fd_hint_date", "admin.js.fd_hint_select", "admin.js.fd_hint_radio", "admin.js.fd_hint_checkbox", "admin.js.fd_hint_consent", "admin.js.fd_hint_heading", "admin.js.fd_hint_paragraph", "admin.js.fd_hint_divider", "admin.js.fd_hint_file", "admin.js.fd_hint_hidden", "admin.js.fd_type_text", "admin.js.fd_type_email", "admin.js.fd_type_phone", "admin.js.fd_type_textarea", "admin.js.fd_type_url", "admin.js.fd_type_number", "admin.js.fd_type_date", "admin.js.fd_type_select", "admin.js.fd_type_radio", "admin.js.fd_type_checkbox", "admin.js.fd_type_consent", "admin.js.fd_type_heading", "admin.js.fd_type_paragraph", "admin.js.fd_type_divider", "admin.js.fd_type_file", "admin.js.fd_type_hidden", "admin.js.fd_file_hint", "admin.js.fd_file_hint_none", "admin.js.fd_group_fields", "admin.js.fd_group_choices", "admin.js.fd_group_layout", "admin.js.fd_group_advanced", "admin.js.fd_find_type", "admin.js.fd_new", "admin.js.fd_no_match", "admin.js.fd_check_email", "admin.js.fd_check_email_hint", "admin.js.fd_check_spam", "admin.js.fd_check_spam_hint", "admin.js.fd_check_notify", "admin.js.fd_check_notify_hint", "admin.js.fd_check_names", "admin.js.fd_check_names_hint", "admin.js.fd_check_replyto", "admin.js.fd_check_replyto_hint", "admin.js.fd_check_consent", "admin.js.fd_check_consent_hint",
}

func TestFormsDesignerScriptStrings(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	design := "/admin/forms/design/" + fm.ID.String()
	if body := g.do("GET", design, "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-fd-t ") {
		t.Errorf("english design page has the forms owner:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g)
	for _, p := range []string{design, design + "/settings"} {
		wantScriptStrings(t, scriptStrings(t, g.do("GET", p, "owner-token", nil, nil).Body.String(), formsDataHMT), formsScriptIDs...)
	}
}
