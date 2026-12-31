package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

const versionRetentionPath = "/settings/versions"

var (
	msgVersionsTrashLabel    = i18n.AM("admin.versions.trash_label", "Keep trashed items for")
	msgVersionsTrashError    = i18n.AM("admin.versions.trash_error", "Enter a number of days from {min} to {max}.")
	msgVersionsTrashSaveFail = i18n.AM("admin.versions.trash_save_fail", "The Trash retention could not be saved.")
)

// Read only by the settings/versions template, so no Go carrier: the blank
// declaration keeps the catalog extractor seeing the id.
var _ = i18n.AM("admin.versions.trash_help", "Days, 1 to 365. Older items in Trash are deleted for good daily.")

// VersionRetentionService is the version history limits: how many earlier
// versions of each item the daily prune keeps, and how long published history
// is kept. The server implements it on the site config.
type VersionRetentionService interface {
	Keep(ctx context.Context) (int, error)
	SetKeep(ctx context.Context, n int) error
	// HistoryYears is the cap on published history in years; nil keeps it forever.
	HistoryYears(ctx context.Context) (*int, error)
	SetHistoryYears(ctx context.Context, years *int) error
}

// versionRetentionData is the Versions settings page: the saved (or, after a
// failed save, submitted) values.
type versionRetentionData struct {
	Summary        []ui.FieldError
	Error          string // the keep field
	Keep           string
	Min            string
	Max            string
	HistoryOptions []ui.Option
	Years          string
	YearsError     string
	YearsMin       string
	YearsMax       string
	// ShowTrash adds the Trash retention row, which needs a Trash service.
	ShowTrash  bool
	TrashDays  string
	TrashError string
	TrashMin   string
	TrashMax   string
}

func (a *Admin) mountVersionRetentionSettings(owner *httpx.Group) {
	owner.HandleFunc("GET "+versionRetentionPath, a.handleVersionRetention)
	owner.HandleFunc("POST "+versionRetentionPath, a.handleVersionRetentionSave)
}

