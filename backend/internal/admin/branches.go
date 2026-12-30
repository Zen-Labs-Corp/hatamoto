package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/previewsite"
)

// Text read only by the branch templates.
var (
	_ = i18n.AM("admin.branch.name_label", "Branch name")
	_ = i18n.AM("admin.branch.create", "Create branch")
)

// Admin text of the Branches list, the Branch page and the branch switch.
var (
	msgBranchesTitle       = i18n.AM("admin.branch.list_title", "Branches")
	msgBranchTitle         = i18n.AM("admin.branch.page_title", "Branch")
	msgBranchNew           = i18n.AM("admin.branch.new", "New branch")
	msgBranchCreated       = i18n.AM("admin.branch.created", "Branch created.")
	msgBranchSwitched      = i18n.AM("admin.branch.switched", "Switched to branch {name}.")
	msgBranchSwitchedLv    = i18n.AM("admin.branch.switched_live", "Switched to Live.")
	msgBranchUnavailable   = i18n.AM("admin.branch.unavailable", "That branch is not open.")
	msgBranchCap           = i18n.AM("admin.branch.cap", "You have {max} open branches, the most a site can have.")
	msgBranchNameTaken     = i18n.AM("admin.branch.name_taken", "An open branch already has that name.")
	msgBranchNameInvalid   = i18n.AM("admin.branch.name_invalid", "Use 1 to 80 characters for the name.")
	msgBranchFailed        = i18n.AM("admin.branch.failed", "The branch could not be created.")
	msgBranchTableCap      = i18n.AM("admin.branch.table_caption", "Branches")
	msgBranchColName       = i18n.AM("admin.branch.col_name", "Name")
	msgBranchColOwner      = i18n.AM("admin.branch.col_owner", "Owner")
	msgBranchColChanges    = i18n.AM("admin.branch.col_changes", "Changes")
	msgBranchColConflicts  = i18n.AM("admin.branch.col_conflicts", "Conflicts")
	msgBranchColStatus     = i18n.AM("admin.branch.col_status", "Status")
	msgBranchEmptyTitle    = i18n.AM("admin.branch.empty_title", "No branches")
	msgBranchEmptyBody     = i18n.AM("admin.branch.empty_body", "A branch holds changes away from the live site until they are merged. Create one to start.")
	msgBranchOpen          = i18n.AM("admin.branch.status_open", "Open")
	msgBranchMerged        = i18n.AM("admin.branch.status_merged", "Merged")
	msgBranchMergedUndone  = i18n.AM("admin.branch.status_merged_undone", "Merged (undone)")
	msgBranchInReview      = i18n.AM("admin.branch.status_in_review", "In review")
	msgBranchChipMerged    = i18n.AM("admin.branch.chip_merged", "Merged {date} by {name}")
	msgBranchChipMergedAt  = i18n.AM("admin.branch.chip_merged_plain", "Merged {date}")
	msgBranchDiscarded     = i18n.AM("admin.branch.status_discarded", "Discarded")
	msgBranchChipOwner     = i18n.AM("admin.branch.chip_owner", "Owner: {name}")
	msgBranchChipCreated   = i18n.AM("admin.branch.chip_created", "Created {when}")
	msgBranchChipChanges   = i18n.AP("admin.branch.chip_changes", "{n} changes", "one", "{n} change")
	msgBranchChipConflicts = i18n.AP("admin.branch.chip_conflicts", "{n} conflicts", "one", "{n} conflict")

	// Text only the templates read.
	_ = i18n.AM("admin.branch.show_closed", "Show merged and discarded")
	_ = i18n.AM("admin.branch.apply", "Apply")
	_ = i18n.AM("admin.branch.back_to_list", "All branches")
	_ = i18n.AM("admin.branch.name_help", "A short name, for example Spring sale.")
	_ = i18n.AM("admin.branch.dialog_desc", "A branch keeps your changes away from the live site.")
)

