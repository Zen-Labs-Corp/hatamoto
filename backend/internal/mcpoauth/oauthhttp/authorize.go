package oauthhttp

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/mcpoauth"
)

const maxAuthorizeField = 1024

// authorizePage is the neutral page of the authorization endpoint. It never shows a value
// of the request (the client name is chosen by the app and belongs on the consent screen).
var authorizePage = template.Must(template.New("authorize").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>Sign in</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem}</style></head>
<body>{{if .OK}}<h1>Continue to sign in</h1>
<p>An app asked to connect to this site. Sign in to see what it asks for and decide. Nothing is shared until you allow it.</p>
<p><a href="{{.Href}}">Continue to sign in</a></p>
{{else}}<h1>{{.Heading}}</h1>
<p>{{.Message}}</p>
{{end}}</body></html>
`))

type authorizeView struct {
	OK               bool
	Href             string
	Heading, Message string
}

// handleAuthorize validates an authorization request, stores it and offers the sign-in
// link. Nothing before consent redirects (ADR 0020 section 4, RFC 9700 4.11.2): every
// failure is the same neutral page, and no request value is echoed or logged.
func (h *Handler) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	if h.d.Authorize == nil || h.d.SignInURL == nil {
		h.notFound(w, r)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		h.authorizeBad(w)
		return
	}
	for _, v := range q {
		if len(v) > 1 {
			h.authorizeBad(w)
			return
		}
	}
	cid, err := uuid.Parse(q.Get("client_id"))
	if err != nil {
		h.authorizeBad(w)
		return
	}
	c, err := h.d.Authorize.GetClient(r.Context(), cid)
	if errors.Is(err, mcpoauth.ErrNotFound) {
		h.authorizeBad(w)
		return
	}
	if err != nil {
		h.authorizeFail(w, err)
		return
	}
	redirect := q.Get("redirect_uri")
	challenge, state, scope, resource := q.Get("code_challenge"), q.Get("state"), q.Get("scope"), q.Get("resource")
	switch {
	case redirect == "" || !mcpoauth.MatchRedirect(c.RedirectURIs, redirect),
		q.Get("response_type") != "code",
		q.Get("code_challenge_method") != "S256",
		!isChallenge(challenge),
		resource != mcpoauth.Resource(h.origin()),
		len(state) < 1 || len(state) > maxAuthorizeField,
		len(scope) > maxAuthorizeField,
		!storableText(state) || !storableText(scope):
		h.authorizeBad(w)
		return
	}
	id, err := h.d.Authorize.CreatePending(r.Context(), mcpoauth.PendingInput{
		ClientID: c.ID, RedirectURI: redirect, State: state,
		CodeChallenge: challenge, Resource: resource, Scope: scope,
	})
	if errors.Is(err, mcpoauth.ErrNotFound) || errors.Is(err, mcpoauth.ErrInvalidInput) {
		h.authorizeBad(w)
		return
	}
	if err != nil {
		h.authorizeFail(w, err)
		return
	}
	h.authorizeRender(w, http.StatusOK, authorizeView{OK: true, Href: h.d.SignInURL(id)})
}

// storableText reports whether s can be stored in a text column: valid UTF-8 without NUL.
func storableText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// isChallenge reports whether s is an S256 code challenge: 43 base64url characters.
func isChallenge(s string) bool {
	if len(s) != 43 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (h *Handler) authorizeBad(w http.ResponseWriter) {
	h.authorizeRender(w, http.StatusBadRequest, authorizeView{
		Heading: "This sign-in link is not valid",
		Message: "Go back to the app and start connecting again.",
	})
}

func (h *Handler) authorizeFail(w http.ResponseWriter, err error) {
	if h.d.Logger != nil {
		h.d.Logger.Error("mcp oauth authorize failed", "err", err)
	}
	h.authorizeRender(w, http.StatusInternalServerError, authorizeView{
		Heading: "Something went wrong",
		Message: "Try again in a moment.",
	})
}

func (h *Handler) authorizeRender(w http.ResponseWriter, status int, v authorizeView) {
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	hd.Set("X-Frame-Options", "DENY")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = authorizePage.Execute(w, v)
}
