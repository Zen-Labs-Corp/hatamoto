package admin

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/starter"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/user"
)

var setupSteps = []string{"Your account", "Admin address", "Your site", "Email", "Look", "Content", "Done"}

func steps(current int) []ui.Step {
	out := make([]ui.Step, len(setupSteps))
	for i, l := range setupSteps {
		out[i] = ui.Step{Label: l, Current: i == current, Done: i < current}
	}
	return out
}

type setupData struct {
	Steps  []ui.Step
	Errors []ui.FieldError
	// account
	Name, Email string
	Code        string // typed setup code, kept across a validation error
	CodeErr     string
	NameErr     string
	EmailErr    string
	PassErr     string
	MatchErr    string
	CodeHint    bool // a code exists (otherwise: restart the server)
	// site
	Site      siteForm
	Detected  string // origin the wizard is open on (hint only)
	SiteErrs  map[string]string
	Languages []ui.Option
	Timezones []ui.Option
	// email
	MailForm   emailFields
	EmailCheck string // the connection check refused the form
	// look
	Colour, ColourErr string
	ThemeItems        []ui.RadioCardItem
	// ContentItems are the three content choices as radio cards.
	ContentItems []ui.RadioCardItem
	// Back is the previous step's address; empty on the first steps.
	Back string
	// content
	Choice string
	Failed string
	Kits   bool // the kit card is shown, so the step continues instead of finishing
	// admin address
	Addr         *addressForm
	AddrLockText string // set when the address cannot be changed here
	// done
	Home    string
	Mail    bool
	Address string // the full admin address, also shown read-only when locked
	Emailed bool
	Links   []doneLink
}

// doneLink is one card on the Done step.
type doneLink struct{ Icon, Title, Href string }

func (a *Admin) mountSetup(public, authed *httpx.Group) {
	public.HandleFunc("GET /setup", a.handleSetupStart)
	public.HandleFunc("POST /setup", a.handleSetupAccount)

	owner := authed.Group("", a.RequireCan(authz.ActionSetupRun), a.setupOpen)
	// The step needs a recent password confirmation, as the Security page does.
	// The prompt comes on the GET so it returns here (no Referer is ever sent
	// from an admin page). The save asks for it only when it changes something.
	sudo := owner.Group("", a.RequireSudo)
	sudo.HandleFunc("GET "+setupAddressPath, a.handleSetupAddress)
	owner.HandleFunc("POST "+setupAddressPath, a.handleSetupAddressSave)
	sudo.HandleFunc("POST "+setupAddressPath+"/regenerate", a.handleSetupAddressRegen)
	owner.HandleFunc("GET "+setupAddressPath+"/strength", a.handleSetupAddressStrength)
	owner.HandleFunc("GET /setup/site", a.handleSetupSiteForm)
	owner.HandleFunc("POST /setup/site", a.handleSetupSite)
	owner.HandleFunc("GET /setup/email", a.handleSetupEmailForm)
	owner.HandleFunc("POST /setup/email", a.handleSetupEmail)
	owner.HandleFunc("GET /setup/theme", a.handleSetupThemeForm)
	owner.HandleFunc("POST /setup/theme", a.handleSetupTheme)
	owner.HandleFunc("GET /setup/content", a.handleSetupContentForm)
	owner.HandleFunc("POST /setup/content", a.handleSetupContent)
	a.mountSetupKit(owner, authed.Group("", a.RequireCan(authz.ActionSetupRun)))
	authed.Group("", a.RequireCan(authz.ActionSetupRun)).HandleFunc("GET /setup/done", a.handleSetupDone)
}

// setupCompleted reports a finished wizard (or no site config to ask).
func (a *Admin) setupCompleted(r *http.Request) bool {
	if a.deps.Site == nil {
		return true
	}
	cfg, err := a.deps.Site.Get(r.Context())
	return err != nil || cfg.SetupCompletedAt != nil
}