// branchesPage is the data of the Branches list.
type branchesPage struct {
	Table      ui.Table
	Actions    []ui.Button
	ShowClosed bool
	// Error is the summary of a refused create; NameError is the same message on the name field.
	Error, NameError, Name string
	// Next is where a create returns to.
	Next string
}

// branchFacts is the data of the Branch page.
type branchFacts struct {
	Branch *branch.Branch
	Status *ui.Badge
	// Chips are the owner, the creation time and the number of changes.
	Chips []string
	// Groups are the changes by kind; Conflicts counts the items that conflict with live; Open is set for an open branch.
	Groups    []branchGroup
	Conflicts int
	Open      bool
	// Empty is set when nothing has been saved on the branch.
	Empty bool
	// Merge is the action block: the merge, review, undo and discard buttons, their dialogs and the status note.
	Merge *branchActions
	// Actions are the page header buttons; Link is the Share preview link dialog, nil when the user may not share.
	Actions []ui.Button
	Link    *branchLinkForm
}

// mountBranches registers the Branches list, create, switch and the Branch page; they answer 404 when branches are off.
func (a *Admin) mountBranches(authed *httpx.Group) {
	g := authed.Group("/branches", a.RequireCan(authz.ActionBranchUse))
	g.HandleFunc("GET /", a.handleBranches)
	g.HandleFunc("POST /", a.handleBranchCreate)
	g.HandleFunc("POST /switch", a.handleBranchSwitch)
	g.HandleFunc("GET /{id}", a.handleBranch)
	g.HandleFunc("POST /{id}/preview-link", a.handleBranchPreviewLink)
	g.HandleFunc("POST /{id}/items/{item}/keep", a.handleBranchKeep)
	g.HandleFunc("POST /{id}/items/{item}/take-live", a.handleBranchTakeLive)
	g.HandleFunc("POST /{id}/discard", a.handleBranchDiscard)
	g.HandleFunc("POST /{id}/review", a.handleBranchReview)
	g.HandleFunc("POST /{id}/review/approve", a.handleBranchApprove)
	g.HandleFunc("POST /{id}/review/send-back", a.handleBranchSendBack)
	g.HandleFunc("POST /{id}/review/withdraw", a.handleBranchWithdraw)
	// Merging and undoing rewrite live content, so they need branch.merge and the password again.
	m := g.Group("", a.RequireCan(authz.ActionBranchMerge), a.RequireSudo)
	m.HandleFunc("POST /{id}/merge", a.handleBranchMerge)
	m.HandleFunc("POST /{id}/undo", a.handleBranchUndo)
}

// branchesOn reports whether branches are on, and answers 404 when they are not.
func (a *Admin) branchesOn(w http.ResponseWriter, r *http.Request) bool {
	if a.deps.Branches != nil {
		return true
	}
	a.errorT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress)
	return false
}

// branchStatusBadge names the status of a branch.
func (a *Admin) branchStatusBadge(r *http.Request, b *branch.Branch) *ui.Badge {
	switch b.Status {
	case branch.StatusInReview:
		return &ui.Badge{Label: a.T(r, msgBranchInReview), Kind: "warning"}
	case branch.StatusMerged:
		if b.UndoneAt != nil {
			return &ui.Badge{Label: a.T(r, msgBranchMergedUndone), Kind: "muted"}
		}
		return &ui.Badge{Label: a.T(r, msgBranchMerged), Kind: "info"}
	case branch.StatusDiscarded:
		return &ui.Badge{Label: a.T(r, msgBranchDiscarded), Kind: "muted"}
	}
	return &ui.Badge{Label: a.T(r, msgBranchOpen), Kind: "success"}
}

