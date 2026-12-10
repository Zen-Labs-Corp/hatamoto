package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func shellForm(id uuid.UUID) string {
	return `<form method="post" action="/-/comments/` + id.String() + `" data-hm-cform>` +
		`<input type="hidden" name="hm_ct" value="__hmcf_tok__"><textarea name="__hmcf_body__"></textarea>` +
		`<input name="__hmcf_name__"><input name="__hmcf_email__"><input name="__hmcf_hp__"></form>`
}

// assertNoFormLeft checks the shell holds nothing postable and no placeholder.
func assertNoFormLeft(t *testing.T, out string) {
	t.Helper()
	for _, bad := range []string{"<form", "<input", "<textarea", "data-hm-cform", "__hmcf_", "hm_ct"} {
		if strings.Contains(out, bad) {
			t.Errorf("shell contains %q: %s", bad, out)
		}
	}
}

func TestCommentSlotShellOneForm(t *testing.T) {
	t.Parallel()
	slot, _ := slotFixture(true)
	id := uuid.New()
	in := []byte(`<html><body><div id="hm-comment-form">` + shellForm(id) + `</div></body></html>`)
	orig := bytes.Clone(in)
	out, ok := slot.shell(in)
	if !ok {
		t.Fatal("shell not ok")
	}
	s := string(out)
	assertNoFormLeft(t, s)
	for _, want := range []string{`data-hm-live-form="/-/comments/form/` + id.String() + `"`, `href="?cform=1#hm-comment-form"`, `rel="nofollow"`} {
		if !strings.Contains(s, want) {
			t.Errorf("shell lacks %q: %s", want, s)
		}
	}
	if n := strings.Count(s, `/theme/assets/hm-live.js`); n != 1 {
		t.Errorf("loader script count = %d", n)
	}
	if !bytes.Equal(in, orig) {
		t.Error("input modified")
	}
	again, _ := slot.shell(in)
	if !bytes.Equal(out, again) {
		t.Error("shell is not deterministic")
	}
}

func TestCommentSlotShellTwoForms(t *testing.T) {
	t.Parallel()
	slot, _ := slotFixture(true)
	a, b := uuid.New(), uuid.New()
	out, ok := slot.shell([]byte(`<body>` + shellForm(a) + `<hr>` + shellForm(b) + `</body>`))
	if !ok {
		t.Fatal("shell not ok")
	}
	s := string(out)
	assertNoFormLeft(t, s)
	if n := strings.Count(s, "data-hm-live-form="); n != 2 {
		t.Errorf("placeholders = %d", n)
	}
	if n := strings.Count(s, "hm-live.js"); n != 1 {
		t.Errorf("loader script count = %d", n)
	}
}

func TestCommentSlotShellRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	slot, _ := slotFixture(true)
	for name, in := range map[string]string{
		"unreadable action": `<form action="/-/comments/not-a-uuid" data-hm-cform></form>`,
		"no action":         `<form data-hm-cform></form>`,
		"second unreadable": shellForm(uuid.New()) + `<form action="/x" data-hm-cform></form>`,
		"no marker":         `<html><body><p>hi</p></body></html>`,
	} {
		out, ok := slot.shell([]byte(in))
		if ok || string(out) != in {
			t.Errorf("%s: ok=%v out=%q, want body unchanged and false", name, ok, out)
		}
	}
	var nilSlot *commentSlot
	if _, ok := nilSlot.shell([]byte(shellForm(uuid.New()))); ok {
		t.Error("nil slot made a shell")
	}
}
