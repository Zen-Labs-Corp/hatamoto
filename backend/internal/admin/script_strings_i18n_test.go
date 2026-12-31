package admin

import (
	"html"
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
)

// Script strings (#792): the element a script owns carries its pack text in data-hm-t,
// only for a pack language; English has no attribute and the script falls back to its own text.

var shellDataHMT = regexp.MustCompile(`class="hm-toasts" data-hm-t="([^"]*)"`)

// scriptStrings decodes the first data-hm-t that rx captures in body.
func scriptStrings(t *testing.T, body string, rx *regexp.Regexp) map[string]string {
	t.Helper()
	m := rx.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no data-hm-t for %v in:\n%s", rx, firstLines(body, 12))
	}
	var out map[string]string
	if err := jsonx.Unmarshal([]byte(html.UnescapeString(m[1])), &out); err != nil {
		t.Fatalf("data-hm-t %q: %v", m[1], err)
	}
	return out
}

// wantScriptStrings checks that got holds exactly ids, each the pseudo text of its English,
// plus the id:one form of every id that has plural forms (en-XA uses one and other).
func wantScriptStrings(t *testing.T, got map[string]string, ids ...string) {
	t.Helper()
	want := make(map[string]string, len(ids))
	for _, id := range ids {
		want[id] = i18ntest.Pseudo(adminEnglish().T(id))
		if e, ok := i18n.Admin().Lookup(id); ok && e.Plural["one"] != "" {
			want[i18n.Key(id, "one")] = i18ntest.Pseudo(e.Plural["one"])
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d script strings, want %d: %v", len(got), len(want), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
}

var shellScriptIDs = []string{
	"admin.js.copied", "admin.js.copy_mac", "admin.js.copy_keys", "admin.common.confirm",
	"admin.chrome.confirm_title", "admin.js.confirm_action", "admin.js.msel_choose", "admin.js.msel_search",
	"admin.js.msel_no_match", "admin.js.msel_clear", "admin.js.msel_select", "admin.js.msel_none",
	"admin.js.range_start", "admin.js.range_end", "admin.js.n_selected", "admin.js.range_prev", "admin.js.range_next",
	"admin.common.cancel", "admin.js.untitled_field", "admin.js.pick_document", "admin.js.pick_audio", "admin.js.pick_image", "admin.js.loading_documents", "admin.js.loading_audio", "admin.js.loading_images", "admin.js.picker_failed", "admin.js.file_type", "admin.js.file_too_large", "admin.js.remove_name", "admin.js.upload_files", "admin.js.uploading", "admin.js.waiting", "admin.js.uploading_pct", "admin.js.upload_failed",
	"admin.js.unsaved", "admin.js.saving", "admin.js.saved", "admin.js.seo_failed", "admin.js.seo_conflict", "admin.js.on", "admin.js.off", "admin.js.sent_review", "admin.js.seo_is_now", "admin.js.seo_conflict_list", "admin.js.retry", "admin.js.save", "admin.js.aia_pending", "admin.js.aia_policy_idle", "admin.js.aia_ai_share", "admin.js.aia_loading", "admin.js.dz_remove", "admin.js.dz_try_again", "admin.js.n_files",
}

func TestShellScriptStringsEnglishHasNoAttribute(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if body := g.do("GET", "/admin/", "owner-token", nil, nil).Body.String(); !strings.Contains(body, `class="hm-toasts"`) || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english shell page:\n%s", firstLines(body, 12))
	}
	a := newAuthRig(t, true)
	if body := a.do("GET", "/admin/login", "", nil, nil).Body.String(); !strings.Contains(body, `class="hm-toasts"`) || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english sign-in page:\n%s", firstLines(body, 12))
	}
}

func TestShellScriptStringsFollowSiteDefault(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	pseudoDefault(t, g)
	wantScriptStrings(t, scriptStrings(t, g.do("GET", "/admin/", "owner-token", nil, nil).Body.String(), shellDataHMT), shellScriptIDs...)

	a := newAuthRig(t, true)
	pseudoDefault(t, a.rig)
	wantScriptStrings(t, scriptStrings(t, a.do("GET", "/admin/login", "", nil, nil).Body.String(), shellDataHMT), shellScriptIDs...)
}

var (
	passkeyStatusDataHMT = regexp.MustCompile(`id="passkey-status"[^>]*data-hm-t="([^"]*)"`)
	passkeyFormDataHMT   = regexp.MustCompile(`data-passkey-register[^>]*data-hm-t="([^"]*)"`)
)

