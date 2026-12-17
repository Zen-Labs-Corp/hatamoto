package admin

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/siteconfig"
)

// The wizard's kit flow, reached from the Content step's "Start from a kit" card. It keeps the
// wizard's step numbers: the list and the review both sit on the Content step. Setup stays open
// until the kit is applied, so a refused or failed apply leaves the wizard where it was.

// The apply and its progress page sit on run, not behind setupOpen: they answer after setup is
// complete too (by redirecting to Done), so a reload at the end never meets a 404.
func (a *Admin) mountSetupKit(owner, run *httpx.Group) {
	owner.HandleFunc("GET /setup/kit", a.handleSetupKitList)
	owner.HandleFunc("POST /setup/kit", a.handleSetupKitPick)
	owner.HandleFunc("GET /setup/kit/{name}", a.handleSetupKitReview)
	run.HandleFunc("POST /setup/kit/{name}", a.handleSetupKitApply)
	run.HandleFunc("GET /setup/kit/{name}/progress", a.handleSetupKitProgress)
}

// setupKitScreen is the review shown inside the wizard; Cancel goes back to the Content step.
func (a *Admin) setupKitScreen(name string) kitScreen {
	return kitScreen{Template: "setup/kit-review", Action: a.adminPath + "/setup/kit/" + name, Cancel: a.adminPath + "/setup/content", Steps: steps(5)}
}

type setupKitData struct {
	Steps  []ui.Step
	Items  []ui.RadioCardItem
	Failed string
	Back   string
}

func (a *Admin) renderSetupKits(w http.ResponseWriter, r *http.Request, status int, failed string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	d := setupKitData{Steps: steps(5), Failed: failed, Back: a.adminPath + "/setup/content"}
	if a.deps.Kits != nil {
		if _, available, err := a.deps.Kits.List(ctx); err == nil {
			for i, e := range available {
				d.Items = append(d.Items, ui.RadioCardItem{Value: e.Name, Title: strings.TrimSpace(e.Title + " " + e.Version), Description: e.Description, Checked: i == 0, Tag: &ui.Badge{Label: "signed: " + e.Tier, Plain: true}})
			}
		}
	}
	v := a.NewView(w, r, "Choose a kit")
	v.Wide = true
	v.Data = d
	a.Render(w, r, status, "setup/kit", v)
}

func (a *Admin) handleSetupKitList(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionKitApply) {
		return
	}
	if a.deps.Kits == nil {
		a.unavailable(w, r, "Kits")
		return
	}
	a.renderSetupKits(w, r, http.StatusOK, "")
}

// handleSetupKitPick sends the chosen kit to its review.
func (a *Admin) handleSetupKitPick(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionKitApply) {
		return
	}
	name := r.PostFormValue("kit")
	if name == "" || strings.ContainsAny(name, "/?#") {
		a.renderSetupKits(w, r, http.StatusUnprocessableEntity, "Choose a kit.")
		return
	}
	http.Redirect(w, r, a.adminPath+"/setup/kit/"+name, http.StatusSeeOther)
}

func (a *Admin) handleSetupKitReview(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionKitApply) {
		return
	}
	svc, ok := a.kitService(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	scr := a.setupKitScreen(name)
	pl, ok := a.kitPlan(w, r, svc, name, a.adminPath+"/setup/kit")
	if !ok {
		return
	}
	status := http.StatusOK
	if len(pl.Refusals) > 0 {
		status = http.StatusUnprocessableEntity
	}
	a.renderKitReview(w, r, status, scr, pl, defaultKitTicks(pl), "")
}

func (a *Admin) setupKitProgressURL(name string) string {
	return a.adminPath + "/setup/kit/" + name + "/progress"
}

func (a *Admin) redirectSetupDone(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, a.adminPath+"/setup/done", http.StatusSeeOther)
}

// handleSetupKitApply starts the kit apply in the background and answers at once; the progress
// page follows it. The apply finishes setup when it succeeds (see startKitJob). Once setup is
// complete, or a job already runs or finished, it starts nothing.
func (a *Admin) handleSetupKitApply(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionKitApply) {
		return
	}
	name := r.PathValue("name")
	if a.setupCompleted(r) {
		a.redirectSetupDone(w, r)
		return
	}
	if j, ok := a.kitJobs.active(); ok {
		http.Redirect(w, r, a.setupKitProgressURL(j.Name), http.StatusSeeOther)
		return
	}
	p, ok := a.prepareKitApply(w, r, name, a.setupKitScreen(name))
	if !ok {
		return
	}
	j, _ := a.startKitJob(r, p)
	http.Redirect(w, r, a.setupKitProgressURL(j.Name), http.StatusSeeOther)
}

