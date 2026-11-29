package pluginhost

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

func sealAPI(t *testing.T, s *Sealer) *API {
	t.Helper()
	g := NewGrantStore(nil)
	for _, p := range []string{"a", "b"} {
		if err := g.Set(context.Background(), p, []string{sdk.PermDataSeal}); err != nil {
			t.Fatal(err)
		}
	}
	return NewAPI(Services{Sealer: s}, g, func(p string) (sdk.Manifest, bool) {
		return sdk.Manifest{Name: p}, p == "a" || p == "b"
	}, nil)
}

func sealCall(t *testing.T, a *API, plugin, fn string, args any) sdk.CallResponse {
	t.Helper()
	in, err := jsonx.MarshalPinned(map[string]any{"fn": fn, "args": args})
	if err != nil {
		t.Fatal(err)
	}
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(a.Call(context.Background(), plugin, in), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func doSeal(t *testing.T, a *API, plugin, plain, ctx string) sdk.CallResponse {
	return sealCall(t, a, plugin, sdk.FnDataSeal, sdk.DataSealArgs{Plaintext: plain, Context: ctx})
}

func doOpen(t *testing.T, a *API, plugin, sealed, ctx string) sdk.CallResponse {
	return sealCall(t, a, plugin, sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx})
}

func sealedOf(t *testing.T, resp sdk.CallResponse) string {
	t.Helper()
	if !resp.OK {
		t.Fatalf("seal: %+v", resp.Error)
	}
	var r sdk.DataSealResult
	if err := jsonx.UnmarshalPinned(resp.Result, &r); err != nil {
		t.Fatal(err)
	}
	return r.Sealed
}

func openedOf(t *testing.T, resp sdk.CallResponse) string {
	t.Helper()
	if !resp.OK {
		t.Fatalf("open: %+v", resp.Error)
	}
	var r sdk.DataOpenResult
	if err := jsonx.UnmarshalPinned(resp.Result, &r); err != nil {
		t.Fatal(err)
	}
	return r.Plaintext
}

func wantSealCode(t *testing.T, resp sdk.CallResponse, code string) {
	t.Helper()
	if resp.OK || resp.Error == nil || resp.Error.Code != code {
		t.Fatalf("want %s, got %+v", code, resp)
	}
}

func roundTrip(t *testing.T, a *API, plain, ctx string) {
	t.Helper()
	sealed := sealedOf(t, doSeal(t, a, "a", plain, ctx))
	if got := openedOf(t, doOpen(t, a, "a", sealed, ctx)); got != plain {
		t.Fatalf("round trip of %d bytes differs (%d bytes back)", len(plain), len(got))
	}
}

func TestSealRoundTrip(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	sealed := sealedOf(t, doSeal(t, a, "a", "hello", "doc:1"))
	if !strings.HasPrefix(sealed, SealTextPrefix) || strings.Contains(sealed, "hello") {
		t.Fatalf("sealed text: %q", sealed)
	}
	if got := openedOf(t, doOpen(t, a, "a", sealed, "doc:1")); got != "hello" {
		t.Fatalf("opened %q", got)
	}
	if again := sealedOf(t, doSeal(t, a, "a", "hello", "doc:1")); again == sealed {
		t.Fatal("two seals of the same input are equal: nonce not random")
	}
	roundTrip(t, a, "héllo ✓", "note:0b5f3c2e-8a1d-4c6b-9e2f-1a2b3c4d5e6f:2")
}

func TestSealLimits(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	wantSealCode(t, doSeal(t, a, "a", "", "c"), sdk.ErrInvalidArgument)
	wantSealCode(t, doSeal(t, a, "a", strings.Repeat("x", sdk.MaxSealPlaintextBytes+1), "c"), sdk.ErrInvalidArgument)
	roundTrip(t, a, strings.Repeat("x", sdk.MaxSealPlaintextBytes), "c")
	// Worst case for JSON escaping: every byte becomes \u00XX.
	roundTrip(t, a, strings.Repeat("\x01", sdk.MaxSealPlaintextBytes), "c")

	sealed := sealedOf(t, doSeal(t, a, "a", "v", "c"))
	for _, c := range []string{"", strings.Repeat("c", sdk.MaxSealContextBytes+1), "a\nb"} {
		wantSealCode(t, doSeal(t, a, "a", "v", c), sdk.ErrInvalidArgument)
		wantSealCode(t, doOpen(t, a, "a", sealed, c), sdk.ErrInvalidArgument)
	}
	roundTrip(t, a, "v", strings.Repeat("c", sdk.MaxSealContextBytes))

	resp := sealCall(t, a, "a", sdk.FnDataSeal, map[string]any{"plaintext": "x", "context": "c", "extra": 1})
	wantSealCode(t, resp, sdk.ErrInvalidArgument)
}

func TestSealWrongPlugin(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	sealed := sealedOf(t, doSeal(t, a, "a", "v", "c"))
	wantSealCode(t, doOpen(t, a, "b", sealed, "c"), sdk.ErrUnavailable)
}

func TestSealWrongContext(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	sealed := sealedOf(t, doSeal(t, a, "a", "v", "x"))
	ctxResp := doOpen(t, a, "a", sealed, "y")
	wantSealCode(t, ctxResp, sdk.ErrUnavailable)
	pluginResp := doOpen(t, a, "b", sealed, "x")
	wantSealCode(t, pluginResp, sdk.ErrUnavailable)
	if ctxResp.Error.Message != pluginResp.Error.Message {
		t.Fatalf("messages differ (oracle): %q vs %q", ctxResp.Error.Message, pluginResp.Error.Message)
	}
}

func TestSealTampered(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	sealed := sealedOf(t, doSeal(t, a, "a", "value", "c"))
	blob, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, SealTextPrefix))
	if err != nil {
		t.Fatal(err)
	}
	blob[len(blob)-1] ^= 1
	bad := SealTextPrefix + base64.StdEncoding.EncodeToString(blob)
	wantSealCode(t, doOpen(t, a, "a", bad, "c"), sdk.ErrUnavailable)
}

