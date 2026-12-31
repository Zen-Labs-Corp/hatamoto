package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func init() { areaPages["pluginrollback"] = []string{"plugins/rollback"} }

// pluginRollbackRig is a package rig where plugin forms keeps a live and an older version.
func pluginRollbackRig(t *testing.T, c PluginRollbackCheck) (*rig, *fakePackages) {
	t.Helper()
	g, pk, _ := newPackageRig(t)
	c.SHA256, c.Version = rollbackSHA, "2.0.0"
	c.KeptAt = time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	pk.pluginChecks = map[string]PluginRollbackCheck{rollbackSHA: c}
	pk.pluginVersions = map[string][]PluginVersion{"forms": {
		{Version: "2.1.0", SHA256: strings.Repeat("cd", 32), Current: true},
		c.PluginVersion,
	}}
	return g, pk
}

func pluginRollbackURL(sha string) string {
	return "/admin/plugins/forms/versions/" + sha + "/rollback"
}

func TestPluginRollbackFormShowsSnapshotAge(t *testing.T) {
	t.Parallel()

	g, _ := pluginRollbackRig(t, PluginRollbackCheck{HasSnapshot: true, GrantsChange: []string{"kv", "log"},
		PluginVersion: PluginVersion{SnapshotAt: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)}})
	rec := g.do("GET", pluginRollbackURL(rollbackSHA), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{"Roll back forms to v2.0.0", "snapshot of 9 Mar 2026", "a copy is kept", "Permissions go back to: kv, log.", "Roll back to v2.0.0"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, `name="no_snapshot"`) {
		t.Error("checkbox shown with a snapshot")
	}
	a11yOK(t, body)
}

