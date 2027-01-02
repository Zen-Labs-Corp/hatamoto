package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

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
func formatSentence(l i18n.Localizer, e *i18n.FormatError) string {
	got, lo := i18n.A("got", strconv.Itoa(e.Got)), i18n.A("min", strconv.Itoa(e.Min))
	if e.Min == e.Max {
		return l.T(msgPackFormatOne, got, lo)
	}
	return l.T(msgPackFormatRange, got, lo, i18n.A("max", strconv.Itoa(e.Max)))
}

// packError is the inline message for an install error; ok false = a server error (log, 500).
func packError(l i18n.Localizer, err error) (string, bool) {
	var fe *i18n.FormatError
	var ref *Refusal
	switch {
	case errors.As(err, &fe):
		return formatSentence(l, fe), true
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
	l := a.requestLocalizer(r)
	c := &languagePacksCard{Install: a.url("settings", "locales", "packs", "install"), Retry: a.url("settings", "locales") + "#language-packs"}
	packs, err := lp.LanguagePacks(r.Context())
	if err != nil {
		a.logger().Error("language packs", "err", logLine(err))
		c.Error = l.T(msgPackListFailRetry)
	}
	c.Table = ui.Table{
		ID: "language-packs-table", Caption: l.T(msgPackCaption), BaseURL: a.url("settings", "locales"), CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "language", Label: l.T(msgPackColLanguage)}, {Key: "version", Label: l.T(msgPackColVersion)}, {Key: "signer", Label: l.T(msgPackColSigner)}, {Key: "public", Label: l.T(msgPackColPublic)}, {Key: "admin", Label: l.T(msgPackColAdmin)}},
		Empty:   ui.Empty{Icon: "globe", Title: l.T(msgPackEmptyTitle), Body: l.T(msgPackEmptyBody)},
	}
	for _, p := range packs {
		c.Table.Rows = append(c.Table.Rows, a.languagePackRow(l, p, c.Install))
	}
	return c
}

func (a *Admin) languagePackRow(l i18n.Localizer, p LanguagePackInfo, install string) ui.Row {
	name := localeDisplayName(p.Tag)
	first := ui.Cell{Text: name, Sub: p.Tag}
	if !p.Loaded {
		first.Tag = &ui.Badge{Label: l.T(msgPackNotLoaded), Kind: "warning"}
		first.Notes = []string{l.T(msgPackEnglishUsed)}
		if p.Unread {
			first.Notes = []string{l.T(msgPackUnread)}
		}
	}
	signer := ui.Cell{Badge: &ui.Badge{Label: l.T(msgPackUnsigned), Kind: "warning"}}
	if p.Signed {
		signer = ui.Cell{Text: p.Signer}
	}
	public := ui.Cell{Text: "—"}
	if p.Loaded && p.Public.Present && p.Public.Available {
		public = ui.Cell{Text: fmt.Sprintf("%d%%", p.Public.Percent)}
		if n := p.Public.Outdated; n > 0 {
			public.Tag = &ui.Badge{Label: l.Plural(msgPackOutdated, n), Kind: "warning"}
		}
	}
	adminText := ui.Cell{Text: "—"}
	if p.Loaded && p.Admin.Present {
		if p.Admin.Used {
			adminText = ui.Cell{Text: l.T(msgPackInUse), Notes: []string{l.T(msgPackAdminPercent, i18n.A("percent", strconv.Itoa(p.Admin.Percent)))}}
		} else {
			adminText = ui.Cell{Text: l.T(msgPackNotUsed), Notes: []string{l.T(msgPackAdminNoMatch)}}
		}
	}
	remove := a.url("settings", "locales", "packs", "remove", p.Name)
	return ui.Row{
		ID: p.Name, Label: name,
		Cells: []ui.Cell{first, {Text: p.Version, Nowrap: true}, signer, public, adminText},
		Actions: []ui.Action{
			{Label: l.T(msgPackUpdate), Href: install + "?name=" + url.QueryEscape(p.Name)},
			{Label: l.T(msgLocalesRemove), Href: remove, Post: remove, ConfirmLabel: l.T(msgPackRemovePack), Danger: true, Confirm: removePackWarning(l, p.Tag)},
		},
	}
}

