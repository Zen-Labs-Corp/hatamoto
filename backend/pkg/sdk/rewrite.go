package sdk

import (
	"fmt"
	"slices"
)

// Limits of the answers.rewrite filter (SDK 0.37, ADR 0019).
const (
	MaxRewriteSentences     = 20
	MaxRewriteSentenceBytes = 600
	MaxRewriteTextBytes     = 1200
	DefaultRewriteTimeoutMS = 20000
	MaxRewriteTimeoutMS     = 45000 // also the wasmhost backstop for a rewrite provider
)

// AnswersRewriteValue is the value of answers.rewrite. In: Locale, Sentences.
// Out: Rewrites. The host sends only Locale and Sentences and takes back only
// Rewrites whose id it sent; everything else in the answer is ignored.
type AnswersRewriteValue struct {
	Locale    string            `json:"locale"`
	Sentences []RewriteSentence `json:"sentences"`
	Rewrites  []RewriteText     `json:"rewrites,omitempty"`
}

// RewriteSentence is one sentence the editor wants better wording for.
type RewriteSentence struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
	Phrase string `json:"phrase,omitempty"`
}

// RewriteText is the better wording for the sentence with the same ID.
type RewriteText struct {
	ID   string `json:"id"`
	Text string `json:"text"` // plain text; the host cleans it and escapes it on insert
}

const rewriteSDK = "0.37.0"

// validateAnswersRewrite refuses rewrite_provider without the permission, and
// the field, the permission or the timeout key in a manifest whose sdk range
// admits a served version below 0.37.
func (m Manifest) validateAnswersRewrite() error {
	_, key := m.Limits.HookTimeoutsMS[AnswersRewriteF.Name]
	perm := slices.Contains(m.Permissions, PermAnswersRewrite)
	if m.RewriteProvider && !perm {
		return fmt.Errorf("sdk: plugin %q: rewrite_provider needs the %q permission", m.Name, PermAnswersRewrite)
	}
	if !m.RewriteProvider && !perm && !key {
		return nil
	}
	if admitsBelow(m.SDK, rewriteSDK) {
		return fmt.Errorf("sdk: plugin %q: answers.rewrite needs SDK 0.37: declare \"sdk\": \"^0.37\"", m.Name)
	}
	return nil
}

// AdmitsBelow reports whether rng admits a served version older than floor (the
// current Version included). A host uses it to refuse a manifest that sends a
// member only hosts at floor or above understand.
func AdmitsBelow(rng, floor string) bool { return admitsBelow(rng, floor) }

// admitsBelow is AdmitsBelow.
func admitsBelow(rng, floor string) bool {
	f, _, err := parseSemver(floor)
	if err != nil {
		return false
	}
	for _, s := range append([]string{Version}, CompatibleWith...) {
		v, _, err := parseSemver(s)
		if err != nil || v.cmp(f) >= 0 {
			continue
		}
		if ok, _ := Satisfies(s, rng); ok {
			return true
		}
	}
	return false
}
