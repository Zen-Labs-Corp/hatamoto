// Package formlink signs and verifies the stateless tokens of form file links
// (/-/ff/<token>): an HMAC over the submission id, the field and the expiry.
package formlink

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/secretbox"
)

const (
	// Prefix is the reserved path prefix of form file links.
	Prefix = "/-/ff/"
	// ActionLink and ActionDownload are the audit actions of a mint and of a
	// served download.
	ActionLink     = "form.file_link"
	ActionDownload = "form.file_download"
	// MaxFieldBytes bounds the field name a token can carry.
	MaxFieldBytes = 256

	maxTokenLen = 512
	keyDomain   = "hatamoto/form-file-link"
	version     = 1
	headerLen   = 1 + 16 + 8
)

// Signer signs and verifies link tokens. A nil Signer signs nothing and
// verifies nothing.
type Signer struct{ key []byte }

// New returns a Signer keyed from the server secret, or nil for an empty one.
func New(secret string) *Signer {
	if secret == "" {
		return nil
	}
	return &Signer{key: secretbox.DeriveKey(secret, keyDomain)}
}

func (s *Signer) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(payload)
	return m.Sum(nil)
}

func validField(field string) bool {
	return field != "" && len(field) <= MaxFieldBytes && utf8.ValidString(field)
}

// Sign returns the token for one field of one submission, valid until exp.
func (s *Signer) Sign(sub uuid.UUID, field string, exp time.Time) (string, error) {
	if s == nil {
		return "", errors.New("formlink: no signing key")
	}
	if !validField(field) {
		return "", errors.New("formlink: invalid field")
	}
	payload := make([]byte, headerLen, headerLen+len(field))
	payload[0] = version
	copy(payload[1:17], sub[:])
	binary.BigEndian.PutUint64(payload[17:], uint64(exp.Unix()))
	payload = append(payload, field...)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(s.mac(payload)), nil
}

// Verify reports the submission and field of an untampered, unexpired token.
func (s *Signer) Verify(token string, now time.Time) (sub uuid.UUID, field string, ok bool) {
	if s == nil || len(token) > maxTokenLen {
		return uuid.Nil, "", false
	}
	p, sig, found := strings.Cut(token, ".")
	if !found {
		return uuid.Nil, "", false
	}
	enc := base64.RawURLEncoding
	payload, err := enc.DecodeString(p)
	if err != nil {
		return uuid.Nil, "", false
	}
	got, err := enc.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(payload)) {
		return uuid.Nil, "", false
	}
	if len(payload) <= headerLen || payload[0] != version {
		return uuid.Nil, "", false
	}
	exp := time.Unix(int64(binary.BigEndian.Uint64(payload[17:headerLen])), 0)
	if !now.Before(exp) {
		return uuid.Nil, "", false
	}
	field = string(payload[headerLen:])
	if !validField(field) {
		return uuid.Nil, "", false
	}
	copy(sub[:], payload[1:17])
	return sub, field, true
}
