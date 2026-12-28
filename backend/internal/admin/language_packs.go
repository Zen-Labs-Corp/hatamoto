package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

// PackText is how much of one catalog scope a pack covers.
type PackText struct {
	Present   bool // the pack has this catalog file
	Available bool // core has an English catalog of this scope to measure against
	Used      bool // at least one entry matches core text, so it is served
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
	Retry   string // reloads the card after a failed read
}

// languagePacksCard builds the card; nil when the site has no language pack admin.
func (a *Admin) languagePacksCard(r *http.Request) *languagePacksCard {
	lp := a.deps.Growth.LanguagePacks
	if lp == nil {
		return nil
	}
	c := &languagePacksCard{Install: a.url("settings", "locales", "packs", "install"), Retry: a.url("settings", "locales") + "#language-packs"}
	packs, err := lp.LanguagePacks(r.Context())
	if err != nil {
		a.logger().Error("language packs", "err", logLine(err))
		c.Error = "The language packs could not be read. Try again in a moment."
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
		if p.Admin.Used {
			adminText = ui.Cell{Text: "In use", Notes: []string{fmt.Sprintf("%d%% of the admin text", p.Admin.Percent)}}
		} else {
			adminText = ui.Cell{Text: "Not used", Notes: []string{"None of its admin text matches this version."}}
		}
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

// maxLanguagePackUpload is the largest pack the form takes (the catalog cap).
const maxLanguagePackUpload = i18n.PackMaxBytes

// maxLanguagePackBody bounds the whole upload form: the pack plus form overhead.
const maxLanguagePackBody = maxLanguagePackUpload + 1<<20

const packTooLarge = "The file is larger than 8 MiB. Install larger packs with hatamoto package install."

// languagePackInstallData is the install and update page: the upload form, or
// (Confirm set) the confirmation step.
type languagePackInstallData struct {
	Summary []ui.FieldError
	Action  string
	Back    string
	Name    string // the pack an Update replaces; "" for a new one
	Title   string
	Confirm *languagePackConfirm
}

type languagePackConfirm struct {
	Post   string
	Title  string
	Hidden []hiddenField
	Lines  []string
}

func (a *Admin) languagePacks(w http.ResponseWriter, r *http.Request) (LanguagePackAdmin, bool) {
	lp := a.deps.Growth.LanguagePacks
	if lp == nil {
		a.unavailable(w, r, "Language packs")
		return nil, false
	}
	return lp, true
}

func (a *Admin) renderLanguagePackInstall(w http.ResponseWriter, r *http.Request, status int, d languagePackInstallData) {
	d.Back = a.url("settings", "locales") + "#language-packs"
	d.Action = a.url("settings", "locales", "packs", "install")
	v := a.NewView(w, r, d.Title)
	v.Section, v.Tab = "locales", "locales"
	v.Data = d
	a.Render(w, r, status, "settings/language-pack-install", v)
}

func languagePackTitle(name, tag string) string {
	if name == "" {
		return "Install a language pack"
	}
	return "Update the " + localeDisplayName(tag) + " language pack"
}

// installedPack finds the installed pack called name; ok false = 404 sent (or 500 when the list failed).
func (a *Admin) installedPack(w http.ResponseWriter, r *http.Request, lp LanguagePackAdmin, name string) (LanguagePackInfo, bool) {
	packs, err := lp.LanguagePacks(r.Context())
	if err != nil {
		a.logger().Error("language packs", "err", logLine(err))
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language packs could not be read.")
		return LanguagePackInfo{}, false
	}
	for _, p := range packs {
		if p.Name == name {
			return p, true
		}
	}
	a.Error(w, r, http.StatusNotFound, "Not found", "No language pack of that name is installed.")
	return LanguagePackInfo{}, false
}

func (a *Admin) handleLanguagePackInstallForm(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	name := r.URL.Query().Get("name")
	var tag string
	if name != "" {
		p, ok := a.installedPack(w, r, lp, name)
		if !ok {
			return
		}
		tag = p.Tag
	}
	a.renderLanguagePackInstall(w, r, http.StatusOK, languagePackInstallData{Name: name, Title: languagePackTitle(name, tag)})
}

func (a *Admin) handleLanguagePackInstall(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	// The CSRF middleware may have parsed the form already.
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
				Title:   languagePackTitle("", ""),
				Summary: []ui.FieldError{{ID: "language-pack-file", Label: "File", Message: packTooLarge}},
			})
			return
		}
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read. Nothing was installed.")
		return
	}
	name := r.PostFormValue("name")
	title := languagePackTitle(name, name) // the pack name is its lower-cased tag
	fail := func(msg string) {
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Name: name, Title: title,
			Summary: []ui.FieldError{{ID: "language-pack-file", Label: "File", Message: msg}},
		})
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail("Choose a language pack file.")
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxLanguagePackUpload+1))
	if err != nil {
		fail("The file could not be read. Try again.")
		return
	}
	if len(data) > maxLanguagePackUpload {
		fail(packTooLarge)
		return
	}
	sum, err := lp.InspectLanguagePack(r.Context(), data)
	if err != nil {
		a.packFailure(w, r, err, fail)
		return
	}
	if name != "" && sum.Name != name {
		fail(fmt.Sprintf("This file is a pack for %s (%s). Choose a pack for %s.", localeDisplayName(sum.Tag), sum.Tag, name))
		return
	}
	if sum.Problem != "" {
		fail(sentence(sum.Problem))
		return
	}
	if sum.Confirm != nil {
		id, ok := a.staged.put(userFrom(r.Context()).ID, "upload", data)
		if !ok {
			fail("Too many pending installs. Finish or cancel the ones you started, or wait a few minutes.")
			return
		}
		a.renderLanguagePackInstall(w, r, http.StatusOK, languagePackInstallData{
			Name: name, Title: "Replace the " + localeDisplayName(sum.Tag) + " language pack?",
			Confirm: a.languagePackConfirm(id, name, sum),
		})
		return
	}
	if err := lp.InstallLanguagePack(r.Context(), data, false); err != nil {
		a.packFailure(w, r, err, fail)
		return
	}
	a.languagePackInstalled(w, r, sum)
}

