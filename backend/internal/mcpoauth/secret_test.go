package mcpoauth

import (
	"strings"
	"testing"
)

func TestNewSecretShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		plain, hash, err := newSecret(AccessPrefix)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(plain, "hmo_") || len(plain) != len("hmo_")+43 {
			t.Fatalf("secret %q: bad shape", plain)
		}
		if len(hash) != 32 || string(hash) != string(hashSecret(plain)) {
			t.Fatal("hash does not match the secret")
		}
		if seen[plain] {
			t.Fatal("duplicate secret")
		}
		seen[plain] = true
	}
	plain, _, _ := newSecret("")
	if len(plain) != 43 {
		t.Errorf("unprefixed length = %d, want 43", len(plain))
	}
}

func TestHashSecretDeterministic(t *testing.T) {
	a, b := hashSecret("x"), hashSecret("x")
	if len(a) != 32 || string(a) != string(b) || string(a) == string(hashSecret("y")) {
		t.Fatal("hashSecret is not a stable SHA-256")
	}
}

func TestVerifyPKCE(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if !VerifyPKCE(verifier, challenge) {
		t.Fatal("RFC 7636 vector rejected")
	}
	for name, v := range map[string]string{
		"wrong":    strings.Repeat("a", 43),
		"short":    verifier[:42],
		"illegal":  verifier[:42] + "!",
		"too long": strings.Repeat("a", 129),
		"empty":    "",
	} {
		if VerifyPKCE(v, challenge) {
			t.Errorf("%s verifier accepted", name)
		}
	}
}

func TestIsGrantToken(t *testing.T) {
	if !IsGrantToken("hmo_abc") {
		t.Error("hmo_ rejected")
	}
	for _, s := range []string{"hmr_abc", "nxk_abc", ""} {
		if IsGrantToken(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
