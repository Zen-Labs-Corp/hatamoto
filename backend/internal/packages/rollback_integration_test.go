//go:build integration

package packages

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// rollbackAudit returns one detail key of the newest package.rollback row of the
// sunrise theme, and how many such rows exist.
func (r *rig) rollbackAudit(key string) (string, int) {
	r.t.Helper()
	var n int
	if err := r.pool.QueryRow(context.Background(), `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'package.rollback' AND target = 'theme:sunrise'`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	var v string
	if n > 0 {
		if err := r.pool.QueryRow(context.Background(), `SELECT COALESCE(detail->>$1, '') FROM hatamoto_admin_audit WHERE action = 'package.rollback' AND target = 'theme:sunrise' ORDER BY id DESC LIMIT 1`, key).Scan(&v); err != nil {
			r.t.Fatal(err)
		}
	}
	return v, n
}

// openThemeActiveSHA is the archive hash of the open theme_active history row.
func (r *rig) openThemeActiveSHA() string {
	r.t.Helper()
	var v string
	if err := r.pool.QueryRow(context.Background(), `SELECT COALESCE(snapshot->>'sha256', '') FROM hatamoto_history WHERE kind = 'theme_active' AND valid_to IS NULL`).Scan(&v); err != nil {
		r.t.Fatal(err)
	}
	return v
}

func (r *rig) liveSHA() string {
	r.t.Helper()
	row, err := r.mgr.Store().Get(context.Background(), KindTheme, "sunrise")
	if err != nil {
		r.t.Fatal(err)
	}
	return row.SHA256
}

func (r *rig) activeTheme() string {
	r.t.Helper()
	cfg, err := r.mgr.Store().Config(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return cfg.ActiveTheme
}

func (r *rig) wantPage(parts ...string) {
	r.t.Helper()
	out := r.page()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			r.t.Fatalf("page lacks %q:\n%s", p, out)
		}
	}
}

func TestThemeRollbackA1(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	sha1 := r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	sha2 := r.installVersioned("2.0.0")
	r.wantPage("v=2.0.0")

	if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	r.wantPage("v=1.0.0")
	if got := r.liveSHA(); got != sha1 {
		t.Errorf("live sha = %s, want %s", got, sha1)
	}
	if got := r.openThemeActiveSHA(); got != sha1 {
		t.Errorf("open theme_active sha = %s, want %s", got, sha1)
	}
	for key, want := range map[string]string{"version": "1.0.0", "sha256": sha1, "from_version": "2.0.0", "from_sha256": sha2, "settings": "kept"} {
		if got, n := r.rollbackAudit(key); n != 1 || got != want {
			t.Errorf("audit %s = %q (rows %d), want %q", key, got, n, want)
		}
	}
	if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); !errors.Is(err, ErrVersionCurrent) {
		t.Errorf("rollback to the live sha: %v, want ErrVersionCurrent", err)
	}
	if err := r.mgr.Rollback(ctx, "sunrise", strings.Repeat("0", 64), RollbackOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("rollback to an unknown sha: %v, want ErrNotFound", err)
	}
	// Rolling forward again works.
	if err := r.mgr.Rollback(ctx, "sunrise", sha2, RollbackOptions{}); err != nil {
		t.Fatalf("roll forward: %v", err)
	}
	r.wantPage("v=2.0.0")
}

func TestThemeRollbackA1Inactive(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	sha1 := r.installVersioned("1.0.0")
	r.installVersioned("2.0.0")
	if got := r.activeTheme(); got != "" {
		t.Fatalf("active theme before = %q, want none", got)
	}
	// The version was never active: no settings record, restore is refused.
	c, err := r.mgr.CheckRollback(ctx, "sunrise", sha1)
	if err != nil || !c.SettingsAt.IsZero() || c.Refused != "" {
		t.Fatalf("CheckRollback = %+v, %v; want no settings record and no refusal", c, err)
	}
	if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{RestoreSettings: true}); !errors.Is(err, ErrNoSettingsRecord) {
		t.Fatalf("restore without a record: %v, want ErrNoSettingsRecord", err)
	}
	if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if got := r.activeTheme(); got != "sunrise" {
		t.Errorf("active theme after = %q, want sunrise", got)
	}
	r.wantPage("v=1.0.0")
}

