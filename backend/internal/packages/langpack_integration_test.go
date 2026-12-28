//go:build integration

package packages

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func (r *rig) langPackFiles(tag, version string) map[string][]byte {
	r.t.Helper()
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, tag, i18ntest.Pseudo)
	files, err := i18ntest.Files(tag, version, i18n.FormatMax, &pub)
	if err != nil {
		r.t.Fatal(err)
	}
	return files
}

func (r *rig) installLangPack(version string, key *Key, confirm bool) (*Installed, error) {
	return r.install(r.pack(r.langPackFiles(i18ntest.PseudoTag, version), key), InstallRequest{Source: SourceUpload, AllowLanguagePack: true, Confirm: confirm})
}

func (r *rig) packRows() int {
	r.t.Helper()
	var n int
	if err := r.pool.QueryRow(context.Background(), `SELECT count(*) FROM hatamoto_packages WHERE kind = 'language-pack' AND name = 'en-xa'`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *rig) auditDetail(action, key string) string {
	r.t.Helper()
	var v string
	err := r.pool.QueryRow(context.Background(), `SELECT COALESCE(detail->>$2, '') FROM hatamoto_admin_audit WHERE action = $1 AND target = 'language-pack:en-xa' ORDER BY id DESC LIMIT 1`, action, key).Scan(&v)
	if err != nil {
		r.t.Fatalf("audit %s: %v", action, err)
	}
	return v
}

func TestLanguagePackLifecycle(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	second := newKey(t)
	r.mgr.Trust = trust(t, r.key, second)

	out, err := r.installLangPack("1.0.0", &r.key, false)
	if err != nil || out.Kind != KindLanguagePack || out.Name != "en-xa" || out.Version != "1.0.0" || out.Updated {
		t.Fatalf("install = %+v, %v", out, err)
	}
	if r.packRows() != 1 {
		t.Fatalf("rows = %d", r.packRows())
	}
	if r.auditDetail("package.install", "tag") != "en-XA" || r.auditDetail("package.install", "version") != "1.0.0" {
		t.Error("install audit lacks the tag or version")
	}

	if out, err = r.installLangPack("1.1.0", &r.key, false); err != nil || !out.Updated || r.packRows() != 1 {
		t.Fatalf("update = %+v, %v, rows %d", out, err, r.packRows())
	}
	if r.auditDetail("package.update", "from_version") != "1.0.0" || r.auditDetail("package.update", "tag") != "en-XA" {
		t.Error("update audit lacks from_version or tag")
	}

	var need *ConfirmationRequired
	if _, err = r.installLangPack("1.0.0", &r.key, false); !errors.As(err, &need) || !need.Downgrade {
		t.Fatalf("downgrade: %v", err)
	}
	if row, _ := r.mgr.Store().Get(ctx, KindLanguagePack, "en-xa"); row.Version != "1.1.0" {
		t.Fatalf("a refused downgrade changed the row to %s", row.Version)
	}
	if _, err = r.installLangPack("2.0.0", &second, false); !errors.As(err, &need) || !need.SignerChange {
		t.Fatalf("signer change: %v", err)
	}
	if _, err = r.installLangPack("2.0.0", &second, true); err != nil || r.packRows() != 1 {
		t.Fatalf("confirmed signer change: %v, rows %d", err, r.packRows())
	}

	fresh := NewManager(Options{Pool: r.pool, Trust: trust(t, r.key, second)})
	got, err := fresh.LanguagePacks(ctx)
	if err != nil || len(got) != 1 || got[0].Pack.Tag != "en-XA" || got[0].Pack.Public == nil {
		t.Fatalf("LanguagePacks = %+v, %v", got, err)
	}
	narrow := NewManager(Options{Pool: r.pool, Trust: trust(t, r.key)})
	if got, err = narrow.LanguagePacks(ctx); err != nil || len(got) != 0 {
		t.Fatalf("with the signer untrusted: %+v, %v", got, err)
	}

	if err := r.mgr.Uninstall(ctx, KindLanguagePack, "en-xa", UninstallOpts{}); err != nil || r.packRows() != 0 {
		t.Fatalf("uninstall: %v, rows %d", err, r.packRows())
	}
	if r.auditDetail("package.uninstall", "tag") != "en-XA" {
		t.Error("uninstall audit lacks the tag")
	}
	if err := r.mgr.Uninstall(ctx, KindLanguagePack, "en-xa", UninstallOpts{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second uninstall: %v", err)
	}
}

func TestLanguagePackUnsignedPolicy(t *testing.T) {
	r := newRig(t)
	if _, err := r.installLangPack("1.0.0", nil, false); !errors.Is(err, ErrUnsignedNotAllowed) {
		t.Fatalf("unsigned: %v, want ErrUnsignedNotAllowed", err)
	}
	if err := r.mgr.SetAllowUnsigned(context.Background(), true, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.installLangPack("1.0.0", nil, false); err != nil {
		t.Fatalf("unsigned after allowing: %v", err)
	}
}

func TestLanguagePackRowIgnoredByPluginPaths(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.installLangPack("1.0.0", &r.key, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.install(r.pack(r.plugin("1.0.0"), &r.key), InstallRequest{Source: SourceUpload, Grant: []string{"kv", "db", "log"}}); err != nil {
		t.Fatal(err)
	}
	r.mgr.Reconcile(ctx)
	if why := r.mgr.Blocked(KindPlugin, "en-xa"); why != "" {
		t.Errorf("Blocked = %q", why)
	}
	if err := r.mgr.ApplyRevocations(ctx, &Index{}); err != nil {
		t.Fatalf("ApplyRevocations: %v", err)
	}
	if r.packRows() != 1 {
		t.Error("the pack row did not survive reconcile and revocations")
	}
}
