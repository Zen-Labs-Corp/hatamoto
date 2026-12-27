//go:build integration

package packages

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/render"
)

// asOfRig is a rig whose manager reads the history store.
func asOfRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	db, err := database.NewWithConfig(context.Background(), r.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	r.mgr.History = history.NewStore(db)
	return r
}

// versionedTheme is the rig theme with its version in the footer.
func (r *rig) versionedTheme(version string) map[string][]byte {
	files := r.theme(version)
	files["partials/footer.html"] = []byte(`{{define "footer"}}<footer id="sunrise">v=` + version + ` accent={{.Settings.accent}}</footer>{{end}}`)
	return files
}

func (r *rig) installVersioned(version string) string {
	r.t.Helper()
	e := r.publish(KindTheme, r.versionedTheme(version), &r.key)
	if _, err := r.mgr.InstallFromRegistry(context.Background(), KindTheme, "sunrise", InstallRequest{}); err != nil {
		r.t.Fatalf("install %s: %v", version, err)
	}
	return e.SHA256
}

// dbNow is the database clock, which history rows are stamped with.
func (r *rig) dbNow() time.Time {
	r.t.Helper()
	var at time.Time
	if err := r.pool.QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&at); err != nil {
		r.t.Fatal(err)
	}
	return at
}

func (r *rig) renderOn(eng *render.Engine) string {
	r.t.Helper()
	var sb strings.Builder
	v := &render.PageView{BaseURL: "https://example.test", Path: "/", Site: render.SiteView{Name: "T", Language: "en"},
		Page: render.PageMeta{Name: "T", Title: "T"}}
	if err := eng.RenderPage(&sb, v); err != nil {
		r.t.Fatal(err)
	}
	return sb.String()
}

// engineOf builds what the server would: an engine from the as-of layers and settings.
func (r *rig) engineOf(th AsOfTheme) *render.Engine {
	r.t.Helper()
	if !th.Usable {
		r.t.Fatalf("not usable: %+v", th)
	}
	eng, err := r.mgr.NewPreview(th.Layers, th.Settings)
	if err != nil {
		r.t.Fatal(err)
	}
	return eng
}

func (r *rig) saveAccent(v string) {
	r.t.Helper()
	if errs, err := r.mgr.SaveThemeSettings(context.Background(), "sunrise", map[string]any{"accent": v}); err != nil || len(errs) != 0 {
		r.t.Fatalf("save %s: %v %v", v, errs, err)
	}
}

func TestAsOfThemeVersions(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	t1 := r.dbNow()
	r.installVersioned("2.0.0")
	t3 := r.dbNow()

	old := r.mgr.AsOfTheme(ctx, t1)
	if !old.Usable || old.Version != "1.0.0" || old.Name != "sunrise" || old.Fallback != "" {
		t.Fatalf("as of t1: %+v", old)
	}
	if out := r.renderOn(r.engineOf(old)); !strings.Contains(out, "v=1.0.0") {
		t.Fatalf("as-of page is not the old version:\n%s", out)
	}
	cur := r.mgr.AsOfTheme(ctx, t3)
	if cur.Version != "2.0.0" || cur.Fallback != "" {
		t.Fatalf("as of t3: %+v", cur)
	}
	if cur.Usable && !strings.Contains(r.renderOn(r.engineOf(cur)), "v=2.0.0") {
		t.Fatal("as-of page is not the new version")
	}
	if out := r.page(); !strings.Contains(out, "v=2.0.0") {
		t.Fatalf("the live page must stay on 2.0.0:\n%s", out)
	}
}

