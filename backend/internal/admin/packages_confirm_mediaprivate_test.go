package admin

import (
	"strings"
	"testing"
)

func TestPluginConfirmNamesNewMediaPrivate(t *testing.T) {
	t.Parallel()

	a := newPartialAdmin(t)
	out, err := a.RenderPartial("hm/pkgconfirm", &ConfirmInfo{Name: "board", WidenedAccess: true, NewMediaPrivate: true, OldVersion: "1.0.0", NewVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<code>media.private</code>", "private media files"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("confirm missing %q", want)
		}
	}
}
