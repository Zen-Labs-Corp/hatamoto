package admin

import (
	"strings"
	"testing"
)

func TestPluginConfirmNamesNewAccessIdentity(t *testing.T) {
	t.Parallel()

	a := newPartialAdmin(t)
	render := func(asked bool) string {
		t.Helper()
		out, err := a.RenderPartial("hm/pkgconfirm", &ConfirmInfo{Name: "board", WidenedAccess: true, NewAccessIdentity: asked, OldVersion: "1.0.0", NewVersion: "2.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	got := render(true)
	for _, want := range []string{"<code>access.identity</code>", "signed-in visitor"} {
		if !strings.Contains(got, want) {
			t.Errorf("confirm missing %q", want)
		}
	}
	if strings.Contains(render(false), "access.identity") {
		t.Error("confirm names access.identity when it was not asked")
	}
}
