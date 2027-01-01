package admin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/designprofile"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// Pick your look.
var (
	msgImportLookChoose      = i18n.AM("admin.import.look_choose", "Choose one of the listed themes.")
	msgImportLookLive        = i18n.AM("admin.import.look_live", "{theme} is now live.")
	msgImportLookLiveMatched = i18n.AM("admin.import.look_live_matched", "{theme} is now live with your matched look.")
	msgImportLookUnchanged   = i18n.AM("admin.import.look_unchanged", "{reason} Your site keeps its current theme.")

	msgImportLookUndoFail         = i18n.AM("admin.import.look_undo_fail", "Undo could not be prepared.")
	msgImportLookDownloadFail     = i18n.AM("admin.import.look_download_fail", "{theme} could not be downloaded.")
	msgImportLookCheckFail        = i18n.AM("admin.import.look_check_fail", "{theme} could not be checked.")
	msgImportLookNeedsConfirm     = i18n.AM("admin.import.look_needs_confirm", "{theme} needs a confirmation to install. Install it from the Themes page.")
	msgImportLookInstallFail      = i18n.AM("admin.import.look_install_fail", "{theme} could not be installed.")
	msgImportLookSwitchFail       = i18n.AM("admin.import.look_switch_fail", "{theme} could not be switched on.")
	msgImportLookSettingsReadFail = i18n.AM("admin.import.look_settings_read_fail", "The theme settings could not be read.")
	msgImportLookSettingsSaveFail = i18n.AM("admin.import.look_settings_save_fail", "The matched look could not be saved.")
	msgImportLookSettingsRejected = i18n.AM("admin.import.look_settings_rejected", "The theme did not accept the matched look.")

	msgImportLookSubmit       = i18n.AM("admin.import.look_submit", "Use selected theme")
	msgImportLookLaterDenied  = i18n.AM("admin.import.look_later_denied", "Your matched look is saved. Ask someone who can manage themes to apply it from the Themes page.")
	msgImportLookLater        = i18n.AM("admin.import.look_later", "Your matched look is saved and your site keeps its current theme. Use Apply matched look on the Themes page to try again later.")
	msgImportLookLaterStarter = i18n.AM("admin.import.look_later_starter", "{theme} can't be installed right now. Your matched look is saved and your site keeps its current theme. Use Apply matched look on the Themes page to try again later.")
	msgImportLookActive       = i18n.AM("admin.import.look_active", "Active")
	msgImportLookMatches      = i18n.AM("admin.import.look_matches", "Matches your old site. {description}")
	msgImportLookPreview      = i18n.AM("admin.import.look_preview", "Preview {theme}")
	msgImportLookDemo         = i18n.AM("admin.import.look_demo", "Demo of {theme}")
)

// lookMaxAlternatives is how many themes besides the starter the step offers.
const lookMaxAlternatives = 3

// lookCard is one theme the step offers.
type lookCard struct {
	Name, Title, Description, Screenshot string
	Installed, Contract                  bool
	Active                               bool
	// Demo is the theme's public demo (http or https) when it is not installed.
	Demo string
}

// lookOffer is what the step can offer for a profile.
type lookOffer struct {
	// Starter is nil when the starter theme cannot be installed or run right now.
	Starter *lookCard
	Alts    []lookCard
	// StarterTitle is the display name of the starter, available or not.
	StarterTitle string
}

func (o lookOffer) cards() []lookCard {
	if o.Starter == nil {
		return o.Alts
	}
	return append([]lookCard{*o.Starter}, o.Alts...)
}

func (o lookOffer) find(name string) (lookCard, bool) {
	for _, c := range o.cards() {
		if c.Name == name {
			return c, true
		}
	}
	return lookCard{}, false
}

type importLookData struct {
	Steps   []ui.Step
	Run     *importjob.Run
	Theme   string // the old site's theme, as detected
	Matched []string
	Items   []ui.RadioCardItem
	// Previews are the links shown under the cards: a preview of an installed
	// theme, a demo of one that is not installed yet.
	Previews []ui.Button
	// Later is the callout shown when the matched look cannot be applied now.
	Later  string
	Error  string
	Action string
	Back   string
	Submit string
}

