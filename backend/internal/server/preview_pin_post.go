package server

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/previewpin"
	"hatamoto.dev/core/internal/spam"
)

const (
	previewPinSpamSlug = "preview-pin"
	maxPreviewPinBody  = 16 << 10
	maxPinEmail        = 254
	maxPinViewport     = 100000
	couldNotPostText   = "Could not post, try again"
)

// previewPinStore is the part of *previewpin.Store the public handlers use.
type previewPinStore interface {
	Create(ctx context.Context, p previewpin.NewPin, mailReady bool) (*previewpin.Pin, *previewpin.Mail, error)
	ListPage(ctx context.Context, siteID uuid.UUID, path string) ([]previewpin.Pin, error)
	Get(ctx context.Context, id uuid.UUID) (*previewpin.Pin, error)
	Site(ctx context.Context, siteID uuid.UUID) (string, bool, time.Time, error)
	MarkPending(ctx context.Context, siteID uuid.UUID, since *time.Time) error
}

func couldNotPost(w http.ResponseWriter) {
	http.Error(w, couldNotPostText, http.StatusUnprocessableEntity)
}

// handlePreviewPinPost stores one pin (POST /-/preview/pin): the one write a preview
// cookie allows.
func (s *Server) handlePreviewPinPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// As-of wins. Not refuseAsOf: it also refuses every write under a preview cookie.
	if s.viewingPast(r) {
		http.Error(w, "Comments are off while viewing the past.", http.StatusConflict)
		return
	}
	if commentCrossSite(r, s.hosting.Load()) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	siteID, _, ok := s.previewSiteGate.cookieID(r)
	if !ok || s.previewPins == nil {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPreviewPinBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(r.PostFormValue("website")) != "" {
		couldNotPost(w)
		return
	}
	in, msg := parsePreviewPin(siteID, r)
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if s.spam != nil {
		v, _ := s.spam.Check(ctx, spam.Input{
			Slug:   previewPinSpamSlug,
			Data:   map[string]interface{}{"name": in.Name, "body": in.Body},
			Timing: r.PostFormValue("hm_ts"),
			IP:     middleware.GetClientIP(r),
		})
		if v != spam.Allow {
			couldNotPost(w)
			return
		}
	}
	pin, mail, err := s.previewPins.Create(ctx, in, s.previewPinMailReady())
	switch {
	case errors.Is(err, previewpin.ErrNotFound), errors.Is(err, previewpin.ErrClosed):
		http.NotFound(w, r)
		return
	case errors.Is(err, previewpin.ErrTooMany):
		http.Error(w, "This preview has too many open comments.", http.StatusConflict)
		return
	case err != nil:
		s.logger.WarnContext(ctx, "preview pins: create", "error", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	if mail != nil {
		s.previewPinNotifyNow(pin, mail)
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{"id": pin.ID, "seq": pin.Seq})
}

// handlePreviewPins lists the open pins of one page (GET /-/preview/pins?path=) with a
// spam timing token. It never returns an email.
func (s *Server) handlePreviewPins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	siteID, _, ok := s.previewSiteGate.cookieID(r)
	if !ok || s.previewPins == nil {
		http.NotFound(w, r)
		return
	}
	path, okPath := cleanPinPath(r.URL.Query().Get("path"))
	if !okPath {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	pins, err := s.previewPins.ListPage(r.Context(), siteID, path)
	if errors.Is(err, previewpin.ErrNotFound) || errors.Is(err, previewpin.ErrClosed) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.WarnContext(r.Context(), "preview pins: list", "error", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	type pinView struct {
		ID       uuid.UUID `json:"id"`
		Seq      int       `json:"seq"`
		Selector string    `json:"selector"`
		X        float64   `json:"x"`
		Y        float64   `json:"y"`
		Name     string    `json:"name"`
		Body     string    `json:"body"`
	}
	out := make([]pinView, 0, len(pins))
	for _, p := range pins {
		out = append(out, pinView{p.ID, p.Seq, p.Selector, p.OffsetX, p.OffsetY, p.Name, p.Body})
	}
	ts := ""
	if s.spam != nil {
		ts = s.spam.IssueToken(previewPinSpamSlug)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"pins": out, "ts": ts})
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// badCommentBody reports a comment body the database would refuse: invalid
// UTF-8, or a control character other than newline, carriage return and tab.
func badCommentBody(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) >= 0
}

// cleanPinPath keeps only the path of a local page path, escaped; false for anything else.
func cleanPinPath(p string) (string, bool) {
	if p == "" || len(p) > previewpin.MaxPath || p[0] != '/' ||
		(len(p) > 1 && (p[1] == '/' || p[1] == '\\')) || strings.Contains(p, `\`) || hasControl(p) {
		return "", false
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "", false
	}
	out := u.EscapedPath()
	if out == "" || len(out) > previewpin.MaxPath {
		return "", false
	}
	return out, true
}

// parsePreviewPin validates the posted fields; msg is a short visitor message, "" when valid.
func parsePreviewPin(siteID uuid.UUID, r *http.Request) (in previewpin.NewPin, msg string) {
	path, ok := cleanPinPath(r.PostFormValue("path"))
	if !ok {
		return in, "Bad page path."
	}
	sel := r.PostFormValue("selector")
	if len(sel) > previewpin.MaxSelector || hasControl(sel) {
		return in, "Bad position."
	}
	var xy [2]float64
	for i, k := range []string{"x", "y"} {
		f, err := strconv.ParseFloat(r.PostFormValue(k), 64)
		if err != nil || f != f {
			return in, "Bad position."
		}
		xy[i] = min(max(f, 0), 1)
	}
	vw, err := strconv.Atoi(r.PostFormValue("vw"))
	if err != nil || vw < 0 || vw > maxPinViewport {
		return in, "Bad position."
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if n := utf8.RuneCountInString(name); n < 1 || n > previewpin.MaxName || hasControl(name) {
		return in, "Enter your name."
	}
	body := strings.TrimSpace(r.PostFormValue("body"))
	if n := utf8.RuneCountInString(body); n < 1 || n > previewpin.MaxBody || badCommentBody(body) {
		return in, "Write a comment of up to 2000 characters."
	}
	var email *string
	if e := strings.TrimSpace(r.PostFormValue("email")); e != "" {
		if _, err := mail.ParseAddress(e); err != nil || len(e) > maxPinEmail || hasControl(e) {
			return in, "Check the email address."
		}
		email = &e
	}
	return previewpin.NewPin{
		SiteID: siteID, PagePath: path, Selector: sel, OffsetX: xy[0], OffsetY: xy[1],
		ViewportW: vw, Name: name, Email: email, Body: body,
	}, ""
}