func (a *Admin) handleVersionRetention(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.VersionRetention
	if svc == nil {
		a.unavailable(w, r, "Versions")
		return
	}
	keep, err := svc.Keep(r.Context())
	var years *int
	if err == nil {
		years, err = svc.HistoryYears(r.Context())
	}
	if err != nil {
		a.logger().Error("version retention settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The version history limits could not be loaded.")
		return
	}
	f := versionRetentionData{Keep: strconv.Itoa(keep), HistoryOptions: historyOptions(years == nil)}
	if a.deps.Trash != nil {
		days, err := a.deps.Trash.RetentionDays(r.Context())
		if err != nil {
			a.logger().Error("trash retention settings", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The version history limits could not be loaded.")
			return
		}
		f.ShowTrash, f.TrashDays = true, strconv.Itoa(days)
	}
	if years != nil {
		f.Years = strconv.Itoa(*years)
	}
	a.renderVersionRetention(w, r, http.StatusOK, f)
}

func (a *Admin) handleVersionRetentionSave(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.VersionRetention
	if svc == nil {
		a.unavailable(w, r, "Versions")
		return
	}
	ctx := r.Context()
	old, err := svc.Keep(ctx)
	var oldYears *int
	if err == nil {
		oldYears, err = svc.HistoryYears(ctx)
	}
	if err != nil {
		a.logger().Error("version retention settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The version history limits could not be loaded.")
		return
	}
	_ = r.ParseForm() // a malformed body leaves the form empty and fails validation
	raw := strings.TrimSpace(r.PostFormValue("keep"))
	rawYears := strings.TrimSpace(r.PostFormValue("years"))
	forever := r.PostFormValue("history") != "years"
	if !r.PostForm.Has("history") && oldYears != nil {
		// A form that does not carry the field (a tab left open across an upgrade) keeps the stored cap.
		forever, rawYears = false, strconv.Itoa(*oldYears)
	}
	f := versionRetentionData{Keep: raw, Years: rawYears, HistoryOptions: historyOptions(forever)}
	oldDays, days := 0, 0
	if a.deps.Trash != nil {
		if oldDays, err = a.deps.Trash.RetentionDays(ctx); err != nil {
			a.logger().Error("trash retention settings", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The version history limits could not be loaded.")
			return
		}
		f.ShowTrash, f.TrashDays = true, strings.TrimSpace(r.PostFormValue("trash_days"))
		if !r.PostForm.Has("trash_days") {
			// A form that does not carry the field keeps the stored value.
			f.TrashDays = strconv.Itoa(oldDays)
		}
		days, err = strconv.Atoi(f.TrashDays)
		if err != nil || days < siteconfig.TrashRetentionDaysMin || days > siteconfig.TrashRetentionDaysMax {
			f.TrashError = a.T(r, msgVersionsTrashError, i18n.A("min", strconv.Itoa(siteconfig.TrashRetentionDaysMin)), i18n.A("max", strconv.Itoa(siteconfig.TrashRetentionDaysMax)))
		}
	}

	n, err := strconv.Atoi(raw)
	if err != nil || n < entity.VersionKeepMin || n > entity.VersionKeepMax {
		f.Error = "Enter a number from " + strconv.Itoa(entity.VersionKeepMin) + " to " + strconv.Itoa(entity.VersionKeepMax) + "."
	}
	var years *int
	if !forever {
		y, err := strconv.Atoi(rawYears)
		if err != nil || y < siteconfig.HistoryRetentionYearsMin || y > siteconfig.HistoryRetentionYearsMax {
			f.YearsError = "Enter a number of years from " + strconv.Itoa(siteconfig.HistoryRetentionYearsMin) + " to " + strconv.Itoa(siteconfig.HistoryRetentionYearsMax) + "."
		}
		years = &y
	}
	if f.Error != "" || f.YearsError != "" || f.TrashError != "" {
		a.renderVersionRetention(w, r, http.StatusUnprocessableEntity, f)
		return
	}

	if n != old {
		if err := svc.SetKeep(ctx, n); err != nil {
			a.logger().Error("version retention save", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The version history limit could not be saved.")
			return
		}
		a.audit(r, "entity-versions.limit", "entity-versions", map[string]any{"old": old, "new": n})
	}
	if !sameYears(oldYears, years) {
		if err := svc.SetHistoryYears(ctx, years); err != nil {
			a.logger().Error("history retention save", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The published history limit could not be saved.")
			return
		}
		a.audit(r, "history.retention", "history", map[string]any{"old": yearsDetail(oldYears), "new": yearsDetail(years)})
	}
	if a.deps.Trash != nil && days != oldDays {
		if err := a.deps.Trash.SetRetentionDays(ctx, days); err != nil {
			a.serverErrorT(w, r, msgVersionsTrashSaveFail, err)
			return
		}
		a.audit(r, "trash.retention", "trash", map[string]any{"old": oldDays, "new": days})
	}
	a.SetFlash(w, r, "success", "Version history settings saved.")
	http.Redirect(w, r, a.adminPath+versionRetentionPath, http.StatusSeeOther)
}

func historyOptions(forever bool) []ui.Option {
	return []ui.Option{
		{Value: "forever", Label: "Forever", Selected: forever},
		{Value: "years", Label: "For a number of years", Selected: !forever},
	}
}

func sameYears(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// yearsDetail is a cap as the audit log records it: the years, or "forever".
func yearsDetail(y *int) any {
	if y == nil {
		return "forever"
	}
	return *y
}

func (a *Admin) renderVersionRetention(w http.ResponseWriter, r *http.Request, status int, d versionRetentionData) {
	d.Min, d.Max = strconv.Itoa(entity.VersionKeepMin), strconv.Itoa(entity.VersionKeepMax)
	d.YearsMin, d.YearsMax = strconv.Itoa(siteconfig.HistoryRetentionYearsMin), strconv.Itoa(siteconfig.HistoryRetentionYearsMax)
	if d.Error != "" {
		d.Summary = append(d.Summary, ui.FieldError{ID: "keep", Label: "Draft versions to keep per item", Message: d.Error})
	}
	if d.YearsError != "" {
		d.Summary = append(d.Summary, ui.FieldError{ID: "years", Label: "Years", Message: d.YearsError})
	}
	d.TrashMin, d.TrashMax = strconv.Itoa(siteconfig.TrashRetentionDaysMin), strconv.Itoa(siteconfig.TrashRetentionDaysMax)
	if d.TrashError != "" {
		d.Summary = append(d.Summary, ui.FieldError{ID: "trash_days", Label: a.T(r, msgVersionsTrashLabel), Message: d.TrashError})
	}
	v := a.NewView(w, r, "Versions")
	v.Section, v.Tab = "backups-recovery", "versions"
	v.Width = "compact"
	v.Data = d
	a.Render(w, r, status, "settings/versions", v)
}
