package identity

import (
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

// oldPageTmpl is the template as it was before the texts became catalog IDs.
var oldPageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
<title>{{if eq .State 0}}Confirm your comment{{else if eq .State 1}}Link expired{{else if eq .State 6}}Sign in{{else if eq .State 7}}Link expired{{else}}Sign in to comment{{end}}</title>
<style>body{font:1rem/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem}button{font:inherit;padding:.5rem 1.25rem}</style>
</head>
<body>
<main>
{{if eq .State 0}}<h1>Confirm your comment on {{.SiteName}}</h1>
<p>You are confirming your comment on "{{.EntityTitle}}".</p>
<form method="post" action="{{.Action}}"><button type="submit">Confirm</button></form>
{{else if eq .State 1}}<h1>Link expired</h1>
<p>This link has expired or was already used. If you still want to comment, post it again and we will send a new link.</p>
{{else if eq .State 2}}<h1>Sign in to comment on {{.SiteName}}</h1>
{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}
<p>Enter your email address and we will send you a sign-in link.</p>
<form method="post" action="{{.Action}}"><input type="hidden" name="hm_ct" value="{{.Token}}"><p><label>Email address <input type="email" name="email" autocomplete="email" required></label></p><button type="submit">Send sign-in link</button></form>
{{else if eq .State 3}}<h1>Check your email</h1>
<p>If this address can be used, we sent a sign-in link to it. The link works once and expires in 24 hours.</p>
{{else if eq .State 4}}<h1>You are signed in</h1>
<p>You are signed in on this browser.</p>
<form method="post" action="{{.Action}}"><input type="hidden" name="hm_ct" value="{{.Token}}"><button type="submit">Sign out</button></form>
{{else if eq .State 5}}<h1>You are signed out</h1>
<p>You are signed out on this browser.</p>
{{else if eq .State 6}}<h1>Sign in to {{.SiteName}}</h1>
<form method="post" action="{{.Action}}"><button type="submit">Sign in</button></form>
{{else}}<h1>Link expired</h1>
<p>This link has expired or was already used. Request a new sign-in link to comment.</p>
{{end}}</main>
</body>
</html>
`))

func TestRenderPageEnglishBytes(t *testing.T) {
	t.Parallel()
	other := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {"core.comment_page.confirm": "[nl] ok"}}).For("es-MX")
	for state := PageConfirm; state <= PageSignInInvalid; state++ {
		d := PageData{SiteName: "A & B's \"x\" +1", EntityTitle: "T \"q\" + <b>", Action: "/-/a?b=1", State: state, Token: "tok"}
		if state == PageSignInForm {
			d.Error = "Bad & <x>"
		}
		var want strings.Builder
		if err := oldPageTmpl.Execute(&want, d); err != nil {
			t.Fatal(err)
		}
		if got := render(t, d); got != want.String() {
			t.Errorf("state %d zero Text:\n%s\nwant:\n%s", state, got, want.String())
		}
		d.Text = other
		if got := render(t, d); got != want.String() {
			t.Errorf("state %d es-MX without overrides differs", state)
		}
	}
}

func TestRenderPageLocalized(t *testing.T) {
	t.Parallel()
	nl := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.comment_page.confirm_heading": "[nl] Confirm on {site}",
		"core.comment_page.confirming":      "[nl] about {title}",
		"core.comment_page.sign_out":        "[nl] Out",
	}}).For("nl")
	d := PageData{SiteName: "A & B", EntityTitle: `T "q"`, Action: "/x", Text: nl}
	out := render(t, d)
	for _, want := range []string{`<html lang="nl">`, "<h1>[nl] Confirm on A &amp; B</h1>", "[nl] about T &#34;q&#34;"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	d.State = PageSignedIn
	if out := render(t, d); !strings.Contains(out, ">[nl] Out</button>") {
		t.Errorf("sign-out not localized: %s", out)
	}
}

func TestConfirmingLiteralMatchesCatalog(t *testing.T) {
	t.Parallel()
	if got, want := i18n.English().T(idPageConfirming, i18n.A("title", "X")), `You are confirming your comment on "X".`; got != want {
		t.Errorf("catalog %q, template literal %q", got, want)
	}
}