func TestAsOfThemeSettingsConcurrent(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	r.saveAccent("red")
	t1 := r.dbNow()
	r.saveAccent("blue")

	asOf := r.mgr.AsOfTheme(ctx, t1)
	if !asOf.Usable {
		t.Fatalf("as of t1: %+v", asOf)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := r.mgr.SaveThemeSettings(ctx, "sunrise", map[string]any{"accent": "blue"}); err != nil {
					t.Error(err)
					return
				}
			}
		}
	}()
	var renderers sync.WaitGroup
	for i := 0; i < 16; i++ {
		renderers.Add(1)
		go func(i int) {
			defer renderers.Done()
			for j := 0; j < 20; j++ {
				if i%2 == 0 {
					got := r.mgr.AsOfTheme(ctx, t1)
					if !got.Usable {
						t.Errorf("as-of theme lost: %+v", got)
						return
					}
					if out := r.renderOn(r.engineOf(got)); !strings.Contains(out, "accent=red") {
						t.Errorf("as-of page shows the wrong accent:\n%s", out)
						return
					}
				} else if out := r.renderOn(r.eng); !strings.Contains(out, "accent=blue") {
					t.Errorf("live page shows the wrong accent:\n%s", out)
					return
				}
			}
		}(i)
	}
	renderers.Wait()
	close(stop)
	wg.Wait()
}

func TestAsOfThemeFallbacks(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, got AsOfTheme, want string) {
		t.Helper()
		if got.Usable || got.Fallback != want {
			t.Fatalf("fallback = %q (usable %v, err %v), want %q", got.Fallback, got.Usable, got.Err, want)
		}
		if got.Name != "sunrise" || got.Version != "1.0.0" {
			t.Fatalf("the recorded theme is %q %q", got.Name, got.Version)
		}
	}
	start := func(t *testing.T) (*rig, time.Time, string) {
		r := asOfRig(t)
		sha := r.installVersioned("1.0.0")
		if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
			t.Fatal(err)
		}
		return r, r.dbNow(), sha
	}

	t.Run("invalid", func(t *testing.T) {
		r, t1, sha := start(t)
		r.installVersioned("2.0.0")
		files := r.versionedTheme("1.0.0")
		files["partials/footer.html"] = []byte(`{{define "footer"}}{{.Settings.accent{{end}}`)
		raw, err := PackFiles(files, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_package_versions SET data = $1, signature = NULL, signer_key_id = NULL WHERE name = 'sunrise' AND sha256 = $2`, raw, sha); err != nil {
			t.Fatal(err)
		}
		// The server finds out when it builds the engine, and reports it.
		got := r.mgr.AsOfTheme(ctx, t1)
		if !got.Usable {
			t.Fatalf("as of t1: %+v", got)
		}
		if _, err := r.mgr.NewPreview(got.Layers, got.Settings); err == nil {
			t.Fatal("the broken footer must not compile")
		}
		r.mgr.NoteAsOfInvalid(got.Key, errors.New("did not compile"))
		check(t, r.mgr.AsOfTheme(ctx, t1), FallbackInvalid)
	})
	t.Run("revoked", func(t *testing.T) {
		r, t1, _ := start(t)
		if err := r.mgr.Store().DisableWithReason(ctx, KindTheme, "sunrise", "revoked by test"); err != nil {
			t.Fatal(err)
		}
		r.mgr.Reconcile(ctx)
		check(t, r.mgr.AsOfTheme(ctx, t1), FallbackRevoked)
	})
	t.Run("untrusted", func(t *testing.T) {
		r, t1, _ := start(t)
		r.mgr.Trust = TrustSet{}
		r.mgr.Reconcile(ctx)
		check(t, r.mgr.AsOfTheme(ctx, t1), FallbackUntrusted)
	})
	t.Run("missing", func(t *testing.T) {
		r, t1, _ := start(t)
		r.installVersioned("2.0.0")
		if _, err := r.pool.Exec(ctx, `DELETE FROM hatamoto_package_versions WHERE name = 'sunrise' AND version = '1.0.0'`); err != nil {
			t.Fatal(err)
		}
		check(t, r.mgr.AsOfTheme(ctx, t1), FallbackMissing)
	})
}

func TestAsOfThemeEngineBound(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	liveBefore := r.page()
	var times []time.Time
	for _, v := range []string{"a", "b", "c", "d", "e"} {
		r.saveAccent(v)
		times = append(times, r.dbNow())
	}
	r.saveAccent("live")
	for i, at := range times {
		got := r.mgr.AsOfTheme(ctx, at)
		if !got.Usable {
			t.Fatalf("t%d: %+v", i+1, got)
		}
		if want := "accent=" + string(rune('a'+i)); !strings.Contains(r.renderOn(r.engineOf(got)), want) {
			t.Fatalf("t%d does not show %s", i+1, want)
		}
	}
	if n := r.mgr.asOf.len(); n > asOfEngines {
		t.Fatalf("cache holds %d results, want <= %d", n, asOfEngines)
	}
	if liveBefore == r.page() {
		t.Fatal("the live page did not follow the live setting")
	}
	if !strings.Contains(r.page(), "accent=live") {
		t.Fatalf("live page changed by as-of rendering:\n%s", r.page())
	}
}

func TestAsOfThemeAfterUninstall(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	t1 := r.dbNow()
	if err := r.mgr.Activate(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	if err := r.mgr.Uninstall(ctx, KindTheme, "sunrise", UninstallOpts{}); err != nil {
		t.Fatal(err)
	}
	got := r.mgr.AsOfTheme(ctx, t1)
	if !got.Usable || got.Fallback != "" {
		t.Fatalf("as of t1 after uninstall: %+v", got)
	}
	if out := r.renderOn(r.engineOf(got)); !strings.Contains(out, "v=1.0.0") {
		t.Fatalf("the uninstalled theme does not render:\n%s", out)
	}
}

// A build that runs out of time in the trust step is cached only briefly, whatever
// reason it falls back with.
func TestAsOfThemeBuildTimeoutIsTransient(t *testing.T) {
	ctx := context.Background()
	r := asOfRig(t)
	sha := r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	t1 := r.dbNow()
	r.installVersioned("2.0.0")
	// A developer version asks the developer registry, which hangs until the build gives up.
	if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_package_versions SET developer = true WHERE name = 'sunrise' AND sha256 = $1`, sha); err != nil {
		t.Fatal(err)
	}
	hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() }))
	t.Cleanup(hang.Close)
	r.mgr.DeveloperRegistry = &Registry{URL: hang.URL + "/developer.json", Client: hang.Client(), Trust: trust(t, r.key), AllowInsecure: true, Limits: DefaultLimits}
	defer func(d time.Duration) { asOfBuildTimeout = d }(asOfBuildTimeout)
	asOfBuildTimeout = 300 * time.Millisecond

	got := r.mgr.AsOfTheme(ctx, t1)
	if got.Usable || got.Fallback != FallbackUntrusted || !got.Transient {
		t.Fatalf("timed-out trust step: fallback=%q transient=%v err=%v", got.Fallback, got.Transient, got.Err)
	}
}