func removePackWarning(l i18n.Localizer, tag string) string {
	return l.T(msgPackRemoveWarning, i18n.A("name", localeDisplayName(tag)))
}

// maxLanguagePackUpload is the largest pack the form takes (the catalog cap).
const maxLanguagePackUpload = i18n.PackMaxBytes

// maxLanguagePackBody bounds the whole upload form: the pack plus form overhead.
const maxLanguagePackBody = maxLanguagePackUpload + 1<<20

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
		a.unavailableT(w, r, msgPackUnavailable)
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

func languagePackTitle(l i18n.Localizer, name, tag string) string {
	if name == "" {
		return l.T(msgPackInstallTitle)
	}
	return l.T(msgPackUpdateTitle, i18n.A("name", localeDisplayName(tag)))
}

// installedPack finds the installed pack called name; ok false = 404 sent (or 500 when the list failed).
func (a *Admin) installedPack(w http.ResponseWriter, r *http.Request, lp LanguagePackAdmin, name string) (LanguagePackInfo, bool) {
	packs, err := lp.LanguagePacks(r.Context())
	if err != nil {
		a.logger().Error("language packs", "err", logLine(err))
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgPackListFail)
		return LanguagePackInfo{}, false
	}
	for _, p := range packs {
		if p.Name == name {
			return p, true
		}
	}
	a.errorT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgPackNotInstalled)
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
	a.renderLanguagePackInstall(w, r, http.StatusOK, languagePackInstallData{Name: name, Title: languagePackTitle(a.requestLocalizer(r), name, tag)})
}

