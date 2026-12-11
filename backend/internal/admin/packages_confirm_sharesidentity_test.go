package admin

import (
	"strings"
	"testing"
)

func TestPluginConfirmNamesNewSharesIdentity(t *testing.T) {
	t.Parallel()

	a := newPartialAdmin(t)
	render := func(shares bool) string {
		t.Helper()
		out, err := a.RenderPartial("hm/pkgconfirm", &ConfirmInfo{Name: "gate", WidenedAccess: shares, NewSharesIdentity: shares, OldVersion: "1.0.0", NewVersion: "2.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := render(true); !strings.Contains(got, "starts sharing signed-in visitors") || !strings.Contains(got, "verified email") {
		t.Errorf("confirm does not name the shares_identity change: %s", got)
	}
	if strings.Contains(render(false), "starts sharing") {
		t.Error("confirm names shares_identity when it was not newly set")
	}
}