// renderBranches draws the Branches list with status; the create form keeps name and shows err, when set.
func (a *Admin) renderBranches(w http.ResponseWriter, r *http.Request, status int, name, errText string) {
	closed := r.URL.Query().Get("closed") == "1"
	list, err := a.deps.Branches.List(r.Context(), closed)
	if err != nil {
		a.serverError(w, r, "The branches could not be loaded", err)
		return
	}
	t := ui.Table{
		ID: "branches", Caption: a.T(r, msgBranchTableCap), BaseURL: a.adminPath + "/branches", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{
			{Key: "name", Label: a.T(r, msgBranchColName)}, {Key: "owner", Label: a.T(r, msgBranchColOwner)},
			{Key: "changes", Label: a.T(r, msgBranchColChanges), Align: "right"},
			{Key: "conflicts", Label: a.T(r, msgBranchColConflicts), Align: "right"}, {Key: "status", Label: a.T(r, msgBranchColStatus)},
		},
		Empty: ui.Empty{Icon: "layers", Title: a.T(r, msgBranchEmptyTitle), Body: a.T(r, msgBranchEmptyBody)},
	}
	counts := a.branchConflictCounts(r.Context(), list)
	for _, b := range list {
		conflicts := ui.Cell{}
		if text, ok := counts[b.ID]; ok {
			conflicts.Text = text
			if text != "0" {
				conflicts.Link = a.adminPath + "/branches/" + b.ID.String()
			}
		}
		t.Rows = append(t.Rows, ui.Row{ID: b.ID.String(), Label: b.Name, Cells: []ui.Cell{
			{Text: b.Name, Link: a.adminPath + "/branches/" + b.ID.String()}, {Text: b.OwnerName},
			{Text: strconv.Itoa(b.Changes)}, conflicts, {Badge: a.branchStatusBadge(r, &b)},
		}})
	}
	p := branchesPage{Table: t, ShowClosed: closed, Name: name, Error: errText, NameError: errText,
		Next:    SafeNextFor(a.adminPath, r.FormValue("next")),
		Actions: []ui.Button{{Label: a.T(r, msgBranchNew), Href: a.adminPath + "/branches", Variant: "primary", Icon: "plus", Attrs: map[string]string{"data-hm-open": "new-branch"}}}}
	v := a.NewView(w, r, a.T(r, msgBranchesTitle))
	v.Data = p
	a.Render(w, r, status, "branches/list", v)
}

// handleBranches lists the branches.
func (a *Admin) handleBranches(w http.ResponseWriter, r *http.Request) {
	if a.branchesOn(w, r) {
		a.renderBranches(w, r, http.StatusOK, "", "")
	}
}

// handleBranchCreate creates a branch, switches the session to it and goes to next or the Branch page.
func (a *Admin) handleBranchCreate(w http.ResponseWriter, r *http.Request) {
	if !a.branchesOn(w, r) {
		return
	}
	u := userFrom(r.Context())
	owner, err := uuid.Parse(u.ID)
	if err != nil {
		a.forbidden(w, r)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	b, err := a.deps.Branches.Create(r.Context(), name, owner, u.Email)
	switch {
	case errors.Is(err, branch.ErrCapReached):
		a.renderBranches(w, r, http.StatusUnprocessableEntity, name, a.T(r, msgBranchCap, i18n.Arg{Name: "max", Value: strconv.Itoa(branch.MaxOpen)}))
		return
	case errors.Is(err, branch.ErrNameTaken):
		a.renderBranches(w, r, http.StatusUnprocessableEntity, name, a.T(r, msgBranchNameTaken))
		return
	case errors.Is(err, branch.ErrInvalidName):
		a.renderBranches(w, r, http.StatusUnprocessableEntity, name, a.T(r, msgBranchNameInvalid))
		return
	case err != nil:
		a.logger().Error("create branch failed", "err", err)
		a.renderBranches(w, r, http.StatusInternalServerError, name, a.T(r, msgBranchFailed))
		return
	}
	if err := a.deps.Branches.SetSessionBranch(r.Context(), sessionFrom(r.Context()).ID, &b.ID); err != nil {
		a.logger().Error("switch to the new branch failed", "err", err)
	}
	a.flashT(w, r, "success", msgBranchCreated)
	next := SafeNextFor(a.adminPath, r.PostFormValue("next"))
	if next == "" {
		next = a.adminPath + "/branches/" + b.ID.String()
	}
	Redirect(w, r, next)
}

// handleBranchSwitch moves the session to an open branch, or to the live site for "live".
func (a *Admin) handleBranchSwitch(w http.ResponseWriter, r *http.Request) {
	if !a.branchesOn(w, r) {
		return
	}
	next := SafeNextFor(a.adminPath, r.PostFormValue("next"))
	if next == "" {
		next = a.adminPath + "/branches"
	}
	sid := sessionFrom(r.Context()).ID
	want := strings.TrimSpace(r.PostFormValue("branch"))
	if want == "live" {
		if err := a.deps.Branches.SetSessionBranch(r.Context(), sid, nil); err != nil {
			a.serverError(w, r, "The branch could not be switched", err)
			return
		}
		a.clearBranchView(w, r)
		a.flashT(w, r, "success", msgBranchSwitchedLv)
		Redirect(w, r, next)
		return
	}
	id, err := uuid.Parse(want)
	if err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgBranchTitle, msgBranchUnavailable)
		return
	}
	b, err := a.deps.Branches.Get(r.Context(), id)
	if err != nil || b.Status != branch.StatusOpen {
		a.flashT(w, r, "error", msgBranchUnavailable)
		Redirect(w, r, a.adminPath+"/branches")
		return
	}
	if err := a.deps.Branches.SetSessionBranch(r.Context(), sid, &b.ID); err != nil {
		a.serverError(w, r, "The branch could not be switched", err)
		return
	}
	a.clearBranchView(w, r)
	a.flashT(w, r, "success", msgBranchSwitched, i18n.Arg{Name: "name", Value: b.Name})
	Redirect(w, r, next)
}

