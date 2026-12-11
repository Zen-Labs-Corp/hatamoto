package admin

import (
	"strings"
	"testing"
)

func TestPluginPromptListsRedirectHosts(t *testing.T) {
	t.Parallel()

	g, _, _ := newPackageRig(t)
	body := postMultipart(g, "/admin/plugins/upload", "owner-token", "p.hmp", "plugin-redirect-hosts:hello").Body.String()
	for _, want := range []string{"Sends visitors to other sites", `id="redirect-hosts-card"`, "checkout.example.com", "Its public pages will be able to send visitors to: <code>checkout.example.com</code>."} {
		if !strings.Contains(body, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

func TestPluginPromptNoRedirectHostsCard(t *testing.T) {
	t.Parallel()

	g, _, _ := newPackageRig(t)
	body := postMultipart(g, "/admin/plugins/upload", "owner-token", "p.hmp", "plugin:plain").Body.String()
	for _, bad := range []string{"Sends visitors to other sites", `id="redirect-hosts-card"`} {
		if strings.Contains(body, bad) {
			t.Errorf("prompt for a plugin without redirect_hosts contains %q", bad)
		}
	}
}

func TestPluginConfirmNamesNewRedirectHosts(t *testing.T) {
	t.Parallel()

	out, err := newPartialAdmin(t).RenderPartial("hm/pkgconfirm", &ConfirmInfo{Name: "board", WidenedAccess: true, NewRedirectHosts: []string{"checkout.example.com"}, OldVersion: "1.0.0", NewVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "send visitors to: <code>checkout.example.com</code>."; !strings.Contains(string(out), want) {
		t.Errorf("confirm missing %q:\n%s", want, out)
	}
}
