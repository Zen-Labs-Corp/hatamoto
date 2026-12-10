package pmlink

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var now = time.Unix(1_800_000_000, 0)

func claims() Claims {
	return Claims{Kind: KindFile, ID: uuid.New(), Exp: now.Add(time.Hour), Size: "medium", Download: true, Part: 3, Filename: "Été photo.jpg"}
}

func TestRoundTrip(t *testing.T) {
	s := New("secret")
	for _, c := range []Claims{claims(), {Kind: KindBundle, ID: uuid.New(), Exp: now.Add(time.Minute), Size: "original", Part: 65535}} {
		tok, err := s.Sign(c)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := s.Verify(tok, now)
		if !ok || got != c {
			t.Fatalf("Verify = %+v, %v; want %+v", got, ok, c)
		}
	}
}

func TestTamperedByte(t *testing.T) {
	s := New("secret")
	tok, _ := s.Sign(claims())
	p, sig, _ := strings.Cut(tok, ".")
	enc := base64.RawURLEncoding
	payload, _ := enc.DecodeString(p)
	mac, _ := enc.DecodeString(sig)
	for i := range payload {
		b := append([]byte(nil), payload...)
		b[i] ^= 1
		if _, ok := s.Verify(enc.EncodeToString(b)+"."+sig, now); ok {
			t.Errorf("payload byte %d changed, still verifies", i)
		}
	}
	for i := range mac {
		b := append([]byte(nil), mac...)
		b[i] ^= 1
		if _, ok := s.Verify(p+"."+enc.EncodeToString(b), now); ok {
			t.Errorf("mac byte %d changed, still verifies", i)
		}
	}
	for _, bad := range []string{"", ".", "a.b", p, p + "." + sig + "x", strings.Repeat("a", maxTokenLen+1)} {
		if _, ok := s.Verify(bad, now); ok {
			t.Errorf("Verify(%q) ok", bad)
		}
	}
}

func TestExpiredAndOtherSecret(t *testing.T) {
	s := New("secret")
	c := claims()
	tok, _ := s.Sign(c)
	if _, ok := s.Verify(tok, c.Exp.Add(-time.Second)); !ok {
		t.Error("before expiry refused")
	}
	if _, ok := s.Verify(tok, c.Exp); ok {
		t.Error("at expiry accepted")
	}
	if _, ok := New("other").Verify(tok, now); ok {
		t.Error("another secret accepted")
	}
}

func TestNilSigner(t *testing.T) {
	if New("") != nil {
		t.Fatal("empty secret gives a signer")
	}
	var s *Signer
	if _, err := s.Sign(claims()); err == nil {
		t.Error("nil signer signs")
	}
	if _, ok := s.Verify("a.b", now); ok {
		t.Error("nil signer verifies")
	}
}

func TestSignRefusals(t *testing.T) {
	s := New("secret")
	for name, mod := range map[string]func(*Claims){
		"size":     func(c *Claims) { c.Size = "huge" },
		"no size":  func(c *Claims) { c.Size = "" },
		"kind":     func(c *Claims) { c.Kind = 0 },
		"utf8":     func(c *Claims) { c.Filename = "a\xffb" },
		"slash":    func(c *Claims) { c.Filename = "a/b" },
		"too long": func(c *Claims) { c.Filename = strings.Repeat("é", 201) },
	} {
		c := claims()
		mod(&c)
		if _, err := s.Sign(c); err == nil {
			t.Errorf("%s: signed", name)
		}
	}
}

func TestValidFilename(t *testing.T) {
	for name, want := range map[string]bool{
		"a.jpg":                  true,
		strings.Repeat("é", 200): true,
		strings.Repeat("é", 201): false,
		"":                       false,
		"a/b":                    false,
		`a\b`:                    false,
		"a\x01b":                 false,
		"a\x7fb":                 false,
		`a"b`:                    false,
		"a\xffb":                 false,
		"a\u202egpj.exe":         false, // bidi override
		"a\u2067b":               false, // bidi isolate
		"a\u200eb":               false, // left-to-right mark
		"my photo (2).jpg":       true,
		"a\u200db\u200cc":        true, // joiners stay valid
	} {
		if got := ValidFilename(name); got != want {
			t.Errorf("ValidFilename(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestTokenLengthBound(t *testing.T) {
	s := New("secret")
	c := claims()
	c.Filename = strings.Repeat("😀", MaxFilenameRunes) // 4 bytes each: the longest case
	tok, err := s.Sign(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) > maxTokenLen {
		t.Fatalf("token %d bytes, bound %d", len(tok), maxTokenLen)
	}
	if _, ok := s.Verify(tok, now); !ok {
		t.Error("longest token refused")
	}
}

func TestKeyDomainIsNotFormlink(t *testing.T) {
	if keyDomain == "hatamoto/form-file-link" {
		t.Fatal("key domain shared with form links")
	}
}