// setupOpen 404s the wizard once it is finished.
func (a *Admin) setupOpen(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.setupCompleted(r) {
			a.Error(w, r, http.StatusNotFound, "Page not found", "Setup is already finished.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// freshInstall reports an empty users table.
func (a *Admin) freshInstall(r *http.Request) bool {
	if a.deps.Finder == nil {
		return false
	}
	n, err := a.deps.Finder.Count(r.Context())
	return err == nil && n == 0
}

func (a *Admin) handleSetupStart(w http.ResponseWriter, r *http.Request) {
	if a.setupCompleted(r) {
		a.Error(w, r, http.StatusNotFound, "Page not found", "Setup is already finished.")
		return
	}
	if !a.freshInstall(r) {
		if _, _, ok := a.authenticate(r); ok {
			http.Redirect(w, r, a.adminPath+setupAddressPath, http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, a.adminPath+"/login", http.StatusSeeOther)
		return
	}
	a.renderAccount(w, r, http.StatusOK, setupData{})
}

func (a *Admin) renderAccount(w http.ResponseWriter, r *http.Request, status int, d setupData) {
	d.Steps = steps(0)
	d.CodeHint = a.deps.SetupCode != nil
	v := a.NewView(w, r, "Set up your site")
	v.SiteName = "Hatamoto setup" // the site has no name of its own until step 2
	v.Wide = true
	v.Data = d
	a.Render(w, r, status, "setup/account", v)
}

func (a *Admin) handleSetupAccount(w http.ResponseWriter, r *http.Request) {
	if a.setupCompleted(r) || !a.freshInstall(r) {
		a.Error(w, r, http.StatusNotFound, "Setup already completed", "This site already has an owner. Sign in instead.")
		return
	}
	d := setupData{Name: strings.TrimSpace(r.PostFormValue("name")), Email: strings.TrimSpace(r.PostFormValue("email")), Code: strings.TrimSpace(r.PostFormValue("code"))}
	code, pw, confirm := r.PostFormValue("code"), r.PostFormValue("password"), r.PostFormValue("confirm")
	add := func(id, label, msg string, field *string) {
		*field = msg
		d.Errors = append(d.Errors, ui.FieldError{ID: id, Label: label, Message: msg})
	}
	if !a.deps.SetupCode.Verify(code) {
		add("code", "Setup code", "That code is not right. It is in the server log, or in HATAMOTO_SETUP_CODE.", &d.CodeErr)
	}
	if d.Name == "" {
		add("name", "Name", "Enter your name", &d.NameErr)
	}
	if !strings.Contains(d.Email, "@") || strings.ContainsAny(d.Email, " <>") {
		add("email", "Email", "Enter a valid email address", &d.EmailErr)
	}
	if len(pw) < auth.MinPasswordLen {
		add("password", "Password", sentence(auth.ErrPasswordShort.Error()), &d.PassErr)
	}
	if pw != confirm {
		add("confirm", "Repeat the password", "The passwords do not match", &d.MatchErr)
	}
	if len(d.Errors) > 0 {
		a.renderAccount(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	if a.deps.Owners == nil || a.deps.Auth == nil {
		a.Error(w, r, http.StatusServiceUnavailable, "Setup unavailable", "The server is not ready.")
		return
	}
	u, err := a.deps.Owners.CreateFirstOwner(r.Context(), d.Name, d.Email, pw)
	switch {
	case errors.Is(err, auth.ErrSetupDone), errors.Is(err, user.ErrEmailAlreadyExists):
		a.Error(w, r, http.StatusNotFound, "Setup already completed", "This site already has an owner. Sign in instead.")
		return
	case err != nil:
		a.logger().Error("create first owner failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not create the account. Try again.")
		return
	}
	token, err := a.deps.Auth.IssueSession(r.Context(), u.ID, r.UserAgent(), middleware.GetClientIP(r))
	if err != nil {
		a.logger().Error("issue session failed", "err", err)
		http.Redirect(w, r, a.adminPath+"/login", http.StatusSeeOther)
		return
	}
	a.setSession(w, r, token)
	// The account step just proved the password, so the address step needs no second prompt.
	if a.deps.Sessions != nil {
		if sess, err := a.deps.Sessions.Validate(r.Context(), token); err == nil {
			a.sudo.store.Grant(sess.ID)
		}
	}
	http.Redirect(w, r, a.adminPath+setupAddressPath, http.StatusSeeOther)
}

func (a *Admin) renderSite(w http.ResponseWriter, r *http.Request, status int, f siteForm, errs map[string]string) {
	d := setupData{Steps: steps(2), Back: a.setupBackToAddress(), Detected: a.requestOrigin(r), Site: f, SiteErrs: errs, Languages: languageOptions(f.Language), Timezones: timezoneOptions(f.Timezone)}
	for _, k := range []struct{ id, label string }{{"name", "Site name"}, {"url", "Site address"}, {"language", "Language"}, {"timezone", "Time zone"}} {
		if m := errs[k.id]; m != "" {
			d.Errors = append(d.Errors, ui.FieldError{ID: k.id, Label: k.label, Message: m})
		}
	}
	v := a.NewView(w, r, "Your site")
	v.Wide = true
	v.Data = d
	a.Render(w, r, status, "setup/site", v)
}

func (a *Admin) handleSetupSiteForm(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.deps.Site.Get(r.Context())
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not load the site settings.")
		return
	}
	// The site address starts empty: pinning whatever origin the wizard was
	// opened on (localhost, a bare IP) would silently wrong every canonical
	// URL. The detected origin is only a hint.
	a.renderSite(w, r, http.StatusOK, siteFormFrom(cfg), nil)
}

func (a *Admin) handleSetupSite(w http.ResponseWriter, r *http.Request) {
	f := siteForm{Name: r.PostFormValue("name"), URL: r.PostFormValue("url"), Language: r.PostFormValue("language"), Timezone: r.PostFormValue("timezone")}
	if errs := f.validate(); len(errs) > 0 {
		a.renderSite(w, r, http.StatusUnprocessableEntity, f, errs)
		return
	}
	if err := a.saveSite(r.Context(), f); err != nil {
		a.logger().Error("setup: save site failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not save the settings.")
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditSettingsUpdated, "site", map[string]any{"changed": []string{"name", "url", "language", "timezone"}})
	http.Redirect(w, r, a.adminPath+"/setup/email", http.StatusSeeOther)
}

// The Email step is optional: Skip is a plain link to the next step, and a
// build without the email settings service goes straight past it.
func (a *Admin) handleSetupEmailForm(w http.ResponseWriter, r *http.Request) {
	if a.deps.EmailSettings == nil {
		http.Redirect(w, r, a.adminPath+"/setup/theme", http.StatusSeeOther)
		return
	}
	v, err := a.deps.EmailSettings.Get(r.Context())
	if err != nil {
		a.logger().Error("setup: email settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The email settings could not be loaded.")
		return
	}
	a.renderSetupEmail(w, r, http.StatusOK, v, emailSubmission{})
}

func (a *Admin) handleSetupEmail(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.EmailSettings
	if svc == nil {
		http.Redirect(w, r, a.adminPath+"/setup/theme", http.StatusSeeOther)
		return
	}
	stored, err := svc.Get(r.Context())
	if err != nil {
		a.logger().Error("setup: email settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The email settings could not be loaded.")
		return
	}
	res := a.submitEmail(r, svc, stored)
	switch {
	case res.fatal:
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not save the email settings.")
	case !res.saved:
		a.renderSetupEmail(w, r, http.StatusUnprocessableEntity, stored, res)
	default:
		if res.unchecked {
			a.SetFlash(w, r, "warning", emailUncheckedNotice)
		}
		http.Redirect(w, r, a.adminPath+"/setup/theme", http.StatusSeeOther)
	}
}

func (a *Admin) renderSetupEmail(w http.ResponseWriter, r *http.Request, status int, stored EmailSettingsView, res emailSubmission) {
	v := a.NewView(w, r, "Set up email")
	v.Wide = true
	v.Data = setupData{
		Steps: steps(3), Errors: res.errs, EmailCheck: res.checkFailed, Back: a.adminPath + "/setup/site",
		MailForm: newEmailFields(stored, res.echo, res.errs),
	}
	a.Render(w, r, status, "setup/email", v)
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// setupThemes lists the themes the Look step offers: every installed theme that policy lets run.
// Without a package manager it is the built-in theme alone.
func (a *Admin) setupThemes(ctx context.Context) []ThemeInfo {
	if a.deps.Growth.Packages != nil {
		if all, err := a.deps.Growth.Packages.Themes(ctx); err == nil {
			var out []ThemeInfo
			for _, t := range all {
				if t.Blocked == "" {
					out = append(out, t)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return []ThemeInfo{{Name: "default", Description: "The built-in theme.", Builtin: true, Active: true}}
}

// themeItems draws themes as radio cards; chosen (when set) overrides which one is selected.
func themeItems(themes []ThemeInfo, chosen string) []ui.RadioCardItem {
	items := make([]ui.RadioCardItem, 0, len(themes))
	for _, t := range themes {
		it := ui.RadioCardItem{Value: t.Name, Title: t.Name, Description: t.Description, Checked: t.Active}
		if t.Builtin {
			it.Title = "Default"
			if it.Description == "" {
				it.Description = "The built-in theme."
			}
		}
		if chosen != "" {
			it.Checked = t.Name == chosen
		}
		if t.Active {
			it.Tag = &ui.Badge{Label: "Active", Kind: "success"}
		}
		items = append(items, it)
	}
	return items
}

func (a *Admin) renderTheme(w http.ResponseWriter, r *http.Request, status int, colour, chosen, colourErr, themeErr string) {
	d := setupData{Steps: steps(4), Colour: colour, ColourErr: colourErr, Back: a.setupBackToEmail()}
	d.ThemeItems = themeItems(a.setupThemes(r.Context()), chosen)
	if themeErr != "" {
		d.Errors = append(d.Errors, ui.FieldError{ID: "theme-0", Label: "Theme", Message: themeErr})
	}
	if colourErr != "" {
		d.Errors = append(d.Errors, ui.FieldError{ID: "colour", Label: "Brand colour", Message: colourErr})
	}
	v := a.NewView(w, r, "Choose a look")
	v.Wide = true
	v.Data = d
	a.Render(w, r, status, "setup/theme", v)
}

// setupBackToEmail is where Back on the Look step goes: the Email step is skipped when the
// build has no email settings, and its form would send the owner straight forward again.
func (a *Admin) setupBackToEmail() string {
	if a.deps.EmailSettings == nil {
		return a.adminPath + "/setup/site"
	}
	return a.adminPath + "/setup/email"
}

// defaultBrandColour is what the Look step's colour picker shows when no colour is stored.
// Posting it back untouched is not an owner choice, so it is not stored: an unset colour
// lets the active theme's own accent apply.
const defaultBrandColour = "#0060df"

func (a *Admin) handleSetupThemeForm(w http.ResponseWriter, r *http.Request) {
	colour := defaultBrandColour
	if cfg, err := a.deps.Site.Get(r.Context()); err == nil && hexColour.MatchString(cfg.PrimaryColor) {
		colour = cfg.PrimaryColor
	}
	a.renderTheme(w, r, http.StatusOK, colour, "", "", "")
}

func (a *Admin) handleSetupTheme(w http.ResponseWriter, r *http.Request) {
	colour := strings.TrimSpace(r.PostFormValue("colour"))
	chosen := r.PostFormValue("theme")
	if !hexColour.MatchString(colour) || !validBrandColor(colour) {
		a.renderTheme(w, r, http.StatusUnprocessableEntity, colour, chosen, "Choose a colour", "")
		return
	}
	var pick *ThemeInfo
	if chosen != "" {
		themes := a.setupThemes(r.Context())
		for i := range themes {
			if themes[i].Name == chosen {
				pick = &themes[i]
			}
		}
		if pick == nil {
			a.renderTheme(w, r, http.StatusUnprocessableEntity, colour, "", "", "Choose one of the listed themes")
			return
		}
	}
	// The colour is saved first: if it fails nothing has changed yet, and a theme that then
	// cannot be switched on leaves the owner's colour kept and the step open to try again.
	// An untouched default is not saved while nothing is stored, so a theme's own accent shows.
	if a.colourChosen(r.Context(), colour) {
		if _, err := a.deps.Site.Update(r.Context(), siteUpdateColour(colour)); err != nil {
			a.logger().Error("setup: save colour failed", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not save the colour.")
			return
		}
	}
	if pick != nil && !pick.Active && a.deps.Growth.Packages != nil {
		if err := a.deps.Growth.Packages.Activate(r.Context(), pick.Name); err != nil {
			a.logger().Error("setup: activate theme failed", "theme", pick.Name, "err", err)
			a.invalidate(r.Context())
			a.renderTheme(w, r, http.StatusUnprocessableEntity, colour, chosen, "", "That theme could not be switched on. Pick another or continue with the current one.")
			return
		}
	}
	a.invalidate(r.Context())
	http.Redirect(w, r, a.adminPath+"/setup/content", http.StatusSeeOther)
}

// colourChosen reports whether the posted Look-step colour is an owner choice worth storing:
// anything but the picker default, or the default over an already stored colour.
// A failed read keeps the plain behaviour (store it).
func (a *Admin) colourChosen(ctx context.Context, colour string) bool {
	if !strings.EqualFold(colour, defaultBrandColour) {
		return true
	}
	cfg, err := a.deps.Site.Get(ctx)
	return err != nil || hexColour.MatchString(cfg.PrimaryColor)
}

// contentItems are the starting points of the Content step; "Start from a kit" is the fourth, offered
// only when the registry lists a kit.
func contentItems(choice string, kits bool) []ui.RadioCardItem {
	items := []ui.RadioCardItem{
		{Value: "empty", Title: "Start empty", Description: "Just a home page.", Checked: choice == "empty"},
		{Value: "starter", Title: "Install starter content", Description: "About and Contact pages, two blog posts, menus and a contact form.", Checked: choice == "starter"},
		{Value: "wordpress", Title: "Import from WordPress", Description: "Copy your pages, posts, media and menus and keep every old address working. Continues to the importer.", Checked: choice == "wordpress"},
	}
	if kits {
		items = append(items, ui.RadioCardItem{Value: "kit", Title: "Start from a kit", Description: "Install a ready-made site from the registry in one step: plugins, a theme, content types, pages and a menu. You review everything first.", Checked: choice == "kit"})
	}
	return items
}

// kitsOffered reports that the "Start from a kit" card is shown: the kit service is wired and the
// registry lists at least one kit within 3 seconds. Any error hides the card.
func (a *Admin) kitsOffered(r *http.Request) bool {
	if a.deps.Kits == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	_, available, err := a.deps.Kits.List(ctx)
	return err == nil && len(available) > 0
}

func (a *Admin) renderContent(w http.ResponseWriter, r *http.Request, status int, choice, failed string) {
	if choice == "" {
		choice = "empty"
	}
	v := a.NewView(w, r, "Start with content")
	v.Wide = true
	kits := a.kitsOffered(r)
	v.Data = setupData{Steps: steps(5), Choice: choice, Failed: failed, ContentItems: contentItems(choice, kits), Kits: kits, Back: a.adminPath + "/setup/theme"}
	a.Render(w, r, status, "setup/content", v)
}

func (a *Admin) handleSetupContentForm(w http.ResponseWriter, r *http.Request) {
	a.renderContent(w, r, http.StatusOK, "", "")
}

func (a *Admin) handleSetupContent(w http.ResponseWriter, r *http.Request) {
	choice := r.PostFormValue("content")
	if choice != "empty" && choice != "starter" && choice != "wordpress" && choice != "kit" {
		a.renderContent(w, r, http.StatusUnprocessableEntity, "empty", "Choose one of the options.")
		return
	}
	if choice == "kit" {
		// Setup stays open: the kit applies on its own screens, then finishSetup runs.
		if !a.kitsOffered(r) {
			a.renderContent(w, r, http.StatusUnprocessableEntity, "empty", "Kits are not available right now. Choose one of the other options.")
			return
		}
		http.Redirect(w, r, a.adminPath+"/setup/kit", http.StatusSeeOther)
		return
	}
	if choice == "starter" {
		if a.deps.Starter == nil {
			a.renderContent(w, r, http.StatusServiceUnavailable, choice, "Starter content is not available.")
			return
		}
		u := userFrom(r.Context())
		opts := starter.Options{SiteName: a.siteName(r.Context()), NotifyEmail: u.Email}
		if id, err := uuidOf(u.ID); err == nil {
			opts.UserID = &id
		}
		res, err := a.deps.Starter.Install(r.Context(), opts)
		if err != nil {
			a.logger().Error("starter content failed", "err", err)
			a.renderContent(w, r, http.StatusInternalServerError, choice, "Installing the starter content failed part-way. It is safe to try again: finished items are skipped.")
			return
		}
		a.SetFlash(w, r, "success", starterSummary(res))
		// The theme step seeded the locations its theme declares. The starter built its own
		// Header and Footer, so the core seed runs after it and finds the locations held.
		a.seedMenus(r)
		if err := a.completeSetup(r); err != nil {
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not finish setup.")
			return
		}
	} else if err := a.finishSetup(r); err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not finish setup.")
		return
	}
	if choice == "wordpress" {
		// Setup is finished; the import wizard takes over from here.
		http.Redirect(w, r, a.adminPath+importBase, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, a.adminPath+"/setup/done", http.StatusSeeOther)
}

// seedMenus seeds the core menu locations. Best effort: it never blocks setup.
func (a *Admin) seedMenus(r *http.Request) {
	if fn := a.deps.Content.SeedNewSiteMenus; fn != nil {
		if err := fn(r.Context()); err != nil {
			a.logger().Error("setup: seed menus failed", "err", err)
		}
	}
}

// finishSetup ends a choice that adds no content of its own: it seeds the menus, gives the first-boot
// home page the site name and marks setup complete. A kit applies first, so the menus it created
// hold their locations and the core seed leaves them alone.
func (a *Admin) finishSetup(r *http.Request) error {
	a.seedMenus(r)
	if a.deps.Starter != nil {
		// The server made the home page before this wizard asked for the site name; the starter
		// content renames it, the other choices do it here. Best effort.
		opts := starter.Options{SiteName: a.siteName(r.Context())}
		if u := userFrom(r.Context()); u != nil {
			if id, err := uuidOf(u.ID); err == nil {
				opts.UserID = &id
			}
		}
		if _, err := a.deps.Starter.NameSeedHome(r.Context(), opts); err != nil {
			a.logger().Warn("setup: naming the home page failed", "err", err)
		}
	}
	return a.completeSetup(r)
}

// completeSetup marks setup complete and gives an install that never answered the Stats step the default.
func (a *Admin) completeSetup(r *http.Request) error {
	if _, err := a.deps.Site.Update(r.Context(), siteUpdateDone()); err != nil {
		a.logger().Error("setup: mark complete failed", "err", err)
		return err
	}
	a.invalidate(r.Context())
	if a.deps.Stats != nil {
		if err := a.deps.Stats.ApplyDefault(r.Context()); err != nil {
			a.logger().Warn("setup: install stats default failed", "err", err)
		}
	}
	return nil
}

func (a *Admin) handleSetupDone(w http.ResponseWriter, r *http.Request) {
	v := a.NewView(w, r, "You are all set")
	v.Wide = true
	d := setupData{Steps: steps(6), Home: "/", Mail: a.mailConfigured(), Links: []doneLink{
		{Icon: "external", Title: "View your site", Href: "/"},
		{Icon: "edit", Title: "Edit pages and posts", Href: a.adminPath + "/entities"},
		{Icon: "users", Title: "Invite someone", Href: a.adminPath + "/settings/users"},
		{Icon: "settings", Title: "Change settings", Href: a.adminPath + "/settings"},
	}}
	if a.deps.Address != nil {
		d.Address = a.addressOrigin(r) + a.deps.Address.State().Path
		// The mail is built from the configured site address, never from the
		// request's Host: without one it carries the path alone.
		d.Emailed = a.setupAddressMail(r.Context(), userFrom(r.Context()), a.siteAddress(r)+a.deps.Address.State().Path)
	}
	v.Data = d
	a.Render(w, r, http.StatusOK, "setup/done", v)
}

// invalidate clears the rendered-page cache after a step changed what public
// pages show (site name, colour, homepage).
func (a *Admin) invalidate(ctx context.Context) {
	if a.deps.Invalidate != nil {
		a.deps.Invalidate(ctx)
	}
}