// branchViewCookie is the public site's branch view cookie; it mirrors the server's branchCookie, which the
// admin cannot import.
const branchViewCookie = "hm_branch"

// clearBranchView expires the branch view cookie, so the public site follows the session to its new branch or to Live.
func (a *Admin) clearBranchView(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: branchViewCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure(r), SameSite: http.SameSiteLaxMode})
}

// itemPayloadName is the part of an item payload that names its object.
type itemPayloadName struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// itemRoute is the admin address of the editor of an item's object ("" when none).
func (a *Admin) itemRoute(it changeset.BranchItem) string {
	id := strings.TrimPrefix(it.Key(), newKeyPrefix)
	switch it.Kind {
	case changeset.KindEntity:
		return a.adminPath + "/entities/" + id
	case changeset.KindTerm:
		return a.adminPath + "/settings/taxonomies/terms/" + id
	case changeset.KindMenu:
		return a.adminPath + "/theme/menus/" + id
	case changeset.KindRedirect:
		return a.adminPath + "/settings/redirects/" + id + "/edit"
	case changeset.KindMedia:
		return a.adminPath + "/media/" + id
	case changeset.KindThemeSettings:
		if object, _, err := changeset.ParseSettingTarget(it.TargetID); err == nil {
			return a.adminPath + "/theme/themes/" + object + "/settings"
		}
	case changeset.KindSiteSettings:
		if _, path, err := changeset.ParseSettingTarget(it.TargetID); err == nil {
			return a.adminPath + siteSettingRoute(path)
		}
	}
	return ""
}

// siteSettingRoute is the admin address, under the admin path, of the screen that saves the site settings key path:
// Identity, the theme strings or the colours and fonts; it mirrors siteSettingAction.
func siteSettingRoute(path string) string {
	switch {
	case siteSettingAction(path) == authz.ActionSettingsManage:
		return "/settings/general/identity"
	case strings.HasPrefix(path, "theme_extra.themeStrings."):
		return "/theme/strings"
	}
	return "/theme/colours"
}

