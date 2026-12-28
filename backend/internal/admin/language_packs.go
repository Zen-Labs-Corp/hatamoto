package admin

import (
	"context"
	"errors"
	"fmt"

	"hatamoto.dev/core/internal/i18n"
)

// PackText is how much of one catalog scope a pack covers.
type PackText struct {
	Present   bool // the pack has this catalog file
	Available bool // core has an English catalog to measure against (public only before phase 3)
	Percent   int
	Outdated  int
}

// LanguagePackInfo is one installed pack on Settings > Locales.
type LanguagePackInfo struct {
	Name, Tag, Version string
	Signed             bool
	Signer             string // label: "First-party key", "Custom signer <id>", or the key id
	Loaded             bool   // parsed and verified now; false: English is used
	Unread             bool   // a transient read error; retry later
	Public, Admin      PackText
}

// LanguagePackSummary is an uploaded pack before install.
type LanguagePackSummary struct {
	Name, Tag, Version string
	Signed             bool
	Signer             string
	Problem            string // why Install would refuse; "" = go ahead
	Updating           bool
	InstalledVersion   string
	Confirm            *ConfirmInfo // Downgrade / SignerChange / Old*/New* only
	Public             PackText
}

// LanguagePackAdmin is the language-pack half of the package manager (Settings > Locales).
type LanguagePackAdmin interface {
	LanguagePacks(ctx context.Context) ([]LanguagePackInfo, error)
	InspectLanguagePack(ctx context.Context, data []byte) (LanguagePackSummary, error)
	InstallLanguagePack(ctx context.Context, data []byte, confirm bool) error
	RemoveLanguagePack(ctx context.Context, name string) error
}

// ErrLanguagePackNotFound is what RemoveLanguagePack returns for a name that is not installed (handler: 404).
var ErrLanguagePackNotFound = errors.New("language pack not installed")

// formatSentence is the owner's sentence for a catalog format outside what core reads.
func formatSentence(e *i18n.FormatError) string {
	reads := fmt.Sprintf("This core reads formats %d to %d.", e.Min, e.Max)
	if e.Min == e.Max {
		reads = fmt.Sprintf("This core reads format %d.", e.Min)
	}
	return fmt.Sprintf("This pack is written for catalog format %d. %s", e.Got, reads)
}

// packError is the inline message for an install error; ok false = a server error (log, 500).
func packError(err error) (string, bool) {
	var fe *i18n.FormatError
	var ref *Refusal
	switch {
	case errors.As(err, &fe):
		return formatSentence(fe), true
	case errors.As(err, &ref):
		return sentence(ref.Msg), true
	}
	return "", false
}
