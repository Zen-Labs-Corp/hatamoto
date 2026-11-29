package pluginhost

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"strings"

	"hatamoto.dev/core/internal/secretbox"
	"hatamoto.dev/sdk"
)

const (
	// sealKeyDomain is distinct from the settings domain on purpose.
	sealKeyDomain = "hatamoto/plugin/seal"
	// SealTextPrefix starts every value data.seal returns; the rest is std
	// base64 of nonce||ciphertext. Internal version marker: the public docs
	// call the value opaque.
	SealTextPrefix = "hm-seal:v1:"
	sealOverhead   = 12 + 16 // GCM nonce + tag
)

var maxSealedTextBytes = len(SealTextPrefix) + base64.StdEncoding.EncodedLen(sdk.MaxSealPlaintextBytes+sealOverhead)

// errSealUnopenable is the one answer for every data.open failure on a
// well-formed value, so a caller cannot tell a wrong plugin from a wrong
// context, a changed secret or no secret at all.
var errSealUnopenable = herr(sdk.ErrUnavailable, "sealed value cannot be opened here (another plugin or context, a damaged value, or the site's secret changed)")

// Sealer seals plugin values under a key derived from the server secret;
// nil = unavailable.
type Sealer struct{ key []byte }

// NewSealer returns nil for an empty secret.
func NewSealer(secret string) *Sealer {
	if secret == "" {
		return nil
	}
	return &Sealer{key: secretbox.DeriveKey(secret, sealKeyDomain)}
}

// sealAAD binds a value to the plugin and the caller's context. A NUL cannot
// occur in a plugin name or in a context (control characters are refused).
func sealAAD(plugin, sealContext string) []byte {
	return []byte("plugin-seal:" + plugin + "\x00" + sealContext)
}

func (s *Sealer) seal(plugin, sealContext string, plain []byte) (string, error) {
	if s == nil || len(s.key) == 0 {
		return "", unavailable("data.seal")
	}
	blob, err := secretbox.Seal(s.key, sealAAD(plugin, sealContext), plain)
	if err != nil {
		return "", herr(sdk.ErrInternal, "seal failed")
	}
	return SealTextPrefix + base64.StdEncoding.EncodeToString(blob), nil
}

func (s *Sealer) open(plugin, sealContext, text string) ([]byte, error) {
	rest, ok := strings.CutPrefix(text, SealTextPrefix)
	if !ok || len(text) > maxSealedTextBytes {
		return nil, errSealedMalformed()
	}
	blob, err := base64.StdEncoding.DecodeString(rest)
	if err != nil || len(blob) <= sealOverhead {
		return nil, errSealedMalformed()
	}
	if s == nil || len(s.key) == 0 {
		return nil, errSealUnopenable
	}
	plain, err := secretbox.Open(s.key, sealAAD(plugin, sealContext), blob)
	if err != nil {
		return nil, errSealUnopenable
	}
	return plain, nil
}

func errSealedMalformed() error { return invalid("sealed: not a value from data.seal") }

func checkSealContext(c string) error {
	if !sdk.ValidSealContext(c) {
		return invalid("context: 1 to %d bytes of text without control characters", sdk.MaxSealContextBytes)
	}
	return nil
}

// decodeSealArgs refuses invalid UTF-8 and lone surrogates instead of
// turning them into U+FFFD, which would seal different bytes than were sent.
func decodeSealArgs[T any](raw jsontext.Value) (T, error) {
	return decodeArgsWith[T](raw, jsontext.AllowInvalidUTF8(false))
}

func fnDataSeal(_ context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeSealArgs[sdk.DataSealArgs](raw)
	if err != nil {
		return nil, err
	}
	if n := len(args.Plaintext); n == 0 || n > sdk.MaxSealPlaintextBytes {
		return nil, invalid("plaintext: 1 to %d bytes", sdk.MaxSealPlaintextBytes)
	}
	if err := checkSealContext(args.Context); err != nil {
		return nil, err
	}
	if a.svc.Sealer == nil {
		return nil, unavailable("data.seal")
	}
	text, err := a.svc.Sealer.seal(e.plugin, args.Context, []byte(args.Plaintext))
	if err != nil {
		return nil, err
	}
	return sdk.DataSealResult{Sealed: text}, nil
}

func fnDataOpen(_ context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeSealArgs[sdk.DataOpenArgs](raw)
	if err != nil {
		return nil, err
	}
	if err := checkSealContext(args.Context); err != nil {
		return nil, err
	}
	plain, err := a.svc.Sealer.open(e.plugin, args.Context, args.Sealed)
	if err != nil {
		return nil, err
	}
	return sdk.DataOpenResult{Plaintext: string(plain)}, nil
}