// packFailure shows a refusal inline, or logs any other error and answers 500.
func (a *Admin) packFailure(w http.ResponseWriter, r *http.Request, err error, fail func(string)) {
	if msg, ok := packError(err); ok {
		fail(msg)
		return
	}
	a.logger().Error("language pack install", "err", logLine(err))
	a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language pack could not be installed.")
}

// languagePackConfirm builds the confirmation step; name is the pack an Update replaces ("" for a new one).
func (a *Admin) languagePackConfirm(staged, name string, sum LanguagePackSummary) *languagePackConfirm {
	c := &languagePackConfirm{
		Post:   a.url("settings", "locales", "packs", "confirm"),
		Title:  "This replaces the installed pack",
		Hidden: []hiddenField{{Name: "staged", Value: staged}},
	}
	if name != "" {
		c.Hidden = append(c.Hidden, hiddenField{Name: "name", Value: name})
	}
	info := sum.Confirm
	if info.Downgrade {
		c.Lines = append(c.Lines, fmt.Sprintf("Version %s is not newer than the installed %s.", info.NewVersion, info.OldVersion))
	}
	if info.SignerChange {
		c.Lines = append(c.Lines, fmt.Sprintf("It is signed by %s, not by the signer of the installed pack (%s).", signerOr(info.NewSigner), signerOr(info.OldSigner)))
	}
	return c
}

func signerOr(s string) string {
	if s == "" {
		return "nobody (unsigned)"
	}
	return s
}

// languagePackInstalled flashes the result and goes back to the card.
func (a *Admin) languagePackInstalled(w http.ResponseWriter, r *http.Request, sum LanguagePackSummary) {
	msg := fmt.Sprintf("Language pack “%s” %s installed.", localeDisplayName(sum.Tag), sum.Version)
	if sum.Updating {
		msg = fmt.Sprintf("Language pack “%s” updated to %s.", localeDisplayName(sum.Tag), sum.Version)
	}
	a.SetFlash(w, r, "success", msg)
	http.Redirect(w, r, a.url("settings", "locales")+"#language-packs", http.StatusSeeOther)
}

func (a *Admin) handleLanguagePackConfirm(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	user := userFrom(r.Context()).ID
	st, found := a.staged.take(user, r.PostForm.Get("staged"))
	if !found {
		a.ErrorBack(w, r, http.StatusGone, "Install expired", "Upload the pack again.", a.url("settings", "locales"), "Back to locales")
		return
	}
	name := r.PostForm.Get("name") // set when the install was an Update
	fail := func(msg string) {
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Name: name, Title: languagePackTitle(name, name), // the pack name is its lower-cased tag
			Summary: []ui.FieldError{{ID: "language-pack-file", Label: "File", Message: msg}},
		})
	}
	sum, err := lp.InspectLanguagePack(r.Context(), st.data)
	if err != nil {
		a.packFailure(w, r, err, fail)
		return
	}
	if r.PostForm.Get("confirm") != "1" {
		id, ok := a.staged.put(user, st.source, st.data)
		if !ok {
			fail("Too many pending installs. Finish or cancel the ones you started, or wait a few minutes.")
			return
		}
		c := a.languagePackConfirm(id, name, sum)
		if sum.Confirm == nil {
			c.Lines = nil
		}
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Title:   "Replace the " + localeDisplayName(sum.Tag) + " language pack?",
			Summary: []ui.FieldError{{ID: "confirm", Label: "Confirm", Message: "Tick the box to replace the installed pack."}},
			Confirm: c,
		})
		return
	}
	if err := lp.InstallLanguagePack(r.Context(), st.data, true); err != nil {
		a.packFailure(w, r, err, fail)
		return
	}
	a.languagePackInstalled(w, r, sum)
}

func (a *Admin) handleLanguagePackRemoveConfirm(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	p, ok := a.installedPack(w, r, lp, name)
	if !ok {
		return
	}
	a.renderConfirm(w, r, confirmData{
		Title: "Remove the " + localeDisplayName(p.Tag) + " language pack?", Label: "Remove pack", Danger: true, Message: removePackWarning(p.Tag),
		Post: a.url("settings", "locales", "packs", "remove", name), Back: a.url("settings", "locales") + "#language-packs",
	})
}

// handleLanguagePackRemove removes the pack. The Manager writes the audit row.
func (a *Admin) handleLanguagePackRemove(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	p, ok := a.installedPack(w, r, lp, name)
	if !ok {
		return
	}
	back := a.url("settings", "locales")
	if err := lp.RemoveLanguagePack(r.Context(), name); err != nil {
		var ref *Refusal
		switch {
		case errors.Is(err, ErrLanguagePackNotFound):
			a.Error(w, r, http.StatusNotFound, "Not found", "No language pack of that name is installed.")
		case errors.As(err, &ref):
			a.ErrorBack(w, r, http.StatusUnprocessableEntity, "Not removed", sentence(ref.Msg), back, "Back to locales")
		default:
			a.logger().Error("language pack remove", "err", logLine(err))
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language pack could not be removed.")
		}
		return
	}
	a.SetFlash(w, r, "success", fmt.Sprintf("Language pack “%s” removed.", localeDisplayName(p.Tag)))
	http.Redirect(w, r, back+"#language-packs", http.StatusSeeOther)
}