func TestSealMalformed(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	good := sealedOf(t, doSeal(t, a, "a", "v", "c"))
	short := SealTextPrefix + base64.StdEncoding.EncodeToString(make([]byte, sealOverhead))
	for name, text := range map[string]string{
		"no prefix":  strings.TrimPrefix(good, SealTextPrefix),
		"bad base64": SealTextPrefix + "!!!",
		"too short":  short,
		"too long":   SealTextPrefix + strings.Repeat("A", maxSealedTextBytes),
	} {
		if resp := doOpen(t, a, "a", text, "c"); resp.OK || resp.Error.Code != sdk.ErrInvalidArgument {
			t.Errorf("%s: %+v", name, resp)
		}
	}

	settings, err := sealValue(SettingsKey("A"), "a", "k", []byte(`"v"`))
	if err != nil {
		t.Fatal(err)
	}
	var s string
	if err := jsonx.UnmarshalPinned(settings, &s); err != nil {
		t.Fatal(err)
	}
	wantSealCode(t, doOpen(t, a, "a", s, "k"), sdk.ErrInvalidArgument)
	// Re-prefixed: refused by the AEAD (other key and AAD), not by the prefix.
	wantSealCode(t, doOpen(t, a, "a", SealTextPrefix+strings.TrimPrefix(s, SealedPrefix), "k"), sdk.ErrUnavailable)
}

func TestSealSecretChanged(t *testing.T) {
	sealed := sealedOf(t, doSeal(t, sealAPI(t, NewSealer("A")), "a", "v", "c"))
	wantSealCode(t, doOpen(t, sealAPI(t, NewSealer("B")), "a", sealed, "c"), sdk.ErrUnavailable)
	if got := openedOf(t, doOpen(t, sealAPI(t, NewSealer("A")), "a", sealed, "c")); got != "v" {
		t.Fatalf("same secret: %q", got)
	}
}

func TestSealNoSecret(t *testing.T) {
	if NewSealer("") != nil {
		t.Fatal("NewSealer(\"\") is not nil")
	}
	a := sealAPI(t, nil)
	good := sealedOf(t, doSeal(t, sealAPI(t, NewSealer("A")), "a", "v", "c"))
	wantSealCode(t, doSeal(t, a, "a", "v", "c"), sdk.ErrUnavailable)
	wantSealCode(t, doOpen(t, a, "a", good, "c"), sdk.ErrUnavailable)
	// No secret and a value that does not open answer identically.
	noSecret := doOpen(t, a, "a", good, "c")
	wrongCtx := doOpen(t, sealAPI(t, NewSealer("A")), "a", good, "other")
	if noSecret.Error.Code != wrongCtx.Error.Code || noSecret.Error.Message != wrongCtx.Error.Message {
		t.Fatalf("no secret %+v differs from unopenable %+v", noSecret.Error, wrongCtx.Error)
	}
	wantSealCode(t, doSeal(t, a, "a", "", "c"), sdk.ErrInvalidArgument)
	wantSealCode(t, doSeal(t, a, "a", "v", ""), sdk.ErrInvalidArgument)
	wantSealCode(t, doOpen(t, a, "a", "junk", "c"), sdk.ErrInvalidArgument)
}