type kitProgressRow struct {
	Label string
	Badge ui.Badge
}

type kitProgressHidden struct{ Name, Value string }

type setupKitProgressData struct {
	Steps    []ui.Step
	Title    string
	Rows     []kitProgressRow
	Progress ui.Progress
	PollURL  string
	// Set when the apply failed: the message, the Try again form and the way back.
	Failure string
	Action  string
	Back    string
	Hidden  []kitProgressHidden
}

// handleSetupKitProgress shows the background apply: the rows while it runs, the failure with
// Try again when it failed, and on success the summary on the Done step.
func (a *Admin) handleSetupKitProgress(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionKitApply) {
		return
	}
	name := r.PathValue("name")
	j, ok := a.kitJobs.current(name)
	if !ok {
		if a.setupCompleted(r) {
			a.redirectSetupDone(w, r)
			return
		}
		http.Redirect(w, r, a.adminPath+"/setup/kit/"+name, http.StatusSeeOther)
		return
	}
	self := a.setupKitProgressURL(name)
	// A poll that finds the job in another state moves the whole page on.
	if poll := r.URL.Query().Get("poll"); poll != "" && IsHTMX(r) && poll != string(j.State) {
		Redirect(w, r, self)
		return
	}
	if j.State == kitJobDone {
		a.SetFlash(w, r, "success", j.Summary)
		Redirect(w, r, a.adminPath+"/setup/done")
		return
	}
	d := setupKitProgressData{Steps: steps(5), Title: j.Title, PollURL: self + "?poll=" + string(j.State), Failure: j.Failure}
	finished := 0
	for _, row := range j.Rows {
		b := ui.Badge{Label: row.State, Kind: "neutral", Plain: true}
		switch row.State {
		case kitRowRunning:
			b.Kind, b.Plain = "info", false
		case kitRowDone:
			b.Kind, b.Plain = "success", false
			finished++
		case kitRowFailed:
			b.Kind, b.Plain = "danger", false
		}
		d.Rows = append(d.Rows, kitProgressRow{Label: row.Label, Badge: b})
	}
	d.Progress = ui.Progress{Label: "Kit progress", Value: fmt.Sprintf("%d of %d steps", finished, len(j.Rows)), Kind: "info", Pct: float64(finished) / float64(len(j.Rows)) * 100}
	if j.State == kitJobFailed {
		d.Progress.Kind = "danger"
		d.Action, d.Back = a.adminPath+"/setup/kit/"+name, a.adminPath+"/setup/kit/"+name
		for _, k := range slices.Sorted(maps.Keys(j.Form)) {
			for _, val := range j.Form[k] {
				d.Hidden = append(d.Hidden, kitProgressHidden{k, val})
			}
		}
	}
	v := a.NewView(w, r, "Applying "+j.Title)
	v.Wide = true
	if j.State == kitJobRunning {
		v.Refresh = pollSeconds
	}
	v.Data = d
	a.Render(w, r, http.StatusOK, "setup/kit-progress", v)
}

// defaultNotifyEmail makes the review screen's promise true: kit forms carry no
// recipient, so their notifications go to the site notification address, which
// a fresh install has not set. When it is empty it becomes the signed-in
// owner's address (the starter content does the same). Best effort: a failure
// leaves the setting empty and is logged.
func (a *Admin) defaultNotifyEmail(r *http.Request) {
	u := userFrom(r.Context())
	if u == nil || u.Email == "" {
		return
	}
	cfg, err := a.deps.Site.Get(r.Context())
	if err != nil || cfg == nil || strings.TrimSpace(cfg.NotificationEmail) != "" {
		return
	}
	email := u.Email
	if _, err := a.deps.Site.Update(r.Context(), siteconfig.UpdateInput{NotificationEmail: &email}); err != nil {
		a.logger().Warn("setup: default notification address failed", "err", err)
		return
	}
	a.invalidate(r.Context())
}