// handleBranch shows one branch and the items saved on it.
func (a *Admin) handleBranch(w http.ResponseWriter, r *http.Request) {
	if !a.branchesOn(w, r) {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	var b *branch.Branch
	if err == nil {
		b, err = a.deps.Branches.Get(r.Context(), id)
	}
	if errors.Is(err, branch.ErrNotFound) || id == uuid.Nil {
		a.notFound(w, r, "Branch", a.adminPath+"/branches", a.T(r, msgBranchesTitle))
		return
	}
	if err != nil {
		a.serverError(w, r, "The branch could not be loaded", err)
		return
	}
	a.renderBranch(w, r, http.StatusOK, b, branchLinkForm{})
}

// renderBranch draws the Branch page of b with the items saved on it; form is the answer of the last Share preview link submit.
func (a *Admin) renderBranch(w http.ResponseWriter, r *http.Request, status int, b *branch.Branch, form branchLinkForm) {
	items, err := a.deps.Branches.Items(r.Context(), b.ID)
	if err != nil {
		a.serverError(w, r, "The branch could not be loaded", err)
		return
	}
	loc := a.siteLocation(r.Context())
	groups, conflicts, err := a.branchPage(r, b, items)
	if err != nil {
		a.serverError(w, r, "The branch conflicts could not be checked", err)
		return
	}
	v := a.NewView(w, r, b.Name)
	v.Crumbs = []Crumb{{Label: a.T(r, msgBranchesTitle), Href: a.adminPath + "/branches"}, {Label: b.Name}}
	facts := branchFacts{Branch: b, Status: a.branchStatusBadge(r, b), Groups: groups, Conflicts: conflicts, Open: b.Status == branch.StatusOpen, Empty: len(items) == 0, Chips: []string{
		a.T(r, msgBranchChipOwner, i18n.Arg{Name: "name", Value: b.OwnerName}),
		a.T(r, msgBranchChipCreated, i18n.Arg{Name: "when", Value: b.CreatedAt.In(loc).Format("2 Jan 2006 15:04")}),
		a.T(r, msgBranchChipChanges, i18n.N(b.Changes)),
	}}
	if conflicts > 0 {
		facts.Chips = append(facts.Chips, a.requestLocalizer(r).Plural(msgBranchChipConflicts, conflicts))
	}
	if b.Status == branch.StatusMerged && b.MergedAt != nil {
		when := i18n.Arg{Name: "date", Value: b.MergedAt.In(loc).Format("2 Jan 2006")}
		if b.MergedByName != "" {
			facts.Chips = append(facts.Chips, a.T(r, msgBranchChipMerged, when, i18n.Arg{Name: "name", Value: b.MergedByName}))
		} else {
			facts.Chips = append(facts.Chips, a.T(r, msgBranchChipMergedAt, when))
		}
	}
	if facts.Merge, err = a.branchActions(r, b, items, groups, conflicts); err != nil {
		a.serverError(w, r, "The branch actions could not be built", err)
		return
	}
	if a.mayShareBranch(r.Context(), b) {
		form.Action = a.adminPath + "/branches/" + b.ID.String() + "/preview-link"
		if form.Name == "" {
			form.Name = a.T(r, msgBranchShareName, i18n.Arg{Name: "name", Value: b.Name})
		}
		if form.Lifetimes == nil {
			form.Lifetimes = previewLifetimeItems(previewsite.DefaultLifetime)
		}
		facts.Link = &form
		facts.Actions = []ui.Button{{Label: a.T(r, msgBranchShareButton), Href: a.adminPath + "/branches/" + b.ID.String(), Icon: "link", Attrs: map[string]string{"data-hm-open": "branch-preview-link"}}}
	}
	v.Data = facts
	if form.Secret != nil {
		w.Header().Set("Cache-Control", "no-store")
	}
	a.Render(w, r, status, "branches/show", v)
}

// savedBy is the name of whoever saved an item, "" when unknown.
func (a *Admin) savedBy(r *http.Request, it changeset.BranchItem) string {
	return a.userLabel(r, it.SavedBy)
}

// userLabel is the name of the user id (the email when unnamed), "" when unknown.
func (a *Admin) userLabel(r *http.Request, id *uuid.UUID) string {
	if id == nil || a.deps.Users == nil {
		return ""
	}
	u, err := a.deps.Users.GetByID(r.Context(), *id)
	if err != nil {
		return ""
	}
	if u.Name != nil && *u.Name != "" {
		return *u.Name
	}
	return u.Email
}
