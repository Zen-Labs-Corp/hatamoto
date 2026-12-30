package kit

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

// appliedSettings are the hashes of the values a kit last wrote or found in
// place, per "plugin:<name>" / "theme:<name>", then key. It is stored in
// Applied.Summary["settings"]; never a value.
type appliedSettings map[string]map[string]string

func settingsKey(kind packages.Kind, name string) string { return string(kind) + ":" + name }

// settingHash is a short sha256 of the canonical JSON of v, which must be
// decoded with jsonx.ExactNumbers so a kit value and a stored one compare equal.
func settingHash(v any) (string, error) {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16]), nil
}

// priorSettings reads summary.settings of the applied row; a missing row,
// summary or a malformed one gives an empty map.
func priorSettings(a *Applied) appliedSettings {
	out := appliedSettings{}
	if a == nil || len(a.Summary) == 0 {
		return out
	}
	var sum struct {
		Settings appliedSettings `json:"settings"`
	}
	if err := jsonx.Unmarshal(a.Summary, &sum, jsonx.StoredLoose); err != nil {
		return out
	}
	for k, v := range sum.Settings {
		out[k] = maps.Clone(v)
	}
	return out
}

type settingOutcome int

const (
	outcomeWrite settingOutcome = iota
	outcomeUnchanged
	outcomeKept
)

// decideSetting is the rule of docs/KITS.md for one key: stored is the site's
// value (present tells whether there is one), want the hash of the kit's value,
// last the hash the kit recorded when it last wrote or found the key.
func decideSetting(stored any, present bool, want, last string, force bool) (settingOutcome, error) {
	if !present {
		return outcomeWrite, nil
	}
	have, err := settingHash(stored)
	if err != nil {
		return outcomeKept, err
	}
	switch {
	case have == want:
		return outcomeUnchanged, nil
	case force, last != "" && have == last:
		return outcomeWrite, nil
	}
	return outcomeKept, nil
}

// equal compares two maps, an absent package and an empty one being the same.
func (a appliedSettings) equal(b appliedSettings) bool {
	return maps.EqualFunc(a.nonEmpty(), b.nonEmpty(), maps.Equal)
}

func (a appliedSettings) nonEmpty() appliedSettings {
	out := appliedSettings{}
	for k, v := range a {
		if len(v) > 0 {
			out[k] = v
		}
	}
	return out
}