func TestPasskeySignInScriptStrings(t *testing.T) {
	t.Parallel()

	g, _ := newPasskeyRig(t)
	if body := g.do("GET", "/admin/login", "", nil, nil).Body.String(); !strings.Contains(body, `id="passkey-status"`) || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english sign-in page:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g.rig)
	wantScriptStrings(t, scriptStrings(t, g.do("GET", "/admin/login", "", nil, nil).Body.String(), passkeyStatusDataHMT), "admin.js.passkey_cancelled", "admin.sudo.failed")

	g, _ = newPasskeyRig(t)
	g.tf.passkeys = 1
	p := g.password(t)
	if body := g.withPending("GET", "/admin/login/2fa", p, nil).Body.String(); !strings.Contains(body, `id="passkey-status"`) || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english two-step page:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g.rig)
	wantScriptStrings(t, scriptStrings(t, g.withPending("GET", "/admin/login/2fa", p, nil).Body.String(), passkeyStatusDataHMT), "admin.js.passkey_cancelled", "admin.sudo.failed")
}

func TestPasskeyAddScriptStrings(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.grant()
	add := g.do("GET", "/admin/profile/security/passkeys/add", "owner-token", nil, nil).Body.String()
	wantScriptStrings(t, scriptStrings(t, add, passkeyFormDataHMT), "admin.js.passkey_add_cancelled", "admin.js.try_again")

	g.owner.Language = nil
	add = g.do("GET", "/admin/profile/security/passkeys/add", "owner-token", nil, nil).Body.String()
	if !strings.Contains(add, "data-passkey-register") || strings.Contains(add, "data-hm-t=") {
		t.Errorf("english passkey page:\n%s", firstLines(add, 12))
	}
}

var backupKeyDataHMT = regexp.MustCompile(`data-hm-backupkey[^>]*data-hm-t="([^"]*)"`)

func TestBackupKeyScriptStrings(t *testing.T) {
	t.Parallel()

	g, _ := newBackupKeyRig(t)
	if body := g.get(t); !strings.Contains(body, "data-hm-backupkey") || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english backups page:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g.ownerRig.rig)
	wantScriptStrings(t, scriptStrings(t, g.get(t), backupKeyDataHMT), "admin.js.backupkey_generated", "admin.js.backupkey_saved", "admin.js.backupkey_unsaved")
}

var (
	searchSelectDataHMT = regexp.MustCompile(`data-hm-searchselect[^>]*data-hm-t="([^"]*)"`)
	apiKeyFormDataHMT   = regexp.MustCompile(`<form[^>]*hm-cardform"[^>]*data-hm-t="([^"]*)"`)
	apiKeyListDataHMT   = regexp.MustCompile(`<form id="new-key-form"[^>]*data-hm-t="([^"]*)"`)
)

func TestSearchSelectScriptStrings(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if body := g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-searchselect") || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english general settings page:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g)
	got := scriptStrings(t, g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String(), searchSelectDataHMT)
	wantScriptStrings(t, got, "admin.js.no_results", "admin.js.ss_results")
	if got["admin.js.ss_results:one"] == "" {
		t.Errorf("no plural form in %v", got)
	}
}

func TestAPIKeyFormScriptStrings(t *testing.T) {
	t.Parallel()

	g := newOwnerRig(t, true)
	for _, p := range []string{"/admin/settings/api-keys/new", "/admin/settings/api-keys"} {
		if body := g.do("GET", p, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-scopes") || strings.Contains(body, "data-hm-t=") {
			t.Errorf("english %s:\n%s", p, firstLines(body, 12))
		}
	}
	pseudoDefault(t, g.rig)
	wantScriptStrings(t, scriptStrings(t, g.do("GET", "/admin/settings/api-keys/new", "owner-token", nil, nil).Body.String(), apiKeyFormDataHMT), "admin.js.clear_all", "admin.js.select_all")
	wantScriptStrings(t, scriptStrings(t, g.do("GET", "/admin/settings/api-keys", "owner-token", nil, nil).Body.String(), apiKeyListDataHMT), "admin.js.clear_all", "admin.js.select_all")
}

var (
	orderListDataHMT  = regexp.MustCompile(`data-hm-orderlist[^>]*data-hm-t="([^"]*)"`)
	entityFormDataHMT = regexp.MustCompile(`hm-entityform"[^>]*data-hm-t="([^"]*)"`)
	tagInputDataHMT   = regexp.MustCompile(`data-hm-ti [^>]*data-hm-t="([^"]*)"`)
)

