package server

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteaccess"
)

// Failure kinds carried to the form (render.AgeGateView.ErrorKind).
const (
	ageErrYoung = "young"
	ageErrDate  = "date"
)

// ageSubmit handles the age form. It has no store: a right answer sets the
// signed cookie and nothing else is kept, and the answer, date and country
// never reach a URL or a log line. A wrong answer shows the same page again,
// private and uncached, with the message.
func (g *siteAccessGate) ageSubmit(w http.ResponseWriter, r *http.Request, a siteaccess.AgeSettings, next http.Handler) {
	r.Body = http.MaxBytesReader(w, r.Body, siteAccessMaxForm)
	if err := r.ParseForm(); err != nil {
		writeGateText(w, r, http.StatusBadRequest, g.errText(r, idErrBadRequest)+"\n", 0)
		return
	}
	to := siteaccess.SafeNext(r.PostForm.Get("next"))
	errKind, min := g.ageAnswer(a, r.PostForm)
	if errKind == "" {
		days := time.Duration(a.Days) * 24 * time.Hour
		http.SetCookie(w, &http.Cookie{
			Name:     siteaccess.AgeCookieName,
			Value:    siteaccess.SignAge(g.ageKey, a.Epoch, g.now().Add(days)),
			Path:     "/",
			MaxAge:   int(days / time.Second),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   strings.HasPrefix(determineBaseURL(r), "https:"),
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	u, err := url.Parse(to)
	if err != nil || g.ageBypass(r.Context(), u.Path, a) {
		// A page the gate never asks on has nothing to show the message on.
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	country := r.PostForm.Get("country")
	if !siteaccess.CountryKnown(country) || a.Method != siteaccess.AgeMethodDOB {
		country = ""
	}
	req := &ageGateReq{Set: a, Next: to, Country: country, Err: errKind, ErrMin: min}
	r2 := r.Clone(withAgeGate(r.Context(), req))
	r2.Method, r2.Body, r2.ContentLength = http.MethodGet, http.NoBody, 0
	r2.Header.Del("Content-Type")
	r2.Header.Del("Content-Length")
	r2.Form, r2.PostForm = nil, nil
	r2.URL, r2.RequestURI = u, to
	next.ServeHTTP(newAgePrivateWriter(w), r2)
}

// ageAnswer checks the posted answer. It returns the failure kind ("" when the
// visitor may enter) and the minimum age that applied.
func (g *siteAccessGate) ageAnswer(a siteaccess.AgeSettings, f url.Values) (string, int) {
	if a.Method == siteaccess.AgeMethodYesNo {
		if f.Get("answer") == "yes" {
			return "", a.MinAge
		}
		return ageErrYoung, a.MinAge
	}
	now := g.now().UTC()
	dob, ok := siteaccess.ParseDOB(f.Get("dob_day"), f.Get("dob_month"), f.Get("dob_year"), now)
	if !ok {
		return ageErrDate, a.MinAge
	}
	country := f.Get("country")
	if !siteaccess.CountryKnown(country) {
		country = ""
	}
	min := a.MinFor(country)
	if siteaccess.AgeOn(dob, now) < min {
		return ageErrYoung, min
	}
	return "", min
}

// quietAgeConfirm keeps the age answer out of the request log: the line would
// say who answered and when.
func quietAgeConfirm(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == siteaccess.AgeSubmitPath {
			r = r.WithContext(middleware.WithoutRequestLog(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}
