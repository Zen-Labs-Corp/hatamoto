//go:build integration

package pluginhost

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// keepRig is a second runtime over the same database, like another process.
func keepRig(t *testing.T, r *pgRig, keep bool) *capaRig {
	t.Helper()
	rig := newCapaRig(t)
	db := NewPluginDB(r.pool, quiet())
	db.KeepCredentials = keep
	t.Cleanup(db.Close)
	svc := rig.rt.caps.api.svc
	svc.DB = db
	rig.rt.Configure(Config{Services: svc, Grants: r.grants, Scheduler: rig.sched})
	return rig
}

func TestKeepCredentialsDoesNotRotate(t *testing.T) {
	r := newPGRig(t)
	ctx := context.Background()
	if err := r.grants.Set(ctx, "capa", []sdk.Permission{sdk.PermKV, sdk.PermDB}); err != nil {
		t.Fatal(err)
	}
	r.load(t, nil)
	stored := func() (string, time.Time) {
		var pw string
		var at time.Time
		if err := r.pool.QueryRow(ctx, `SELECT password, rotated_at FROM hatamoto_plugin_credentials WHERE plugin = 'capa'`).Scan(&pw, &at); err != nil {
			t.Fatal(err)
		}
		return pw, at
	}
	pw1, at1 := stored()

	// A CLI-like process keeps the stored credentials.
	cli := keepRig(t, r, true)
	st := cli.rt.Load(ctx, capaManifest(nil), plugintest.Build(t, "capa"))
	if !st.Loaded || st.DataError != "" {
		t.Fatalf("keep process: loaded=%v data=%q err=%q", st.Loaded, st.DataError, st.Error)
	}
	if pw, at := stored(); pw != pw1 || !at.Equal(at1) {
		t.Fatal("a process with KeepCredentials rotated the password")
	}
	// The password the first process holds still logs in.
	cc := r.pool.Config().ConnConfig.Copy()
	cc.User, cc.Password = r.roleOf(t, "capa"), pw1
	c, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		t.Fatalf("the first process's password: %v", err)
	}
	c.Close(ctx)

	// Control: the default PluginDB rotates, as the server does.
	srv := keepRig(t, r, false)
	if st := srv.rt.Load(ctx, capaManifest(nil), plugintest.Build(t, "capa")); !st.Loaded || st.DataError != "" {
		t.Fatalf("default process: loaded=%v data=%q err=%q", st.Loaded, st.DataError, st.Error)
	}
	if pw, _ := stored(); pw == pw1 {
		t.Fatal("the default PluginDB did not rotate the password")
	}
}