func TestOrderAndEntityFormScriptStrings(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	order, edit := "/admin/entities/order?type=page", "/admin/entities/"+fid(11).String()
	for _, p := range []string{order, edit} {
		if body := c.do("GET", p, "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-t=") {
			t.Errorf("english %s carries data-hm-t", p)
		}
	}
	pseudoDefault(t, c.rig)
	wantScriptStrings(t, scriptStrings(t, c.do("GET", order, "owner-token", nil, nil).Body.String(), orderListDataHMT), "admin.js.order_reload", "admin.js.order_failed", "admin.js.order_moved")
	wantScriptStrings(t, scriptStrings(t, c.do("GET", edit, "owner-token", nil, nil).Body.String(), entityFormDataHMT), "admin.js.unsaved", "admin.js.saving")
}

func TestTagInputScriptStrings(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	path := "/admin/forms/design/" + fm.ID.String() + "/settings"
	if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-ti") || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english forms settings page:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g)
	wantScriptStrings(t, scriptStrings(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), tagInputDataHMT), "admin.js.remove_name", "admin.js.invalid_email")
}

var uploadQueueDataHMT = regexp.MustCompile(`data-hm-upload-queue[^>]*data-hm-t="([^"]*)"`)

func TestMediaUploadScriptStrings(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	for _, p := range []string{"/admin/media?view=list", "/admin/media/new"} {
		if body := c.do("GET", p, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-upload-queue") || strings.Contains(body, "data-hm-t=") {
			t.Errorf("english %s:\n%s", p, firstLines(body, 12))
		}
	}
	pseudoDefault(t, c.rig)
	for _, p := range []string{"/admin/media?view=list", "/admin/media/new"} {
		wantScriptStrings(t, scriptStrings(t, c.do("GET", p, "owner-token", nil, nil).Body.String(), uploadQueueDataHMT),
			"admin.js.up_uploading", "admin.js.up_sending", "admin.js.up_failed_some", "admin.js.up_retry_hint", "admin.js.up_with_notes", "admin.js.up_network", "admin.js.up_answered", "admin.js.up_failed_http", "admin.js.n_files")
	}
}

var menuFormDataHMT = regexp.MustCompile(`hm-menuform"[^>]*data-hm-t="([^"]*)"`)

func TestMenuEditorScriptStrings(t *testing.T) {
	t.Parallel()

	g, fm := newMenuRig(t)
	path := "/admin/theme/menus/" + fm.add("Main", "header").ID.String()
	if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "hm-menuform") || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english menu editor:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g)
	got := scriptStrings(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), menuFormDataHMT)
	wantScriptStrings(t, got, menuScriptIDs...)
	for _, k := range []string{"admin.js.menu_added_n:one", "admin.js.menu_pages_selected:one"} {
		if got[k] == "" {
			t.Errorf("no %s in %v", k, got)
		}
	}
}

var menuScriptIDs = []string{"admin.js.menu_actions_for", "admin.js.menu_add_after", "admin.js.menu_added", "admin.js.menu_added_n", "admin.js.menu_all_saved", "admin.js.menu_choose_target", "admin.js.menu_duplicated", "admin.js.menu_first", "admin.js.menu_hide_sub", "admin.js.menu_indented", "admin.js.menu_inside", "admin.js.menu_item_level", "admin.js.menu_items", "admin.js.menu_kind_archive", "admin.js.menu_kind_entity", "admin.js.menu_kind_link", "admin.js.menu_last", "admin.js.menu_limit", "admin.js.menu_load_failed", "admin.js.menu_moved", "admin.js.menu_moved_down", "admin.js.menu_moved_up", "admin.js.menu_no_indent", "admin.js.menu_no_link", "admin.js.menu_outdented", "admin.js.menu_pages_selected", "admin.js.menu_removed", "admin.js.menu_show_sub", "admin.js.menu_this_item", "admin.js.menu_too_deep", "admin.js.menu_top_level", "admin.js.menu_top_level_already", "admin.js.menu_under", "admin.js.menu_under_self", "admin.js.menu_untitled", "admin.js.no_results", "admin.js.unsaved"}

// The invalid-address message is translated through tx; a template literal would keep it English.
func TestTagInputErrorIsTranslated(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile("../../web/admin/js/ui/taginput.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "is not a valid email address`") {
		t.Error("taginput.js builds the invalid-address message with a template literal; use tx with a {value} placeholder")
	}
}
