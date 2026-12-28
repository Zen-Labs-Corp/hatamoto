package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"hatamoto.dev/core/internal/admin/ui"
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

// languagePacksCard is the Language packs card on the Locales tab.
type languagePacksCard struct {
	Table   ui.Table
	Error   string // "" or why the list is not shown
	Install string // the install page
}

// languagePacksCard builds the card; nil when the site has no language pack admin.
func (a *Admin) languagePacksCard(r *http.Request) *languagePacksCard {
	lp := a.deps.Growth.LanguagePacks
	if lp == nil {
		return nil
	}
	c := &languagePacksCard{Install: a.url("settings", "locales", "packs", "install")}
	packs, err := lp.LanguagePacks(r.Context())
	if err != nil {
		a.logger().Error("language packs", "err", logLine(err))
		c.Error = "The language packs could not be read. Reload the page to try again."
	}
	c.Table = ui.Table{
		ID: "language-packs-table", Caption: "Installed language packs", BaseURL: a.url("settings", "locales"), CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "language", Label: "Language"}, {Key: "version", Label: "Version"}, {Key: "signer", Label: "Signed by"}, {Key: "public", Label: "Public text"}, {Key: "admin", Label: "Admin text"}},
		Empty:   ui.Empty{Icon: "globe", Title: "No language packs", Body: "Install a pack to show core text of your public pages in another language."},
	}
	for _, p := range packs {
		c.Table.Rows = append(c.Table.Rows, a.languagePackRow(p, c.Install))
	}
	return c
}

func (a *Admin) languagePackRow(p LanguagePackInfo, install string) ui.Row {
	name := localeDisplayName(p.Tag)
	first := ui.Cell{Text: name, Sub: p.Tag}
	if !p.Loaded {
		first.Tag = &ui.Badge{Label: "Not loaded", Kind: "warning"}
		first.Notes = []string{"English is used instead."}
		if p.Unread {
			first.Notes = []string{"Could not be read just now."}
		}
	}
	signer := ui.Cell{Badge: &ui.Badge{Label: "Unsigned", Kind: "warning"}}
	if p.Signed {
		signer = ui.Cell{Text: p.Signer}
	}
	public := ui.Cell{Text: "—"}
	if p.Loaded && p.Public.Present && p.Public.Available {
		public = ui.Cell{Text: fmt.Sprintf("%d%%", p.Public.Percent)}
		if n := p.Public.Outdated; n > 0 {
			public.Tag = &ui.Badge{Label: fmt.Sprintf("%d outdated", n), Kind: "warning"}
		}
	}
	adminText := ui.Cell{Text: "—"}
	if p.Loaded && p.Admin.Present {
		adminText = ui.Cell{Text: "Kept for later", Title: "The admin is in English for now."}
	}
	remove := a.url("settings", "locales", "packs", "remove", p.Name)
	return ui.Row{
		ID: p.Name, Label: name,
		Cells: []ui.Cell{first, {Text: p.Version, Nowrap: true}, signer, public, adminText},
		Actions: []ui.Action{
			{Label: "Update", Href: install + "?name=" + url.QueryEscape(p.Name)},
			{Label: "Remove", Href: remove, Post: remove, ConfirmLabel: "Remove pack", Danger: true, Confirm: removePackWarning(p.Tag)},
		},
	}
}

func removePackWarning(tag string) string {
	return "Core text in " + localeDisplayName(tag) + " falls back to English or your own edits. Your pages are not changed."
}