func TestThemeRollbackRefusedA2(t *testing.T) {
	ctx := context.Background()
	t.Run("untrusted", func(t *testing.T) {
		r := asOfRig(t)
		sha1 := r.installVersioned("1.0.0")
		if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
			t.Fatal(err)
		}
		sha2 := r.installVersioned("2.0.0")
		r.mgr.Trust = TrustSet{}

		var refused *RollbackRefusedError
		if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); !errors.As(err, &refused) || refused.Fallback != FallbackUntrusted {
			t.Fatalf("Rollback = %v, want an untrusted refusal", err)
		}
		if got := r.liveSHA(); got != sha2 {
			t.Errorf("live sha = %s, want %s", got, sha2)
		}
		if got := r.activeTheme(); got != "sunrise" {
			t.Errorf("active theme = %q", got)
		}
		if _, n := r.rollbackAudit("sha256"); n != 0 {
			t.Errorf("%d rollback audit rows after a refusal", n)
		}
		c, err := r.mgr.CheckRollback(ctx, "sunrise", sha1)
		if err != nil || c.Refused == "" {
			t.Errorf("CheckRollback = %+v, %v; want a refusal", c, err)
		}
	})
	t.Run("revoked", func(t *testing.T) {
		d := newDevRig(t)
		if err := d.mgr.SetAllowDeveloper(ctx, true); err != nil {
			t.Fatal(err)
		}
		var entries []Entry
		var shas []string
		for _, v := range []string{"1.0.0", "2.0.0"} {
			raw, err := PackFiles(d.versionedTheme(v), &d.dev)
			if err != nil {
				t.Fatal(err)
			}
			p, err := Parse(raw, DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			sum := p.SHA256()
			sha := hex.EncodeToString(sum[:])
			entries = append(entries, Entry{Kind: KindTheme, Name: "sunrise", Version: v, URL: "/sunrise-" + v + Extension,
				SHA256: sha, Size: int64(len(raw)), Author: "Acme", SignerKey: d.dev.Public})
			shas = append(shas, sha)
			d.mu.Lock()
			d.served["/sunrise-"+v+Extension] = raw
			d.idx.Packages = entries
			d.mu.Unlock()
			if _, err := d.mgr.DeveloperIndex(ctx, true); err != nil {
				t.Fatal(err)
			}
			if _, err := d.mgr.Install(ctx, raw, InstallRequest{Source: SourceUpload}); err != nil {
				t.Fatalf("install %s: %v", v, err)
			}
		}
		if err := d.mgr.Activate(ctx, "sunrise", true); err != nil {
			t.Fatal(err)
		}
		d.revoke(Revocation{Name: "sunrise", Version: "1.0.0", Reason: "bad release"})

		var refused *RollbackRefusedError
		err := d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{})
		if !errors.As(err, &refused) || refused.Fallback != FallbackRevoked || !strings.Contains(err.Error(), "bad release") {
			t.Fatalf("Rollback = %v, want a revoked refusal with the reason", err)
		}
		if got := d.liveSHA(); got != shas[1] {
			t.Errorf("live sha = %s, want %s", got, shas[1])
		}
		if got := d.activeTheme(); got != "sunrise" {
			t.Errorf("active theme = %q", got)
		}
		c, err := d.mgr.CheckRollback(ctx, "sunrise", shas[0])
		if err != nil || !strings.Contains(c.Refused, "bad release") {
			t.Errorf("CheckRollback = %+v, %v; want the reason in Refused", c, err)
		}
		vs, err := d.mgr.ThemeVersions(ctx, "sunrise")
		if err != nil || len(vs) != 2 {
			t.Fatalf("ThemeVersions = %+v, %v", vs, err)
		}
		for _, v := range vs {
			if v.SHA256 == shas[0] && !strings.Contains(v.Refused, "bad release") {
				t.Errorf("revoked version Refused = %q", v.Refused)
			}
			if v.SHA256 == shas[1] && (!v.Current || v.Refused != "") {
				t.Errorf("current version = %+v", v)
			}
		}
	})
}