func (a *Admin) handleLanguagePackInstall(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	// The CSRF middleware may have parsed the form already.
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
				Title:   languagePackTitle(l, "", ""),
				Summary: []ui.FieldError{{ID: "language-pack-file", Label: l.T(msgPackFile), Message: l.T(msgPackTooLarge, i18n.A("command", "hatamoto package install"))}},
			})
			return
		}
		a.errorT(w, r, http.StatusBadRequest, msgLocalesBadRequest, msgPackFormUnreadable)
		return
	}
	name := r.PostFormValue("name")
	title := languagePackTitle(l, name, name) // the pack name is its lower-cased tag
	fail := func(msg string) {
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Name: name, Title: title,
			Summary: []ui.FieldError{{ID: "language-pack-file", Label: l.T(msgPackFile), Message: msg}},
		})
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(l.T(msgPackNoFile))
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxLanguagePackUpload+1))
	if err != nil {
		fail(l.T(msgPackFileUnreadable))
		return
	}
	if len(data) > maxLanguagePackUpload {
		fail(l.T(msgPackTooLarge, i18n.A("command", "hatamoto package install")))
		return
	}
	sum, err := lp.InspectLanguagePack(r.Context(), data)
	if err != nil {
		a.packFailure(w, r, err, fail)
		return
	}
	if name != "" && sum.Name != name {
		fail(l.T(msgPackWrongPack, i18n.A("name", localeDisplayName(sum.Tag)), i18n.A("tag", sum.Tag), i18n.A("pack", name)))
		return
	}
	if sum.Problem != "" {
		fail(sentence(sum.Problem))
		return
	}
	if sum.Confirm != nil {
		id, ok := a.staged.put(userFrom(r.Context()).ID, "upload", data)
		if !ok {
			fail(l.T(msgPackTooManyPending))
			return
		}
		a.renderLanguagePackInstall(w, r, http.StatusOK, languagePackInstallData{
			Name: name, Title: l.T(msgPackReplaceTitle, i18n.A("name", localeDisplayName(sum.Tag))),
			Confirm: a.languagePackConfirm(l, id, name, sum),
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
	if msg, ok := packError(a.requestLocalizer(r), err); ok {
		fail(msg)
		return
	}
	a.logger().Error("language pack install", "err", logLine(err))
	a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgPackInstallFail)
}

// languagePackConfirm builds the confirmation step; name is the pack an Update replaces ("" for a new one).
func (a *Admin) languagePackConfirm(l i18n.Localizer, staged, name string, sum LanguagePackSummary) *languagePackConfirm {
	c := &languagePackConfirm{
		Post:   a.url("settings", "locales", "packs", "confirm"),
		Title:  l.T(msgPackConfirmTitle),
		Hidden: []hiddenField{{Name: "staged", Value: staged}},
	}
	if name != "" {
		c.Hidden = append(c.Hidden, hiddenField{Name: "name", Value: name})
	}
	info := sum.Confirm
	if info.Downgrade {
		c.Lines = append(c.Lines, l.T(msgPackNotNewer, i18n.A("new", info.NewVersion), i18n.A("old", info.OldVersion)))
	}
	if info.SignerChange {
		c.Lines = append(c.Lines, l.T(msgPackSignerChange, i18n.A("new", signerOr(l, info.NewSigner)), i18n.A("old", signerOr(l, info.OldSigner))))
	}
	return c
}

func signerOr(l i18n.Localizer, s string) string {
	if s == "" {
		return l.T(msgPackSignerNobody)
	}
	return s
}

// languagePackInstalled flashes the result and goes back to the card.
func (a *Admin) languagePackInstalled(w http.ResponseWriter, r *http.Request, sum LanguagePackSummary) {
	id := msgPackInstalled
	if sum.Updating {
		id = msgPackUpdated
	}
	a.flashT(w, r, "success", id, i18n.A("name", localeDisplayName(sum.Tag)), i18n.A("version", sum.Version))
	http.Redirect(w, r, a.url("settings", "locales")+"#language-packs", http.StatusSeeOther)
}

func (a *Admin) handleLanguagePackConfirm(w http.ResponseWriter, r *http.Request) {
	lp, ok := a.languagePacks(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgLocalesBadRequest, msgLocalesFormUnreadable)
		return
	}
	l := a.requestLocalizer(r)
	user := userFrom(r.Context()).ID
	st, found := a.staged.take(user, r.PostForm.Get("staged"))
	if !found {
		a.errorBackT(w, r, http.StatusGone, msgPackExpired, msgPackUploadAgain, a.url("settings", "locales"), msgPackBack)
		return
	}
	name := r.PostForm.Get("name") // set when the install was an Update
	fail := func(msg string) {
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Name: name, Title: languagePackTitle(l, name, name), // the pack name is its lower-cased tag
			Summary: []ui.FieldError{{ID: "language-pack-file", Label: l.T(msgPackFile), Message: msg}},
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
			fail(l.T(msgPackTooManyPending))
			return
		}
		c := a.languagePackConfirm(l, id, name, sum)
		if sum.Confirm == nil {
			c.Lines = nil
		}
		a.renderLanguagePackInstall(w, r, http.StatusUnprocessableEntity, languagePackInstallData{
			Title:   l.T(msgPackReplaceTitle, i18n.A("name", localeDisplayName(sum.Tag))),
			Summary: []ui.FieldError{{ID: "confirm", Label: l.T(msgCommonConfirm), Message: l.T(msgPackTickBox)}},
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
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgPackRemoveTitle, i18n.A("name", localeDisplayName(p.Tag))), Label: l.T(msgPackRemovePack), Danger: true, Message: removePackWarning(l, p.Tag),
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
			a.errorT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgPackNotInstalled)
		case errors.As(err, &ref):
			a.ErrorBack(w, r, http.StatusUnprocessableEntity, a.T(r, msgLocalesNotRemoved), sentence(ref.Msg), back, a.T(r, msgPackBack))
		default:
			a.logger().Error("language pack remove", "err", logLine(err))
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgPackRemoveFail)
		}
		return
	}
	a.flashT(w, r, "success", msgPackRemoved, i18n.A("name", localeDisplayName(p.Tag)))
	http.Redirect(w, r, back+"#language-packs", http.StatusSeeOther)
}
