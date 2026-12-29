//go:build integration

package packages

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
	if err := r.mgr.SetEnabled(ctx, "capa", true); err != nil {
		t.Fatal(err)
	}
	r.mgr.Reconcile(ctx)

	if why := r.mgr.Blocked(KindLanguagePack, "en-xa"); why != "" {
		t.Errorf("the pack row is blocked: %q", why)
	}
	if why := r.mgr.LoadError("en-xa"); why != "" {
		t.Errorf("the plugin loader took the pack row: %q", why)
	}
	loaded := r.rt.Statuses()
	if len(loaded) != 1 || loaded[0].Name != "capa" {
		t.Errorf("runtime statuses = %+v, want only the plugin", loaded)
	}
	if got, err := r.mgr.LanguagePacks(ctx); err != nil || len(got) != 1 {
		t.Errorf("LanguagePacks = %d, %v; want the one pack", len(got), err)
	}

	// The plugin row is a developer package, so the revocations below have a
	// row to act on: the plugin is the positive control for the pack row.
	if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_packages SET developer = true WHERE kind = 'plugin' AND name = 'capa'`); err != nil {
		t.Fatal(err)
	}
	pub, err := r.key.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	idx := &Index{Revoked: []Revocation{{Name: "en-xa", Reason: "by name"}, {SignerKey: developerKeyString(pub), Reason: "by signer"}}}
	if err := r.mgr.ApplyRevocations(ctx, idx); err != nil {
		t.Fatalf("ApplyRevocations: %v", err)
	}
	plug, err := r.mgr.Store().Get(ctx, KindPlugin, "capa")
	if err != nil || plug.DisabledReason != "by signer" {
		t.Fatalf("plugin after revocation = %+v, %v; want it disabled by the signer revocation", plug, err)
	}
	pk, err := r.mgr.Store().Get(ctx, KindLanguagePack, "en-xa")
	if err != nil || pk.DisabledReason != "" || !pk.Enabled {
		t.Errorf("pack after revocation = %+v, %v; want it untouched", pk, err)
	}
	if got, err := r.mgr.LanguagePacks(ctx); err != nil || len(got) != 1 {
		t.Errorf("LanguagePacks after revocation = %d, %v; want the one pack", len(got), err)
	}
	if loaded := r.rt.Statuses(); len(loaded) != 0 {
		t.Errorf("runtime statuses after revoking the plugin = %+v, want none", loaded)
	}
}

func TestLanguagePackChangeSignal(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var packSignals, changes int
	r.mgr.OnLanguagePacks = func(context.Context) { packSignals++ }
	r.mgr.OnChange = func(context.Context) { changes++ }
	check := func(step string, wantSignals, wantChanges int) {
		t.Helper()
		if packSignals != wantSignals || changes != wantChanges {
			t.Fatalf("%s: signals %d (want %d), changes %d (want %d)", step, packSignals, wantSignals, changes, wantChanges)
		}
	}

	r.mgr.Reconcile(ctx)
	check("no pack rows", 0, changes)
	base := changes

	if _, err := r.installLangPack("1.0.0", &r.key, false); err != nil {
		t.Fatal(err)
	}
	check("install", 1, base+1)
	r.mgr.Reconcile(ctx)
	check("no-op reconcile", 1, base+1)
	if _, err := r.installLangPack("1.1.0", &r.key, false); err != nil {
		t.Fatal(err)
	}
	check("update", 2, base+2)

	cli := NewManager(Options{Pool: r.pool, Trust: trust(t, r.key)})
	if err := cli.Uninstall(ctx, KindLanguagePack, "en-xa", UninstallOpts{}); err != nil {
		t.Fatal(err)
	}
	check("uninstall by another manager", 2, base+2)
	r.mgr.Reconcile(ctx)
	check("reconcile after the other manager", 3, base+3)
}

func TestLanguagePackBootRecheckRefusesCorruptArchive(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.installLangPack("1.0.0", &r.key, false); err != nil {
		t.Fatal(err)
	}
	var signed []byte
	if err := r.pool.QueryRow(ctx, `SELECT data FROM hatamoto_packages WHERE kind = 'language-pack' AND name = 'en-xa'`).Scan(&signed); err != nil {
		t.Fatal(err)
	}
	setData := func(b []byte) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_packages SET data = $1 WHERE kind = 'language-pack' AND name = 'en-xa'`, b); err != nil {
			t.Fatal(err)
		}
	}
	count := func(step string) int {
		t.Helper()
		fresh := NewManager(Options{Pool: r.pool, Trust: trust(t, r.key)})
		got, err := fresh.LanguagePacks(ctx)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return len(got)
	}
	if count("control") != 1 {
		t.Fatal("control: the signed pack must load")
	}

	// A changed catalog under the original signature.
	sig := parse(t, signed).Signature
	changed := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Mirrored)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &changed)
	if err != nil {
		t.Fatal(err)
	}
	files[SignatureFile] = []byte(`{"signer":"` + sig.Signer + `","algorithm":"ed25519","signature":"` + sig.Signature + `"}`)
	tampered, err := zipFiles(files)
	if err != nil {
		t.Fatal(err)
	}
	setData(tampered)
	if n := count("tampered"); n != 0 {
		t.Errorf("tampered archive loaded %d packs", n)
	}

	// A byte flipped in the middle of the signed archive.
	flipped := append([]byte(nil), signed...)
	flipped[len(flipped)/2] ^= 0xff
	setData(flipped)
	if n := count("corrupted"); n != 0 {
		t.Errorf("corrupted archive loaded %d packs", n)
	}

	setData(signed)
	if count("restored") != 1 {
		t.Error("the restored archive must load again")
	}
}

// A pack whose archive cannot be read is an error, not a skipped pack: the
// consumer keeps the packs it has and retries. A pack that is read and refused
// stays a quiet skip.
func TestLanguagePacksReadFailureIsAnError(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.installLangPack("1.0.0", &r.key, false); err != nil {
		t.Fatal(err)
	}
	// A pool whose archive read (and only that read) fails.
	cfg := r.pool.Config().Copy()
	cfg.ConnConfig.Tracer = failQuery{prefix: "SELECT data FROM"}
	flaky, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer flaky.Close()
	cut, cancel := context.WithCancel(ctx)
	defer cancel()
	got, err := NewManager(Options{Pool: flaky, Trust: r.mgr.Trust}).LanguagePacks(context.WithValue(cut, failQuery{}, cancel))
	if !errors.Is(err, ErrLanguagePackRead) || len(got) != 0 {
		t.Fatalf("unreadable archive: %+v, %v; want ErrLanguagePackRead", got, err)
	}
	if got, err = r.mgr.LanguagePacks(ctx); err != nil || len(got) != 1 {
		t.Fatalf("with a working read: %+v, %v", got, err)
	}

	narrow := NewManager(Options{Pool: r.pool, Trust: trust(t, newKey(t))})
	if got, err = narrow.LanguagePacks(ctx); err != nil || len(got) != 0 {
		t.Fatalf("untrusted signer must stay a quiet skip: %+v, %v", got, err)
	}
}

// failQuery cancels the context of every query whose SQL starts with prefix
// (the context carries the cancel func), as a deadline would.
type failQuery struct{ prefix string }

func (f failQuery) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(d.SQL, f.prefix) {
		ctx.Value(failQuery{}).(context.CancelFunc)()
	}
	return ctx
}

func (failQuery) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