func TestThemeRollbackSettingsA4(t *testing.T) {
	r := asOfRig(t)
	ctx := context.Background()
	sha1 := r.installVersioned("1.0.0")
	if err := r.mgr.Activate(ctx, "sunrise", false); err != nil {
		t.Fatal(err)
	}
	r.saveAccent("one")
	sha2 := r.installVersioned("2.0.0")
	r.saveAccent("two")

	step := func(sha string, restore bool, want ...string) {
		t.Helper()
		if err := r.mgr.Rollback(ctx, "sunrise", sha, RollbackOptions{RestoreSettings: restore}); err != nil {
			t.Fatalf("Rollback(restore=%v): %v", restore, err)
		}
		r.wantPage(want...)
	}
	c, err := r.mgr.CheckRollback(ctx, "sunrise", sha1)
	if err != nil || c.SettingsAt.IsZero() {
		t.Fatalf("CheckRollback = %+v, %v; want a settings record", c, err)
	}
	step(sha1, true, "v=1.0.0 accent=one")
	step(sha2, true, "v=2.0.0 accent=two")
	step(sha1, false, "v=1.0.0 accent=two")
	step(sha2, false, "v=2.0.0 accent=two")
}

// installDevThemeVersions lists and installs the developer theme sunrise at each
// version in turn and returns the archive hashes, oldest first.
func (d *devRig) installDevThemeVersions(versions ...string) []string {
	d.t.Helper()
	ctx := context.Background()
	if err := d.mgr.SetAllowDeveloper(ctx, true); err != nil {
		d.t.Fatal(err)
	}
	var entries []Entry
	var shas []string
	for _, v := range versions {
		raw, err := PackFiles(d.versionedTheme(v), &d.dev)
		if err != nil {
			d.t.Fatal(err)
		}
		p, err := Parse(raw, DefaultLimits)
		if err != nil {
			d.t.Fatal(err)
		}
		sum := p.SHA256()
		sha := hex.EncodeToString(sum[:])
		entries = append(entries, Entry{Kind: KindTheme, Name: "sunrise", Version: v, URL: "/sunrise-" + v + Extension,
			SHA256: sha, Size: int64(len(raw)), Author: "Acme", SignerKey: d.dev.Public})
		shas = append(shas, sha)
		d.mu.Lock()
		d.served["/sunrise-"+v+Extension] = raw
		d.idx.Packages = entries
		d.mu.Unlock()
		if _, err := d.mgr.DeveloperIndex(ctx, true); err != nil {
			d.t.Fatal(err)
		}
		if _, err := d.mgr.Install(ctx, raw, InstallRequest{Source: SourceUpload}); err != nil {
			d.t.Fatalf("install %s: %v", v, err)
		}
	}
	return shas
}

// A revoked developer theme stays refused when the developer index cannot be read.
func TestThemeRollbackFailsClosedWithoutIndex(t *testing.T) {
	ctx := context.Background()
	d := newDevRig(t)
	shas := d.installDevThemeVersions("1.0.0", "2.0.0")
	if err := d.mgr.Activate(ctx, "sunrise", true); err != nil {
		t.Fatal(err)
	}
	d.revoke(Revocation{Name: "sunrise", Reason: "malicious release"})
	d.mgr.DeveloperRegistry.URL = "off"

	var refused *RollbackRefusedError
	if err := d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{}); !errors.As(err, &refused) {
		t.Fatalf("Rollback = %v, want a refusal", err)
	}
	live, err := d.mgr.Store().Get(ctx, KindTheme, "sunrise")
	if err != nil || live.SHA256 != shas[1] || live.DisabledReason == "" {
		t.Errorf("live row = %+v, %v; want v2 still revoked", live, err)
	}
	if got := d.activeTheme(); got != "" {
		t.Errorf("active theme = %q, want none", got)
	}
	vs, err := d.mgr.ThemeVersions(ctx, "sunrise")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if v.SHA256 == shas[0] && v.Refused == "" {
			t.Errorf("v1 listed as activatable with the index unreadable")
		}
	}
	c, err := d.mgr.CheckRollback(ctx, "sunrise", shas[0])
	if err != nil || c.Refused == "" {
		t.Errorf("CheckRollback = %+v, %v; want a refusal", c, err)
	}
}