func newSealRig(t *testing.T) *capaRig {
	t.Helper()
	logs := &lockedBuf{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	engine := hooks.New(log)
	rt, err := NewRuntime(log, engine, cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	svc := entity.NewService(&memSchemas{}, &memEntities{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rt.Configure(Config{Services: Services{Entities: svc, EntityWrites: svc, Sealer: NewSealer("test-secret")}, Scheduler: &fakeScheduler{}})
	r := &capaRig{rt: rt, engine: engine, svc: svc, logs: logs}
	r.load(t, func(m *sdk.Manifest) {
		m.Permissions = append(m.Permissions, sdk.PermDataSeal)
	})
	return r
}

func TestSealCapDeniedUntilGranted(t *testing.T) {
	r := newSealRig(t)
	calls := map[string]any{
		sdk.FnDataSeal: map[string]any{"plaintext": "v", "context": "c"},
		sdk.FnDataOpen: map[string]any{"sealed": "x", "context": "c"},
	}
	for fn, args := range calls {
		if o := r.do(t, fn, args); o.Code != sdk.ErrCapabilityDenied || o.Cap != sdk.PermDataSeal {
			t.Errorf("%s: %+v", fn, o)
		}
	}
	r.grant(t, sdk.PermDataSeal)
	o := r.do(t, sdk.FnDataSeal, calls[sdk.FnDataSeal])
	if o.Code != "" {
		t.Fatalf("seal after grant: %+v", o)
	}
	var sealed sdk.DataSealResult
	if err := jsonx.UnmarshalPinned(o.Result, &sealed); err != nil {
		t.Fatal(err)
	}
	o = r.do(t, sdk.FnDataOpen, map[string]any{"sealed": sealed.Sealed, "context": "c"})
	var opened sdk.DataOpenResult
	if err := jsonx.UnmarshalPinned(o.Result, &opened); err != nil || o.Code != "" || opened.Plaintext != "v" {
		t.Fatalf("open after grant: %+v %s %v", o, o.Result, err)
	}
}

// TestSealGoldenLiteral opens a literal produced once by data.seal. It pins
// the key domain, the AAD layout, the prefix and the nonce||ciphertext layout:
// a change to any of them strands every sealed value already stored.
func TestSealGoldenLiteral(t *testing.T) {
	const golden = "hm-seal:v1:28m/VUkl3FNI4Qq+xwEUc8A0dSaeZjBiJi/pdZ1lgtjLU+Bdw6+Y9fnb1R0="
	a := sealAPI(t, NewSealer("golden-test-secret"))
	if got := openedOf(t, doOpen(t, a, "a", golden, "golden-ctx")); got != "golden plaintext" {
		t.Fatalf("golden literal opened to %q", got)
	}
	wantSealCode(t, doOpen(t, a, "b", golden, "golden-ctx"), sdk.ErrUnavailable)
}

func TestSealRefusesInvalidUTF8(t *testing.T) {
	a := sealAPI(t, NewSealer("A"))
	good := sealedOf(t, doSeal(t, a, "a", "v", "c"))
	for name, args := range map[string]string{
		"lone surrogate context":   `{"plaintext":"v","context":"a\ud800"}`,
		"raw 0xFF in context":      "{\"plaintext\":\"v\",\"context\":\"a\xff\"}",
		"raw 0xFF in plaintext":    "{\"plaintext\":\"v\xff\",\"context\":\"c\"}",
		"lone surrogate plaintext": `{"plaintext":"\udc00","context":"c"}`,
	} {
		in := []byte(`{"fn":"` + sdk.FnDataSeal + `","args":` + args + `}`)
		var resp sdk.CallResponse
		if err := jsonx.UnmarshalPinned(a.Call(context.Background(), "a", in), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.OK || resp.Error == nil || resp.Error.Code != sdk.ErrInvalidArgument {
			t.Errorf("seal %s: %+v", name, resp)
		}
	}
	for name, args := range map[string]string{
		"lone surrogate context": `{"sealed":"` + good + `","context":"a\ud800"}`,
		"raw 0xFF in context":    `{"sealed":"` + good + "\",\"context\":\"a\xff\"}",
		"raw 0xFF in sealed":     `{"sealed":"` + good + "\xff\",\"context\":\"c\"}",
	} {
		in := []byte(`{"fn":"` + sdk.FnDataOpen + `","args":` + args + `}`)
		var resp sdk.CallResponse
		if err := jsonx.UnmarshalPinned(a.Call(context.Background(), "a", in), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.OK || resp.Error == nil || resp.Error.Code != sdk.ErrInvalidArgument {
			t.Errorf("open %s: %+v", name, resp)
		}
	}
}
