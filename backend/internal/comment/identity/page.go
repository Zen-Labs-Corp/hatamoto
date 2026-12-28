package identity

import (
	"html/template"
	"io"

	"hatamoto.dev/core/internal/i18n"
)

// PageState selects what RenderPage shows.
type PageState int

const (
	// PageConfirm shows the Confirm button.
	PageConfirm PageState = iota
	// PageInvalid shows the expired or used link message.
	PageInvalid
	// PageSignInForm asks for an email address (POST Action with hm_ct and email).
	PageSignInForm
	// PageSignInSent says a link was sent if the address can be used; one text for every outcome.
	PageSignInSent
	// PageSignedIn says this browser is signed in and offers sign-out (POST Action with hm_ct).
	PageSignedIn
	// PageSignedOut says this browser is signed out.
	PageSignedOut
	// PageSignInLink shows the Sign in button of a mailed link (POST Action).
	PageSignInLink
	// PageSignInInvalid shows the expired or used sign-in link message.
	PageSignInInvalid
)

// PageData is the input of RenderPage.
type PageData struct {
	SiteName    string
	EntityTitle string
	Action      string // path only: "/-/comments/confirm/<token>", "/-/comments/signin", ...
	State       PageState
	Token       string         // single-use form token (hm_ct) of the sign-in and sign-out forms
	Error       string         // PageSignInForm: why the address was refused; plain text
	Text        i18n.Localizer // owner texts for the page; zero: English
}

// pageText holds the resolved texts of one page.
type pageText struct {
	Title, ConfirmHeading, Confirming, Confirm, ExpiredTitle, ExpiredText string
	SignInHeading, SignInIntro, EmailLabel, SendLink, SentTitle, SentText string
	SignedInTitle, SignedInText, SignOut, SignedOutTitle, SignedOutText   string
	LinkHeading, SignIn, SignInExpiredText                                string
}

// pageView is what pageTmpl executes.
type pageView struct {
	PageData
	Lang string // "en" unless Text has owner texts, then its locale
	Dir  string // "rtl" when Lang is written right to left, else ""
	T    pageText
}

// pageTmpl is a standalone, unthemed page: no script and no external asset.
// The small inline style is allowed by the render CSP (style-src 'unsafe-inline').
var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="{{.Lang}}"{{with .Dir}} dir="{{.}}"{{end}}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
<title>{{.T.Title}}</title>
<style>body{font:1rem/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem}button{font:inherit;padding:.5rem 1.25rem}</style>
</head>
<body>
<main>
{{if eq .State 0}}<h1>{{.T.ConfirmHeading}}</h1>
<p>{{with .T.Confirming}}{{.}}{{else}}You are confirming your comment on "{{.EntityTitle}}".{{end}}</p>
<form method="post" action="{{.Action}}"><button type="submit">{{.T.Confirm}}</button></form>
{{else if eq .State 1}}<h1>{{.T.ExpiredTitle}}</h1>
<p>{{.T.ExpiredText}}</p>
{{else if eq .State 2}}<h1>{{.T.SignInHeading}}</h1>
{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}
<p>{{.T.SignInIntro}}</p>
<form method="post" action="{{.Action}}"><input type="hidden" name="hm_ct" value="{{.Token}}"><p><label>{{.T.EmailLabel}} <input type="email" name="email" autocomplete="email" required></label></p><button type="submit">{{.T.SendLink}}</button></form>
{{else if eq .State 3}}<h1>{{.T.SentTitle}}</h1>
<p>{{.T.SentText}}</p>
{{else if eq .State 4}}<h1>{{.T.SignedInTitle}}</h1>
<p>{{.T.SignedInText}}</p>
<form method="post" action="{{.Action}}"><input type="hidden" name="hm_ct" value="{{.Token}}"><button type="submit">{{.T.SignOut}}</button></form>
{{else if eq .State 5}}<h1>{{.T.SignedOutTitle}}</h1>
<p>{{.T.SignedOutText}}</p>
{{else if eq .State 6}}<h1>{{.T.LinkHeading}}</h1>
<form method="post" action="{{.Action}}"><button type="submit">{{.T.SignIn}}</button></form>
{{else}}<h1>{{.T.ExpiredTitle}}</h1>
<p>{{.T.SignInExpiredText}}</p>
{{end}}</main>
</body>
</html>
`))

// RenderPage writes the confirm, invalid-link or sign-in page for d.State.
func RenderPage(w io.Writer, d PageData) error {
	l := d.Text.OrEnglish()
	site := i18n.A("site", d.SiteName)
	v := pageView{PageData: d, Lang: "en", T: pageText{
		ConfirmHeading:    l.T(idPageConfirmHeading, site),
		Confirm:           l.T(idPageConfirm),
		ExpiredTitle:      l.T(idPageExpiredTitle),
		ExpiredText:       l.T(idPageExpiredText),
		SignInHeading:     l.T(idPageSignInHeading, site),
		SignInIntro:       l.T(idPageSignInIntro),
		EmailLabel:        l.T(idPageEmailLabel),
		SendLink:          l.T(idPageSendLink),
		SentTitle:         l.T(idPageSentTitle),
		SentText:          l.T(idPageSentText),
		SignedInTitle:     l.T(idPageSignedInTitle),
		SignedInText:      l.T(idPageSignedInText),
		SignOut:           l.T(idPageSignOut),
		SignedOutTitle:    l.T(idPageSignedOutTitle),
		SignedOutText:     l.T(idPageSignedOutText),
		LinkHeading:       l.T(idPageLinkHeading, site),
		SignIn:            l.T(idPageSignIn),
		SignInExpiredText: l.T(idPageSignInExpiredTxt),
	}}
	if d.Text.Localized() {
		v.Lang = d.Text.Locale()
		if i18n.IsRTL(v.Lang) {
			v.Dir = "rtl"
		}
	}
	switch d.State {
	case PageConfirm:
		v.T.Title = l.T(idPageConfirmTitle)
	case PageInvalid, PageSignInInvalid:
		v.T.Title = l.T(idPageExpiredTitle)
	case PageSignInLink:
		v.T.Title = l.T(idPageSignIn)
	default:
		v.T.Title = l.T(idPageSignInTitle)
	}
	// The English sentence has literal quotes, kept in the template: data
	// would print them escaped. Only an owner or pack text is a field.
	if s, ok := l.Text(idPageConfirming); ok {
		v.T.Confirming = i18n.Format(s, i18n.A("title", d.EntityTitle))
	}
	return pageTmpl.Execute(w, v)
}
