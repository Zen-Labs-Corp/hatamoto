//go:build integration

package packages

import (
	"context"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

// garbageWasm is a plugin.wasm the runtime cannot load. ParseNew only reads
// the file, so the archive installs and the failure shows at load time.
var garbageWasm = map[string][]byte{PluginWasm: []byte("this is not a wasm module")}

// badMigration fails at load time: notes exists already.
var badMigration = map[string][]byte{
	"migrations/002_bad.sql": []byte("-- +goose Up\nCREATE TABLE notes (id serial primary key);\n"),
}

// installPlugin is installCapa for a plugin of any name (the capa module under another manifest name).
func (r *rig) installNamed(name, version string, extra map[string][]byte, grant []string) *Installed {
	r.t.Helper()
	files := r.capaV(version, extra)
	var man sdk.Manifest
	if err := jsonx.Unmarshal(files[PluginManifest], &man, jsonx.StoredLoose); err != nil {
		r.t.Fatal(err)
	}
	man.Name = name
	files[PluginManifest] = mustJSON(man)
	r.publish(KindPlugin, files, &r.key)
	out, err := r.mgr.InstallFromRegistry(context.Background(), KindPlugin, name, InstallRequest{Grant: grant})
	if err != nil {
		r.t.Fatalf("install %s %s: %v", name, version, err)
	}
	return out
}

func (r *rig) pluginSHA(name string) string {
	r.t.Helper()
	row, err := r.mgr.Store().Get(context.Background(), KindPlugin, name)
	if err != nil {
		r.t.Fatal(err)
	}
	return row.SHA256
}

func (r *rig) pluginLoaded(name string) bool {
	for _, st := range r.rt.Statuses() {
		if st.Name == name {
			return st.Loaded && st.Error == "" && st.DataError == ""
		}
	}
	return false
}

// wantAutoRolledBack checks the outcome Install reports for capa 2.0.0 put back to 1.0.0.
func wantAutoRolledBack(t *testing.T, out *Installed) {
	t.Helper()
	rb := out.RolledBack
	if rb == nil {
		t.Fatalf("the update was not rolled back: %+v", out)
	}
	if rb.FromVersion != "2.0.0" || rb.ToVersion != "1.0.0" || rb.Refused != "" || rb.Reason == "" {
		t.Fatalf("rolled back = %+v", rb)
	}
}

func (r *rig) wantAutoAudit(n int) {
	t := r.t
	t.Helper()
	if v, got := r.pluginRollbackAudit("auto"); got != n || (n > 0 && v != "true") {
		t.Fatalf("package.rollback rows = %d (auto = %q), want %d", got, v, n)
	}
}

func (r *rig) wantNotice(reasonPart string) {
	t := r.t
	t.Helper()
	notices, err := r.mgr.Store().AutoRollbackNotices(context.Background(), time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 || notices[0].Plugin != "capa" || !strings.Contains(notices[0].Failure, reasonPart) {
		t.Fatalf("notices = %+v, want one for capa mentioning %q", notices, reasonPart)
	}
}

func TestAutoRollbackBadWasm(t *testing.T) {
	r := newRig(t)
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	sha1 := r.capaSHA()
	r.putCapaData("v1 note", "k1", "one")
	s1, d1 := schemaState(t, r.pool), dataState(t, r.pool)

	r.publish(KindPlugin, r.capaV("2.0.0", garbageWasm), &r.key)
	out, err := r.mgr.InstallFromRegistry(context.Background(), KindPlugin, "capa", InstallRequest{})
	if err != nil {
		t.Fatalf("a load failure is not an install error: %v", err)
	}
	wantAutoRolledBack(t, out)
	if r.capaSHA() != sha1 {
		t.Fatal("version 1 is not live")
	}
	r.wantCapaLoaded()
	r.wantState("after the automatic rollback", s1, d1)
	r.wantAutoAudit(1)
	r.wantNotice("load")
	if out.Status == nil || !out.Status.Loaded {
		t.Fatalf("Installed.Status = %+v, want the restored plugin", out.Status)
	}
}

func TestAutoRollbackFailedMigration(t *testing.T) {
	r := newRig(t)
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	sha1 := r.capaSHA()
	r.putCapaData("v1 note", "k1", "one")
	s1, d1 := schemaState(t, r.pool), dataState(t, r.pool)

	r.publish(KindPlugin, r.capaV("2.0.0", badMigration), &r.key)
	out, err := r.mgr.InstallFromRegistry(context.Background(), KindPlugin, "capa", InstallRequest{})
	if err != nil {
		t.Fatalf("a failed migration is not an install error: %v", err)
	}
	wantAutoRolledBack(t, out)
	if r.capaSHA() != sha1 {
		t.Fatal("version 1 is not live")
	}
	r.wantCapaLoaded()
	r.wantState("after the automatic rollback", s1, d1)
	if !strings.Contains(s1, "goose: 0:true, 1:true") {
		t.Fatalf("goose versions before the update: %s", s1)
	}
	r.wantAutoAudit(1)
	r.wantNotice("migrate")
}

// Failing calls are public traffic, so they only record a notice: the live
// plugin, its data and the audit log stay as they are.
func TestHookFailuresOnlyNotice(t *testing.T) {
	r := newRig(t)
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	sha1 := r.capaSHA()
	out := r.installCapa("2.0.0", migrationTags, []string{sdk.PermKV, sdk.PermDB})
	sha2 := r.capaSHA()
	if out.RolledBack != nil {
		t.Fatalf("a good update was rolled back: %+v", out.RolledBack)
	}

	for range AutoRollbackFailures - 1 {
		r.mgr.PluginCallFailed("capa")
	}
	if len(r.mgr.FailingPlugins()) != 0 {
		t.Fatal("notice before the limit")
	}
	r.mgr.PluginCallFailed("capa")
	f, ok := r.mgr.FailingPlugins()["capa"]
	if !ok || f.SHA != sha2 || f.PrevSHA != sha1 {
		t.Fatalf("failing = %+v, want capa %s back to %s", r.mgr.FailingPlugins(), sha2, sha1)
	}
	time.Sleep(200 * time.Millisecond)
	if r.capaSHA() != sha2 {
		t.Fatal("failed calls rolled the update back")
	}
	r.wantCapaLoaded()
	r.wantAutoAudit(0)
	notices, err := r.mgr.Store().AutoRollbackNotices(context.Background(), time.Now().Add(-time.Hour))
	if err != nil || len(notices) != 0 {
		t.Fatalf("rollback notices = %+v, %v", notices, err)
	}
}

func TestAutoRollbackIgnoresFailuresAfterTheWindow(t *testing.T) {
	r := newRig(t)
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	r.installCapa("2.0.0", migrationTags, []string{sdk.PermKV, sdk.PermDB})
	sha2 := r.capaSHA()
	r.mgr.now = func() time.Time { return time.Now().Add(AutoRollbackWindow + time.Minute) }
	for range AutoRollbackFailures * 2 {
		r.mgr.PluginCallFailed("capa")
	}
	time.Sleep(200 * time.Millisecond)
	if r.capaSHA() != sha2 {
		t.Fatal("failures after the window rolled the update back")
	}
	r.wantAutoAudit(0)
}

func TestAutoRollbackNoLoop(t *testing.T) {
	r := newRig(t)
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	sha1 := r.capaSHA()
	r.publish(KindPlugin, r.capaV("2.0.0", garbageWasm), &r.key)
	out, err := r.mgr.InstallFromRegistry(context.Background(), KindPlugin, "capa", InstallRequest{})
	if err != nil {
		t.Fatal(err)
	}
	wantAutoRolledBack(t, out)
	for range 3 {
		r.mgr.Reconcile(context.Background())
	}
	if r.capaSHA() != sha1 {
		t.Fatal("version 1 is not live")
	}
	r.wantAutoAudit(1)
}

// TestUpdateAllOneBad updates three plugins in name order, as Update all does
// through Install: the bad one is rolled back, the others stay updated.
func TestUpdateAllOneBad(t *testing.T) {
	r := newRig(t)
	names := []string{"alpha", "bravo", "charlie"}
	old := map[string]string{}
	for _, n := range names {
		r.installNamed(n, "1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
		old[n] = r.pluginSHA(n)
	}
	for _, n := range names {
		extra := migrationTags
		if n == "bravo" {
			extra = garbageWasm
		}
		out := r.installNamed(n, "2.0.0", extra, nil)
		if (out.RolledBack != nil) != (n == "bravo") {
			t.Fatalf("%s: RolledBack = %+v", n, out.RolledBack)
		}
		if n == "bravo" && (out.RolledBack.Name != "bravo" || out.RolledBack.ToVersion != "1.0.0") {
			t.Fatalf("bravo outcome: %+v", out.RolledBack)
		}
	}
	for _, n := range names {
		row, err := r.mgr.Store().Get(context.Background(), KindPlugin, n)
		if err != nil {
			t.Fatal(err)
		}
		want := "2.0.0"
		if n == "bravo" {
			want = "1.0.0"
			if row.SHA256 != old[n] {
				t.Fatalf("bravo is not back on its old archive")
			}
		}
		if row.Version != want || !r.pluginLoaded(n) {
			t.Fatalf("%s: version %s loaded=%v, want %s loaded", n, row.Version, r.pluginLoaded(n), want)
		}
	}
}