func TestPluginRollbackFormWithoutSnapshotAsksForTick(t *testing.T) {
	t.Parallel()

	g, _ := pluginRollbackRig(t, PluginRollbackCheck{})
	body := g.do("GET", pluginRollbackURL(rollbackSHA), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"No data snapshot for this version", `name="no_snapshot"`, "I understand the data is not restored"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	a11yOK(t, body)
}

func TestPluginRollbackFormShowsWhyThereIsNoSchemaCopy(t *testing.T) {
	t.Parallel()

	g, _ := pluginRollbackRig(t, PluginRollbackCheck{SchemaNote: "too large"})
	body := g.do("GET", pluginRollbackURL(rollbackSHA), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"The copy of the plugin&#39;s tables was not made: too large.", `name="no_snapshot"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPluginRollbackFormRefused(t *testing.T) {
	t.Parallel()

	g, _ := pluginRollbackRig(t, PluginRollbackCheck{PluginVersion: PluginVersion{Refused: "revoked: test"}})
	rec := g.do("GET", pluginRollbackURL(rollbackSHA), "owner-token", nil, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Cannot roll back: revoked: test") {
		t.Errorf("status %d:\n%s", rec.Code, rec.Body.String())
	}
}

func TestPluginRollbackBadOrUnknownVersion(t *testing.T) {
	t.Parallel()

	g, _ := pluginRollbackRig(t, PluginRollbackCheck{})
	for _, sha := range []string{"nothex", strings.Repeat("ef", 32)} {
		if rec := g.do("GET", pluginRollbackURL(sha), "owner-token", nil, nil); rec.Code != 404 {
			t.Errorf("GET %q: %d", sha, rec.Code)
		}
	}
	if rec := g.do("POST", pluginRollbackURL("nothex"), "owner-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("POST bad sha: %d", rec.Code)
	}
}

func TestPluginRollbackPostWithSnapshot(t *testing.T) {
	t.Parallel()

	g, pk := pluginRollbackRig(t, PluginRollbackCheck{HasSnapshot: true})
	rec := g.do("POST", pluginRollbackURL(rollbackSHA), "owner-token", url.Values{}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/plugins" {
		t.Fatalf("status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(pk.pluginRolledBack) != 1 || pk.pluginRolledBack[0] != "forms@"+rollbackSHA+" nosnap=false" {
		t.Errorf("calls %v", pk.pluginRolledBack)
	}
}

func TestPluginRollbackPostWithoutSnapshotNeedsTick(t *testing.T) {
	t.Parallel()

	g, pk := pluginRollbackRig(t, PluginRollbackCheck{})
	rec := g.do("POST", pluginRollbackURL(rollbackSHA), "owner-token", url.Values{}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Tick the box") || len(pk.pluginRolledBack) != 0 {
		t.Fatalf("status %d, calls %v:\n%s", rec.Code, pk.pluginRolledBack, rec.Body.String())
	}
	rec = g.do("POST", pluginRollbackURL(rollbackSHA), "owner-token", url.Values{"no_snapshot": {"1"}}, nil)
	if rec.Code != 303 || len(pk.pluginRolledBack) != 1 || pk.pluginRolledBack[0] != "forms@"+rollbackSHA+" nosnap=true" {
		t.Errorf("status %d, calls %v", rec.Code, pk.pluginRolledBack)
	}
}

func TestPluginRollbackPostRefusalAndFailure(t *testing.T) {
	t.Parallel()

	g, pk := pluginRollbackRig(t, PluginRollbackCheck{HasSnapshot: true})
	pk.pluginRollbackErr = &Refusal{Msg: "revoked: test"}
	rec := g.do("POST", pluginRollbackURL(rollbackSHA), "owner-token", url.Values{}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "revoked: test") {
		t.Errorf("refusal: status %d:\n%s", rec.Code, rec.Body.String())
	}
	pk.pluginRollbackErr = errors.New("restore failed")
	rec = g.do("POST", pluginRollbackURL(rollbackSHA), "owner-token", url.Values{}, nil)
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "could not be rolled back") {
		t.Errorf("failure: status %d:\n%s", rec.Code, rec.Body.String())
	}
}

func TestPluginRollbackOwnerOnly(t *testing.T) {
	t.Parallel()

	g, pk := pluginRollbackRig(t, PluginRollbackCheck{HasSnapshot: true})
	if rec := g.do("GET", pluginRollbackURL(rollbackSHA), "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET: %d", rec.Code)
	}
	if rec := g.do("POST", pluginRollbackURL(rollbackSHA), "editor-token", url.Values{}, nil); rec.Code != 403 || len(pk.pluginRolledBack) != 0 {
		t.Errorf("editor POST: %d", rec.Code)
	}
}

func TestPluginVersionsPanelOnAboutPage(t *testing.T) {
	t.Parallel()

	g, pk := browseRig(t, detailView())
	pk.pluginVersions = map[string][]PluginVersion{
		"have": {
			{Version: "1.0.0", SHA256: strings.Repeat("cd", 32), Current: true, Signer: "abc123"},
			{Version: "0.9.0", SHA256: rollbackSHA, KeptAt: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), SnapshotAt: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)},
		},
		"fresh": {{Version: "1.0.0", Current: true}},
	}
	_, body := getAbout(g, "have", nil)
	for _, want := range []string{`id="versions-have"`, "Data snapshot", "signed by abc123", "9 Mar 2026", "Roll back…",
		`href="/admin/plugins/have/versions/` + rollbackSHA + `/rollback"`, "Roll back have to v0.9.0"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if _, body := getAbout(g, "fresh", nil); strings.Contains(body, "versions-fresh") {
		t.Error("panel shown for a plugin that is not installed")
	}
}

func TestPluginsPageShowsVersionsAndRollbackNotice(t *testing.T) {
	t.Parallel()

	g, pk, _ := updateRig(t)
	pk.pluginVersions = map[string][]PluginVersion{"alpha": {
		{Version: "0.1.0", SHA256: strings.Repeat("cd", 32), Current: true},
		{Version: "0.0.9", SHA256: rollbackSHA},
	}}
	pk.pluginNotices = map[string]PluginRollbackNotice{
		"beta":  {Name: "beta", From: "1.1.0", To: "1.0.0", Reason: "failed to load: boom"},
		"fine":  {Name: "fine", From: "3.1.0", To: "3.0.0", Failing: true, ToSHA: rollbackSHA},
		"alpha": {Name: "alpha", From: "0.2.0", To: "0.1.0", Refused: "revoked"},
	}
	rec := g.do("GET", "/admin/plugins", "owner-token", nil, nil)
	body := rec.Body.String()
	text := visibleText(body)
	for _, want := range []string{"beta v1.1.0 failed to load. Rolled back to v1.0.0.", "fine v3.1.0 is failing calls. You can roll back to v3.0.0.",
		"alpha v0.2.0 failed to load and could not be rolled back: revoked."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(body, "/fine/versions/"+rollbackSHA+"/rollback") {
		t.Error("the failing-update notice has no Roll back link to the kept version")
	}
	if !strings.Contains(body, `id="versions-alpha"`) || strings.Contains(body, `id="versions-beta"`) {
		t.Error("Versions panel is not on exactly the plugin with kept versions")
	}
	a11yOK(t, body)
}
