package admin

import (
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/siteaccess"
)

const ageConfirmPath = "/settings/age-confirmation"

// ageBlankRows is how many empty country rows the form adds after the stored ones.
const ageBlankRows = 3

func (a *Admin) mountAgeSettings(owner *httpx.Group) {
	owner.HandleFunc("GET "+ageConfirmPath, a.handleAgeSettings)
	owner.HandleFunc("POST "+ageConfirmPath, a.handleAgeSettingsSave)
}

// ageRow is one country override row: a country select and its minimum age.
type ageRow struct {
	N                      int
	CountryID, AgeID       string
	CountryName, AgeNm     string
	CountryLabel, AgeLabel string
	Options                []ui.Option
	Age                    string
}

type ageData struct {
	Summary []ui.FieldError
	Errs    map[string]string
	State   siteaccess.AgeSettings
	Methods []ui.Option
	Rows    []ageRow
	Exempt  string
}

func (a *Admin) handleAgeSettings(w http.ResponseWriter, r *http.Request) {
	if a.deps.Site == nil {
		a.unavailable(w, r, "Age confirmation")
		return
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.logger().Error("age confirmation settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The age confirmation settings could not be loaded.")
		return
	}
	a.renderAgeSettings(w, r, http.StatusOK, siteaccess.ParseAge(cfg.ThemeExtra), nil)
}

func (a *Admin) handleAgeSettingsSave(w http.ResponseWriter, r *http.Request) {
	if a.deps.Site == nil {
		a.unavailable(w, r, "Age confirmation")
		return
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.logger().Error("age confirmation settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The age confirmation settings could not be loaded.")
		return
	}
	old := siteaccess.ParseAge(cfg.ThemeExtra)
	_ = r.ParseForm() // a malformed body leaves the form empty and fails validation below
	next := ageFromForm(old, r)
	if verrs := next.Validate(); len(verrs) > 0 {
		errs := make([]ui.FieldError, 0, len(verrs))
		for _, fe := range verrs {
			errs = append(errs, ui.FieldError{ID: ageFieldID(fe.Field), Label: ageFieldLabel(fe.Field), Message: fe.Message})
		}
		a.renderAgeSettings(w, r, http.StatusUnprocessableEntity, next, errs)
		return
	}
	next.Epoch = siteaccess.NextAgeEpoch(old, next)
	raw, err := siteaccess.AgeRaw(next)
	if err == nil {
		err = a.deps.Site.PatchThemeExtra(r.Context(), siteaccess.AgeKey, raw)
	}
	if err != nil {
		a.logger().Error("age confirmation settings save", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The age confirmation settings could not be saved.")
		return
	}
	a.audit(r, "age_confirm.settings", "age_confirm", map[string]any{
		"enabled": next.On, "method": next.Method, "min_age": next.MinAge,
		"countries": len(next.Countries), "days": next.Days, "exempt": len(next.Exempt),
	})
	a.invalidate(r.Context())
	a.SetFlash(w, r, "success", "Age confirmation saved.")
	http.Redirect(w, r, a.adminPath+ageConfirmPath, http.StatusSeeOther)
}

// ageFromForm applies the posted fields over old. The epoch is not read from
// the form: the caller derives it.
func ageFromForm(old siteaccess.AgeSettings, r *http.Request) siteaccess.AgeSettings {
	f := r.PostForm
	s := old
	s.On = f.Get("on") == "true"
	s.Method = f.Get("method")
	s.MinAge = ageInt(f.Get("min_age"))
	s.Days = ageInt(f.Get("days"))
	s.Heading = strings.TrimSpace(f.Get("heading"))
	s.Message = strings.TrimSpace(f.Get("message"))
	s.LeaveURL = strings.TrimSpace(f.Get("leave_url"))
	s.Countries = nil
	for n := 0; f.Has("country."+strconv.Itoa(n)) || f.Has("age."+strconv.Itoa(n)); n++ {
		code := strings.ToUpper(strings.TrimSpace(f.Get("country." + strconv.Itoa(n))))
		if code == "" {
			continue
		}
		s.Countries = append(s.Countries, siteaccess.CountryAge{Code: code, Age: ageInt(f.Get("age." + strconv.Itoa(n)))})
	}
	s.Exempt = nil
	for line := range strings.SplitSeq(f.Get("exempt"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			s.Exempt = append(s.Exempt, line)
		}
	}
	return s
}

// ageInt reads a whole number; anything else is 0, which validation refuses.
func ageInt(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return n
}

// ageFieldID is the id of the control that carries a validation field.
func ageFieldID(field string) string { return "age-" + field }

func ageFieldLabel(field string) string {
	switch field {
	case "method":
		return "Ask for"
	case "min_age":
		return "Minimum age"
	case "countries":
		return "Minimum age by country"
	case "days":
		return "Remember for (days)"
	case "leave_url":
		return "Leave link"
	case "exempt":
		return "Pages that do not ask"
	case "heading":
		return "Heading"
	case "message":
		return "Message"
	}
	return field
}

func (a *Admin) renderAgeSettings(w http.ResponseWriter, r *http.Request, status int, set siteaccess.AgeSettings, errs []ui.FieldError) {
	d := ageData{Summary: errs, Errs: map[string]string{}, State: set, Exempt: strings.Join(set.Exempt, "\n")}
	for _, e := range errs {
		d.Errs[e.ID] = e.Message
	}
	d.Methods = []ui.Option{
		{Value: siteaccess.AgeMethodDOB, Label: "Date of birth", Selected: set.Method != siteaccess.AgeMethodYesNo},
		{Value: siteaccess.AgeMethodYesNo, Label: "Yes or no", Selected: set.Method == siteaccess.AgeMethodYesNo},
	}
	rows := append([]siteaccess.CountryAge(nil), set.Countries...)
	for range ageBlankRows {
		rows = append(rows, siteaccess.CountryAge{})
	}
	countries := siteaccess.Countries("en")
	for n, c := range rows {
		row := ageRow{
			N: n, CountryID: "age-country-" + strconv.Itoa(n), AgeID: "age-minimum-" + strconv.Itoa(n),
			CountryLabel: "Country " + strconv.Itoa(n+1), AgeLabel: "Minimum age for country " + strconv.Itoa(n+1),
			CountryName: "country." + strconv.Itoa(n), AgeNm: "age." + strconv.Itoa(n),
			Options: make([]ui.Option, 0, len(countries)+1),
		}
		row.Options = append(row.Options, ui.Option{Value: "", Label: "No country", Selected: c.Code == ""})
		for _, k := range countries {
			row.Options = append(row.Options, ui.Option{Value: k.Code, Label: k.Name, Selected: k.Code == c.Code})
		}
		if c.Code != "" {
			row.Age = strconv.Itoa(c.Age)
		}
		d.Rows = append(d.Rows, row)
	}
	view := a.NewView(w, r, "Age confirmation")
	view.Section, view.Tab = "privacy-tracking", "age-confirm"
	view.Width = "narrow"
	view.Data = d
	a.Render(w, r, status, "settings/age-confirm", view)
}