// A developer version is refused when the developer index is unreadable, even without a revocation.
func TestThemeRollbackDeveloperNeedsIndex(t *testing.T) {
	ctx := context.Background()
	d := newDevRig(t)
	shas := d.installDevThemeVersions("1.0.0", "2.0.0")
	d.mgr.DeveloperRegistry.URL = "off"
	var refused *RollbackRefusedError
	if err := d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{}); !errors.As(err, &refused) {
		t.Fatalf("Rollback = %v, want a refusal", err)
	}
	if got := d.liveSHA(); got != shas[1] {
		t.Errorf("live sha = %s, want %s", got, shas[1])
	}
}

// Rolling back runs the install policy that applies to a stored archive.
func TestThemeRollbackPolicy(t *testing.T) {
	ctx := context.Background()
	t.Run("only signers", func(t *testing.T) {
		r := asOfRig(t)
		sha1 := r.installVersioned("1.0.0")
		r.installVersioned("2.0.0")
		r.mgr.OnlySigners = []string{"some-other-signer"}
		var refused *RollbackRefusedError
		if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); !errors.As(err, &refused) || !errors.Is(err, ErrSignerNotAllowed) {
			t.Fatalf("Rollback = %v, want a refusal for the signer", err)
		}
		c, err := r.mgr.CheckRollback(ctx, "sunrise", sha1)
		if err != nil || c.Refused == "" {
			t.Errorf("CheckRollback = %+v, %v; want a refusal", c, err)
		}
		r.mgr.OnlySigners = []string{r.key.ID}
		if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); err != nil {
			t.Errorf("Rollback with the signer allowed: %v", err)
		}
	})
	t.Run("unsigned", func(t *testing.T) {
		r := asOfRig(t)
		if err := r.mgr.SetAllowUnsigned(ctx, true, nil, "forever"); err != nil {
			t.Fatal(err)
		}
		raw, err := PackFiles(r.versionedTheme("1.0.0"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.mgr.Install(ctx, raw, InstallRequest{Source: SourceUpload}); err != nil {
			t.Fatal(err)
		}
		p, err := Parse(raw, DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		sum := p.SHA256()
		sha1 := hex.EncodeToString(sum[:])
		r.installVersioned("2.0.0")
		if err := r.mgr.SetAllowUnsigned(ctx, false, nil, ""); err != nil {
			t.Fatal(err)
		}
		var refused *RollbackRefusedError
		if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); !errors.As(err, &refused) || !errors.Is(err, ErrUnsignedNotAllowed) {
			t.Fatalf("Rollback = %v, want an unsigned refusal", err)
		}
		if err := r.mgr.SetAllowUnsigned(ctx, true, nil, "forever"); err != nil {
			t.Fatal(err)
		}
		if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); err != nil {
			t.Errorf("Rollback with unsigned allowed: %v", err)
		}
	})
	t.Run("developer switch", func(t *testing.T) {
		d := newDevRig(t)
		shas := d.installDevThemeVersions("1.0.0", "2.0.0")
		if err := d.mgr.SetAllowDeveloper(ctx, false); err != nil {
			t.Fatal(err)
		}
		var refused *RollbackRefusedError
		if err := d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{}); !errors.As(err, &refused) {
			t.Fatalf("Rollback = %v, want a refusal", err)
		}
		if err := d.mgr.SetAllowDeveloper(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{}); err != nil {
			t.Errorf("Rollback with developer packages allowed: %v", err)
		}
	})
}

