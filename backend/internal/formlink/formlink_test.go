package formlink

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var now = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func TestSignVerifyRoundTrip(t *testing.T) {
	s := New("secret")
	for _, field := range []string{"attachment", "a.b/c", "résumé ✓"} {
		sub := uuid.New()
		tok, err := s.Sign(sub, field, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		gs, gf, ok := s.Verify(tok, now)
		if !ok || gs != sub || gf != field {
			t.Fatalf("%q: got %v %q %v", field, gs, gf, ok)
		}
	}
}

func TestVerifyRefuses(t *testing.T) {
	s := New("secret")
	sub := uuid.New()
	exp := now.Add(time.Hour)
	tok, _ := s.Sign(sub, "attachment", exp)
	enc := base64.RawURLEncoding
	p, m, _ := strings.Cut(tok, ".")
	payload, _ := enc.DecodeString(p)
	mac, _ := enc.DecodeString(m)
	flipP := append([]byte(nil), payload...)
	flipP[3] ^= 1
	flipM := append([]byte(nil), mac...)
	flipM[0] ^= 1
	other, _ := New("other").Sign(sub, "attachment", exp)
	atExp, _ := s.Sign(sub, "attachment", now)

	cases := map[string]string{
		"expired":      tok,
		"at expiry":    atExp,
		"flip payload": enc.EncodeToString(flipP) + "." + m,
		"flip mac":     p + "." + enc.EncodeToString(flipM),
		"other key":    other,
		"empty":        "",
		"no dot":       p,
		"too long":     strings.Repeat("a", 513),
		"bad base64":   "!!!." + m,
	}
	at := map[string]time.Time{"expired": exp.Add(time.Second)}
	for name, token := range cases {
		when, ok := at[name]
		if !ok {
			when = now
		}
		if _, _, ok := s.Verify(token, when); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, ok := s.Verify(tok, now); !ok {
		t.Fatal("control token refused")
	}
}

func TestNewEmptySecretIsNil(t *testing.T) {
	s := New("")
	if s != nil {
		t.Fatal("want nil")
	}
	if _, err := s.Sign(uuid.New(), "f", now); err == nil {
		t.Error("nil signer signed")
	}
	if _, _, ok := s.Verify("a.b", now); ok {
		t.Error("nil signer verified")
	}
}

func TestTokenIsPathSafe(t *testing.T) {
	tok, err := New("secret").Sign(uuid.New(), "a/b?c#d%e é", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(tok, "/?#% ") {
		t.Fatalf("token %q is not path safe", tok)
	}
}
