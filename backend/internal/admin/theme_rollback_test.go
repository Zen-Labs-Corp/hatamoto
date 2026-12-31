package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

// rollbackSHA is a kept archive digest used by the rollback tests.
var rollbackSHA = strings.Repeat("ab", 32)

// rollbackRig is a package rig where theme hanshi keeps a live and an older version.
func rollbackRig(t *testing.T, c ThemeRollbackCheck) (*rig, *fakePackages) {
	t.Helper()
	g, pk, _ := newPackageRig(t)
	c.SHA256, c.Version = rollbackSHA, "1.0.0"
	c.KeptAt = time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	pk.rollbackChecks = map[string]ThemeRollbackCheck{rollbackSHA: c}
	pk.versions = map[string][]ThemeVersion{"hanshi": {
		{Version: "1.1.0", SHA256: strings.Repeat("cd", 32), Current: true},
		c.ThemeVersion,
	}}
	return g, pk
}

func rollbackURL(sha string) string {
	return "/admin/theme/themes/hanshi/versions/" + sha + "/activate"
}

func TestThemeRollbackFormOffersRestoreWhenRecorded(t *testing.T) {
	t.Parallel()

	g, _ := rollbackRig(t, ThemeRollbackCheck{SettingsAt: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)})
	rec := g.do("GET", rollbackURL(rollbackSHA), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{`value="keep" checked`, `value="restore"`, "Activate 1.0.0", "Activate hanshi 1.0.0?", "9 Mar 2026"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	a11yOK(t, body)
}

func TestThemeRollbackFormWithoutSettingsRecord(t *testing.T) {
	t.Parallel()

	g, _ := rollbackRig(t, ThemeRollbackCheck{})
	body := g.do("GET", rollbackURL(rollbackSHA), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, `value="restore"`) || !strings.Contains(body, "No settings were recorded for 1.0.0") {
		t.Errorf("restore offered without a record:\n%s", body)
	}
}

func TestThemeRollbackFormRefusedVersionShowsReason(t *testing.T) {
	t.Parallel()

	g, _ := rollbackRig(t, ThemeRollbackCheck{ThemeVersion: ThemeVersion{Refused: "revoked: test"}})
	rec := g.do("GET", rollbackURL(rollbackSHA), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 422 || !strings.Contains(body, "revoked: test") || strings.Contains(body, `name="settings"`) {
		t.Errorf("status %d:\n%s", rec.Code, body)
	}
}

func TestThemeRollbackFormRefusalErrorIs422(t *testing.T) {
	t.Parallel()

	g, pk := rollbackRig(t, ThemeRollbackCheck{})
	pk.checkErr = &Refusal{Msg: "the signer changed"}
	rec := g.do("GET", rollbackURL(rollbackSHA), "owner-token", nil, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "the signer changed") {
		t.Errorf("status %d:\n%s", rec.Code, rec.Body.String())
	}
}

func TestThemeRollbackPostRestoresSettings(t *testing.T) {
	t.Parallel()

	g, pk := rollbackRig(t, ThemeRollbackCheck{})
	rec := g.do("POST", rollbackURL(rollbackSHA), "owner-token", url.Values{"settings": {"restore"}}, nil)
	if rec.Code != 303 || len(pk.rolledBack) != 1 || pk.rolledBack[0] != "hanshi@"+rollbackSHA+" restore=true" {
		t.Fatalf("status %d, calls %v", rec.Code, pk.rolledBack)
	}
	g.do("POST", rollbackURL(rollbackSHA), "owner-token", url.Values{"settings": {"keep"}}, nil)
	if got := pk.rolledBack[1]; got != "hanshi@"+rollbackSHA+" restore=false" {
		t.Errorf("keep recorded %q", got)
	}
}

func TestThemeRollbackPostRefusal(t *testing.T) {
	t.Parallel()

	g, pk := rollbackRig(t, ThemeRollbackCheck{})
	pk.rollbackErr = &Refusal{Msg: "revoked: test"}
	rec := g.do("POST", rollbackURL(rollbackSHA), "owner-token", url.Values{}, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "revoked: test") {
		t.Errorf("status %d:\n%s", rec.Code, rec.Body.String())
	}
}

func TestThemeRollbackPostFailureSaysActivate(t *testing.T) {
	t.Parallel()

	g, pk := rollbackRig(t, ThemeRollbackCheck{})
	pk.rollbackErr = errors.New("engine apply failed")
	body := g.do("POST", rollbackURL(rollbackSHA), "owner-token", url.Values{}, nil).Body.String()
	if !strings.Contains(body, "could not be activated") || strings.Contains(body, "could not be listed") {
		t.Errorf("body:\n%s", body)
	}
}

func TestThemeRollbackBadOrUnknownVersion(t *testing.T) {
	t.Parallel()

	g, _ := rollbackRig(t, ThemeRollbackCheck{})
	for _, sha := range []string{"nothex", strings.Repeat("ef", 32)} {
		if rec := g.do("GET", rollbackURL(sha), "owner-token", nil, nil); rec.Code != 404 {
			t.Errorf("GET %q: %d", sha, rec.Code)
		}
	}
	if rec := g.do("POST", rollbackURL("nothex"), "owner-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("POST bad sha: %d", rec.Code)
	}
}

func TestThemeRollbackOwnerOnly(t *testing.T) {
	t.Parallel()

	g, pk := rollbackRig(t, ThemeRollbackCheck{})
	if rec := g.do("GET", rollbackURL(rollbackSHA), "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET: %d", rec.Code)
	}
	if rec := g.do("POST", rollbackURL(rollbackSHA), "editor-token", url.Values{}, nil); rec.Code != 403 || len(pk.rolledBack) != 0 {
		t.Errorf("editor POST: %d", rec.Code)
	}
}