// A kept version that would change a pinned developer signer is a refusal, not an error.
func TestThemeRollbackDeveloperPinIsRefusal(t *testing.T) {
	ctx := context.Background()
	r := asOfRig(t)
	sha1 := r.installVersioned("1.0.0")
	r.installVersioned("2.0.0")
	if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_packages SET developer = true, developer_key = 'pinned' WHERE name = 'sunrise'`); err != nil {
		t.Fatal(err)
	}
	var refused *RollbackRefusedError
	if err := r.mgr.Rollback(ctx, "sunrise", sha1, RollbackOptions{}); !errors.As(err, &refused) || !errors.Is(err, ErrDeveloperSignerChanged) {
		t.Fatalf("Rollback = %v, want a refusal for the changed signer", err)
	}
	c, err := r.mgr.CheckRollback(ctx, "sunrise", sha1)
	if err != nil || c.Refused == "" {
		t.Errorf("CheckRollback = %+v, %v; want a refusal", c, err)
	}
}

// Listing the versions of a theme with no developer version never asks the developer registry.
func TestThemeVersionsSkipsDeveloperIndexForRegistryThemes(t *testing.T) {
	ctx := context.Background()
	r := asOfRig(t)
	sha1 := r.installVersioned("1.0.0")
	r.installVersioned("2.0.0")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.NotFound(w, nil)
	}))
	t.Cleanup(srv.Close)
	r.mgr.DeveloperRegistry = &Registry{URL: srv.URL + "/developer.json", Client: srv.Client(), Trust: trust(t, r.key), AllowInsecure: true, Limits: DefaultLimits}

	if _, err := r.mgr.ThemeVersions(ctx, "sunrise"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.mgr.CheckRollback(ctx, "sunrise", sha1); err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("developer registry fetched %d times for a theme without developer versions", n)
	}
}

// checkHook runs once, on the first CheckTheme, which Rollback calls after its
// index gate and before it takes the manager lock.
type checkHook struct {
	ThemeEngine
	once sync.Once
	fn   func()
}

func (h *checkHook) CheckTheme(layers ...fs.FS) error {
	h.once.Do(h.fn)
	return h.ThemeEngine.CheckTheme(layers...)
}

// Rollback must not read the developer index under the manager lock: the read
// applies revocations, and those reconcile, which takes the same lock.
func TestThemeRollbackNeverFetchesTheIndexUnderTheLock(t *testing.T) {
	ctx := context.Background()
	d := newDevRig(t)
	if err := d.mgr.SetAllowDeveloper(ctx, true); err != nil {
		t.Fatal(err)
	}
	d.list(d.pack("1.0.0", d.dev, nil), d.dev)
	if _, err := d.mgr.InstallFromRegistry(ctx, KindPlugin, "capa", InstallRequest{Grant: capaGrant}); err != nil {
		t.Fatal(err)
	}
	shas := d.installDevThemeVersions("1.0.0", "2.0.0")

	// Between the gate and the lock the cache goes stale and the registry
	// revokes the other live developer package.
	d.mgr.Engine = &checkHook{ThemeEngine: d.mgr.Engine, fn: func() {
		d.mu.Lock()
		d.idx.Revoked = []Revocation{{Name: "capa", Reason: "key leaked"}}
		d.mu.Unlock()
		d.mgr.devMu.Lock()
		d.mgr.dev.at = time.Time{}
		d.mgr.devMu.Unlock()
	}}

	done := make(chan error, 1)
	go func() { done <- d.mgr.Rollback(ctx, "sunrise", shas[0], RollbackOptions{}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Rollback = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Rollback hung: the index was read under the manager lock")
	}
	if got := d.liveSHA(); got != shas[0] {
		t.Errorf("live sha = %s, want %s", got, shas[0])
	}
	capa, err := d.mgr.Store().Get(ctx, KindPlugin, "capa")
	if err != nil || capa.DisabledReason != "" {
		t.Errorf("capa = %+v, %v; want untouched (no fetch under the lock)", capa, err)
	}
}
