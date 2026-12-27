package admin

import (
	"context"
	"net/http"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
)

const connectedAppsPath = "/settings/connected-apps"

// MCPSignInSettings is the switch behind Settings > Integrations > Connected apps.
type MCPSignInSettings interface {
	Enabled(ctx context.Context) bool
	SetEnabled(ctx context.Context, on bool) error
}

// mcpSignInSettingsData is the Connected apps settings page.
type mcpSignInSettingsData struct {
	Enabled, NoAddress bool
	// Apps lists every live connection; nil hides the card, AppsErr says it could not be loaded.
	Apps    *ui.Table
	AppsErr bool
}

func (a *Admin) mountConnectedApps(owner *httpx.Group) {
	owner.HandleFunc("GET "+connectedAppsPath, a.handleConnectedApps)
	owner.HandleFunc("POST "+connectedAppsPath, a.handleConnectedAppsSave)
	owner.HandleFunc("POST "+connectedAppsPath+"/{id}/disconnect", a.handleConnectedAppDisconnectAny)
}

func (a *Admin) handleConnectedApps(w http.ResponseWriter, r *http.Request) {
	if a.deps.MCPSignIn == nil {
		a.unavailable(w, r, "MCP sign-in")
		return
	}
	v := a.NewView(w, r, "Connected apps")
	v.Section, v.Tab = "integrations", "connected-apps"
	d := mcpSignInSettingsData{Enabled: a.deps.MCPSignIn.Enabled(r.Context()), NoAddress: a.deps.MCPSignInNoAddress}
	d.Apps, d.AppsErr = a.ownerAppsTable(r)
	v.Data = d
	a.Render(w, r, http.StatusOK, "settings/connected-apps", v)
}

func (a *Admin) handleConnectedAppsSave(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.MCPSignIn
	if svc == nil {
		a.unavailable(w, r, "MCP sign-in")
		return
	}
	_ = r.ParseForm() // a malformed body leaves the form empty: the switch reads as off
	on := r.PostFormValue("mcp_oauth") == "1"
	if err := svc.SetEnabled(r.Context(), on); err != nil {
		a.logger().Error("mcp sign-in settings save", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The MCP sign-in setting could not be saved.")
		return
	}
	a.audit(r, "settings.mcp_oauth", "site", map[string]any{"enabled": on})
	if on {
		a.SetFlash(w, r, "success", "MCP sign-in is on.")
	} else {
		a.SetFlash(w, r, "success", "MCP sign-in is off.")
	}
	http.Redirect(w, r, a.adminPath+connectedAppsPath, http.StatusSeeOther)
}