// loadLookRun loads the run of the look step. It answers false after sending
// a redirect to the report when the run has no profile to apply.
func (a *Admin) loadLookRun(w http.ResponseWriter, r *http.Request) (*importjob.Run, bool) {
	_, run, ok := a.loadRun(w, r)
	if !ok {
		return nil, false
	}
	if run.Status != importjob.StatusCompleted || run.Result == nil || run.Result.Design == nil {
		http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
		return nil, false
	}
	return run, true
}

func (a *Admin) handleImportLook(w http.ResponseWriter, r *http.Request) {
	run, ok := a.loadLookRun(w, r)
	if !ok {
		return
	}
	a.renderImportLook(w, r, http.StatusOK, run, "", "", false)
}

func (a *Admin) handleImportLookApply(w http.ResponseWriter, r *http.Request) {
	// Installing and switching a theme is theme management, whatever route asks.
	if !a.requireCan(w, r, authz.ActionThemeManage) {
		return
	}
	run, ok := a.loadLookRun(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	chosen := r.PostFormValue("theme")
	offer := a.lookOffer(r, run.Result.Design.Profile)
	card, found := offer.find(chosen)
	pk := a.deps.Growth.Packages
	if !found || pk == nil {
		a.renderImportLook(w, r, http.StatusUnprocessableEntity, run, chosen, l.T(msgImportLookChoose), false)
		return
	}
	if msg := a.applyLook(r.Context(), l, pk, run.ID, card, run.Result.Design.Profile); msg != "" {
		a.renderImportLook(w, r, http.StatusUnprocessableEntity, run, chosen, msg, true)
		return
	}
	a.invalidate(r.Context())
	msg := l.T(msgImportLookLive, i18n.A("theme", card.Title))
	if card.Contract {
		msg = l.T(msgImportLookLiveMatched, i18n.A("theme", card.Title))
	}
	a.SetFlash(w, r, "success", msg)
	http.Redirect(w, r, a.adminPath+"/theme/themes", http.StatusSeeOther)
}

// applyLook puts a theme live with the matched look, through the same package
// calls as the Themes page: install when missing, save the settings the theme
// declares, then activate. Activate comes last, so a failure before it leaves
// the live theme alone. It returns "" on success, else a sentence for the owner.
func (a *Admin) applyLook(ctx context.Context, l i18n.Localizer, pk PackageAdmin, runID uuid.UUID, c lookCard, p designprofile.Profile) string {
	// unchanged is a failure sentence with the note that the live theme stays.
	unchanged := func(reason string) string { return l.T(msgImportLookUnchanged, i18n.A("reason", reason)) }
	// The undo record comes first: a design change never lands without it.
	if err := a.recordLook(ctx, pk, runID, c, p); err != nil {
		a.logger().Error("import look: undo record failed", "run", runID, "err", err)
		return unchanged(l.T(msgImportLookUndoFail))
	}
	if !c.Installed {
		data, err := pk.Fetch(ctx, "theme", c.Name)
		if err != nil {
			return a.lookFailure(l, err, unchanged(l.T(msgImportLookDownloadFail, i18n.A("theme", c.Title))))
		}
		sum, err := pk.Inspect(ctx, data)
		if err != nil {
			return a.lookFailure(l, err, unchanged(l.T(msgImportLookCheckFail, i18n.A("theme", c.Title))))
		}
		if sum.Problem != "" {
			return unchanged(sum.Problem)
		}
		if sum.Confirm != nil {
			return unchanged(l.T(msgImportLookNeedsConfirm, i18n.A("theme", c.Title)))
		}
		if err := pk.Install(ctx, data, "registry", nil, false); err != nil {
			return a.lookFailure(l, err, unchanged(l.T(msgImportLookInstallFail, i18n.A("theme", c.Title))))
		}
	}
	if designprofile.Supports(pk.ThemeSettingsSchema(ctx, c.Name)) {
		if msg := a.saveLookSettings(ctx, l, pk, c.Name, p); msg != "" {
			return unchanged(msg)
		}
	}
	if err := pk.Activate(ctx, c.Name); err != nil {
		return a.lookFailure(l, err, unchanged(l.T(msgImportLookSwitchFail, i18n.A("theme", c.Title))))
	}
	return ""
}

// recordLook ledgers what applying c changes: the theme that is live now (theme_active)
// and, when the matched look is saved into the theme's settings, the theme settings.
func (a *Admin) recordLook(ctx context.Context, pk PackageAdmin, runID uuid.UUID, c lookCard, p designprofile.Profile) error {
	themes, err := pk.Themes(ctx)
	if err != nil {
		return err
	}
	prev := ""
	for _, t := range themes {
		if t.Active {
			prev = t.Name
		}
	}
	before, err := jsonx.Marshal(map[string]string{"theme": prev})
	if err != nil {
		return err
	}
	entries := []wpimport.LedgerEntry{{Kind: wpimport.LedgerThemeActive, Target: c.Name, Action: wpimport.ActionChanged, Label: c.Title, Before: before}}
	if designprofile.Supports(pk.ThemeSettingsSchema(ctx, c.Name)) {
		entries = append(entries, wpimport.LedgerEntry{Kind: wpimport.LedgerThemeSettings, Target: c.Name, Action: wpimport.ActionChanged, Label: c.Title})
	}
	return a.deps.Import.RecordLook(ctx, runID, entries)
}

func (a *Admin) saveLookSettings(ctx context.Context, l i18n.Localizer, pk PackageAdmin, name string, p designprofile.Profile) string {
	cur, err := pk.ThemeSettings(ctx, name)
	if err != nil {
		a.logger().Error("import look: read theme settings failed", "theme", name, "err", err)
		return l.T(msgImportLookSettingsReadFail)
	}
	mapped, _ := designprofile.MapDetected(p)
	errs, err := pk.SaveThemeSettings(ctx, name, designprofile.Merge(cur, mapped))
	if err != nil {
		a.logger().Error("import look: save theme settings failed", "theme", name, "err", err)
		return l.T(msgImportLookSettingsSaveFail)
	}
	if len(errs) > 0 {
		return l.T(msgImportLookSettingsRejected)
	}
	return ""
}

// lookFailure is the sentence for a failed package call: a refusal is readable
// as it is, anything else is logged and replaced by fallback.
func (a *Admin) lookFailure(l i18n.Localizer, err error, fallback string) string {
	var ref *Refusal
	if errors.As(err, &ref) {
		return l.T(msgImportLookUnchanged, i18n.A("reason", ref.Msg))
	}
	a.logger().Error("import look: package operation failed", "err", err)
	return fallback
}

// lookOffer works out the starter and the alternatives. Nothing here writes.
func (a *Admin) lookOffer(r *http.Request, p designprofile.Profile) lookOffer {
	name, title := designprofile.Starter()
	offer := lookOffer{StarterTitle: title}
	pk := a.deps.Growth.Packages
	if pk == nil || name == "" {
		return offer
	}
	ctx := r.Context()
	reg, info := a.themeRegistry(r, pk)
	entries := map[string]RegistryEntry{}
	for _, e := range reg.Entries {
		if e.Kind == "theme" && !e.Developer {
			entries[e.Name] = e
		}
	}
	runnable := func(t ThemeInfo) bool { return !t.Builtin && t.Name != "default" && t.Blocked == "" && t.Revoked == "" }

	var cands []designprofile.Candidate
	desc := map[string]string{}
	for n, t := range info {
		if !runnable(t) {
			continue
		}
		e := entries[n]
		cands = append(cands, designprofile.Candidate{Name: n, Title: firstOf(e.Title, n), SiteType: e.SiteType, Screenshot: e.Screenshot, Homepage: e.Homepage,
			Dark: slices.Contains(e.Flags, "dark"), Installed: true, FirstParty: e.Tier == "first-party", Featured: e.Featured,
			Contract: designprofile.Supports(pk.ThemeSettingsSchema(ctx, n))})
		desc[n] = firstOf(t.Description, e.Description)
	}
	for n, e := range entries {
		if _, ok := info[n]; ok {
			continue
		}
		cands = append(cands, designprofile.Candidate{Name: n, Title: firstOf(e.Title, n), SiteType: e.SiteType, Screenshot: e.Screenshot, Homepage: e.Homepage,
			Dark: slices.Contains(e.Flags, "dark"), FirstParty: e.Tier == "first-party", Featured: e.Featured})
		desc[n] = e.Description
	}
	card := func(c designprofile.Candidate) lookCard {
		out := lookCard{Name: c.Name, Title: c.Title, Description: desc[c.Name], Screenshot: httpsURL(c.Screenshot), Installed: c.Installed, Contract: c.Contract, Active: info[c.Name].Active}
		if !c.Installed {
			out.Demo = httpURL(c.Homepage)
		}
		return out
	}

	t, installed := info[name]
	e, listed := entries[name]
	switch {
	case installed && runnable(t):
		offer.Starter = &lookCard{Name: name, Title: firstOf(e.Title, title), Installed: true, Contract: designprofile.Supports(pk.ThemeSettingsSchema(ctx, name)), Active: t.Active,
			Screenshot: httpsURL(e.Screenshot), Description: firstOf(t.Description, e.Description)}
	case !installed && listed:
		offer.Starter = &lookCard{Name: name, Title: firstOf(e.Title, title), Screenshot: httpsURL(e.Screenshot), Description: e.Description, Demo: httpURL(e.Homepage)}
	}
	if offer.Starter != nil {
		offer.StarterTitle = offer.Starter.Title
	}
	for _, c := range designprofile.Recommend(p, name, cands, lookMaxAlternatives) {
		offer.Alts = append(offer.Alts, card(c))
	}
	return offer
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// httpsURL returns s when it is an https URL, else "".
func httpsURL(s string) string {
	if u := httpURL(s); strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

func (a *Admin) renderImportLook(w http.ResponseWriter, r *http.Request, status int, run *importjob.Run, chosen, errMsg string, failed bool) {
	l := a.requestLocalizer(r)
	design := run.Result.Design
	offer := a.lookOffer(r, design.Profile)
	d := importLookData{Steps: importStepList(l, 5), Run: run, Theme: design.Profile.Theme, Error: errMsg,
		Action: a.runURL(run.ID) + "/look", Back: a.runURL(run.ID), Submit: l.T(msgImportLookSubmit)}
	if sec := wpimport.DesignSection(run.Result); sec != nil {
		for _, ln := range sec.Lines {
			if ln.Status == wpimport.LineImported || ln.Status == wpimport.LinePartly {
				d.Matched = append(d.Matched, strings.TrimSpace(ln.Label+": "+ln.Detail))
			}
		}
	}
	canApply := a.can(r.Context(), authz.ActionThemeManage)
	if !canApply {
		// Without theme.manage the step shows what was matched and the way back only.
		d.Later = l.T(msgImportLookLaterDenied)
		offer = lookOffer{}
	} else if offer.Starter == nil || failed {
		d.Later = l.T(msgImportLookLater)
		if offer.Starter == nil {
			d.Later = l.T(msgImportLookLaterStarter, i18n.A("theme", offer.StarterTitle))
		}
	}
	for i, c := range offer.cards() {
		it := ui.RadioCardItem{Value: c.Name, Title: c.Title, Description: c.Description, Image: c.Screenshot, Checked: chosen == c.Name}
		if chosen == "" && i == 0 && offer.Starter != nil {
			it.Checked = true
		}
		if c.Active {
			it.Tag = &ui.Badge{Label: l.T(msgImportLookActive), Kind: "success"}
		}
		if i == 0 && offer.Starter != nil {
			// The button keeps "Use selected theme": the owner may pick another card, and a
			// button naming the starter would then install a theme it does not name.
			it.Description = strings.TrimSpace(l.T(msgImportLookMatches, i18n.A("description", c.Description)))
		}
		d.Items = append(d.Items, it)
		switch {
		case c.Installed:
			d.Previews = append(d.Previews, ui.Button{Label: l.T(msgImportLookPreview, i18n.A("theme", c.Title)), Variant: "ghost", Href: a.adminPath + "/preview/theme/" + c.Name,
				Attrs: map[string]string{"target": "_blank", "rel": "noopener"}})
		case c.Demo != "":
			d.Previews = append(d.Previews, ui.Button{Label: l.T(msgImportLookDemo, i18n.A("theme", c.Title)), Variant: "ghost", Href: c.Demo,
				Attrs: map[string]string{"target": "_blank", "rel": "noopener"}})
		}
	}
	v := a.NewView(w, r, l.T(msgImportStepLook))
	v.Width = "narrow"
	v.Data = d
	a.Render(w, r, status, "import/look", v)
}