// A failed version read is a database problem, not a missing version: retry soon.
func TestAsOfThemeVersionReadErrorIsTransient(t *testing.T) {
	ctx := context.Background()
	r := asOfRig(t)
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	t1 := r.dbNow()
	r.installVersioned("2.0.0")
	if _, err := r.pool.Exec(ctx, `ALTER TABLE hatamoto_package_versions RENAME TO hatamoto_package_versions_gone`); err != nil {
		t.Fatal(err)
	}
	got := r.mgr.AsOfTheme(ctx, t1)
	if got.Usable || got.Fallback != FallbackInvalid || !got.Transient || got.Err == nil {
		t.Fatalf("version read error: fallback=%q transient=%v err=%v", got.Fallback, got.Transient, got.Err)
	}
}

// A cold as-of lookup compiles nothing: the server builds the one engine (A1).
func TestAsOfThemeBuildsNoEngine(t *testing.T) {
	ctx := context.Background()
	r := asOfRig(t)
	r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	t1 := r.dbNow()
	r.installVersioned("2.0.0")

	var previews atomic.Int32
	prev := r.mgr.NewPreview
	r.mgr.NewPreview = func(l []fs.FS, st map[string]any) (*render.Engine, error) {
		previews.Add(1)
		return prev(l, st)
	}
	got := r.mgr.AsOfTheme(ctx, t1)
	if !got.Usable || got.Version != "1.0.0" {
		t.Fatalf("as of t1: %+v", got)
	}
	if n := previews.Load(); n != 0 {
		t.Fatalf("AsOfTheme built %d engines, want 0", n)
	}
}
