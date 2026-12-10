// Package pmlink signs and verifies the stateless tokens of private media
// links (/-/pm/<token>): an HMAC over the kind, id, expiry, size, download
// flag, bundle part and filename, so none of them can be changed.
package pmlink

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/secretbox"
)

const (
	// Prefix is the reserved path prefix of private media links.
	Prefix = "/-/pm/"
	// ActionSign and ActionBundle are the audit actions of a mint.
	ActionSign   = "media.sign"
	ActionBundle = "media.bundle"

	// MaxFilenameRunes bounds the filename a token can carry.
	MaxFilenameRunes = 200

	maxTokenLen = 1536
	keyDomain   = "hatamoto/private-media-link"
	version     = 1
	headerLen   = 1 + 1 + 16 + 8 + 1 + 1 + 2
)

// Kind tells what a token points at.
type Kind uint8

const (
	// KindFile is one file of a private folder.
	KindFile Kind = 1
	// KindBundle is one part of a stored bundle.
	KindBundle Kind = 2
)

// Claims is what a token carries.
type Claims struct {
	Kind     Kind
	ID       uuid.UUID // media id (KindFile) or bundle id (KindBundle)
	Exp      time.Time // second precision
	Size     string    // thumbnail, medium, large or original
	Download bool
	Part     uint16 // bundle part index
	Filename string // "" for none
}

var sizes = []string{"thumbnail", "medium", "large", "original"}

func sizeCode(s string) (byte, bool) {
	for i, n := range sizes {
		if n == s {
			return byte(i + 1), true
		}
	}
	return 0, false
}

// ValidFilename reports whether name is a plain file name: 1 to 200
// characters, valid UTF-8, without "/", "\", control characters or a double
// quote.
func ValidFilename(name string) bool {
	n := utf8.RuneCountInString(name)
	if n == 0 || n > MaxFilenameRunes || !utf8.ValidString(name) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return r == '/' || r == '\\' || r == '"' || unicode.IsControl(r) || isBidiControl(r)
	})
}

// isBidiControl reports the invisible direction marks, embeddings, overrides
// and isolates that can make a file name read as another extension. Other
// format characters (the joiners of emoji and of some scripts) stay valid.
func isBidiControl(r rune) bool {
	return r == '\u200e' || r == '\u200f' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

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

// Sign returns the token for c.
func (s *Signer) Sign(c Claims) (string, error) {
	if s == nil {
		return "", errors.New("pmlink: no signing key")
	}
	code, ok := sizeCode(c.Size)
	if !ok {
		return "", errors.New("pmlink: unknown size")
	}
	if c.Kind != KindFile && c.Kind != KindBundle {
		return "", errors.New("pmlink: unknown kind")
	}
	if c.Filename != "" && !ValidFilename(c.Filename) {
		return "", errors.New("pmlink: invalid filename")
	}
	payload := make([]byte, headerLen, headerLen+len(c.Filename))
	payload[0] = version
	payload[1] = byte(c.Kind)
	copy(payload[2:18], c.ID[:])
	binary.BigEndian.PutUint64(payload[18:26], uint64(c.Exp.Unix()))
	payload[26] = code
	if c.Download {
		payload[27] = 1
	}
	binary.BigEndian.PutUint16(payload[28:30], c.Part)
	payload = append(payload, c.Filename...)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(s.mac(payload)), nil
}

// Verify returns the claims of an untampered, unexpired token. Every failure
// is ok=false, with no detail.
func (s *Signer) Verify(token string, now time.Time) (Claims, bool) {
	if s == nil || len(token) > maxTokenLen {
		return Claims{}, false
	}
	p, sig, found := strings.Cut(token, ".")
	if !found {
		return Claims{}, false
	}
	enc := base64.RawURLEncoding
	payload, err := enc.DecodeString(p)
	if err != nil {
		return Claims{}, false
	}
	got, err := enc.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(payload)) {
		return Claims{}, false
	}
	if len(payload) < headerLen || payload[0] != version {
		return Claims{}, false
	}
	c := Claims{
		Kind:     Kind(payload[1]),
		Exp:      time.Unix(int64(binary.BigEndian.Uint64(payload[18:26])), 0),
		Download: payload[27]&1 == 1,
		Part:     binary.BigEndian.Uint16(payload[28:30]),
		Filename: string(payload[headerLen:]),
	}
	copy(c.ID[:], payload[2:18])
	if c.Kind != KindFile && c.Kind != KindBundle {
		return Claims{}, false
	}
	if i := int(payload[26]); i < 1 || i > len(sizes) {
		return Claims{}, false
	} else {
		c.Size = sizes[i-1]
	}
	if c.Filename != "" && !ValidFilename(c.Filename) {
		return Claims{}, false
	}
	if !now.Before(c.Exp) {
		return Claims{}, false
	}
	return c, true
}
