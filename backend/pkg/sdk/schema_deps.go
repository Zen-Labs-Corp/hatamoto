package sdk

import (
	"fmt"
	"regexp"
)

// MaxUsesTypes caps Manifest.UsesTypes.
const MaxUsesTypes = 16

var typeFingerprintPattern = regexp.MustCompile(`^[0-9a-f]{4}$`)

// TypeUse declares that a plugin was built against a content type as it was
// when the type's fingerprint was the given four hex digits.
type TypeUse struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// validateUsesTypes checks Manifest.UsesTypes (SDK 0.35). It is inert when the
// list is empty, so older manifests are unaffected.
func (m Manifest) validateUsesTypes() error {
	if len(m.UsesTypes) == 0 {
		return nil
	}
	if ok, _ := Satisfies("0.34.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: uses_types needs SDK 0.35: declare \"sdk\": \"^0.35\"", m.Name)
	}
	if len(m.UsesTypes) > MaxUsesTypes {
		return fmt.Errorf("sdk: plugin %q: at most %d uses_types entries", m.Name, MaxUsesTypes)
	}
	seen := map[string]bool{}
	for i, u := range m.UsesTypes {
		if len(u.Type) > MaxEntitySchemaLen || !entitySchemaPattern.MatchString(u.Type) {
			return fmt.Errorf("sdk: plugin %q: uses_types[%d] type %q is not a content type slug", m.Name, i, u.Type)
		}
		if !typeFingerprintPattern.MatchString(u.Fingerprint) {
			return fmt.Errorf("sdk: plugin %q: uses_types[%d] fingerprint %q (want four hex digits)", m.Name, i, u.Fingerprint)
		}
		if seen[u.Type] {
			return fmt.Errorf("sdk: plugin %q: uses_types lists %q twice", m.Name, u.Type)
		}
		seen[u.Type] = true
	}
	return nil
}
