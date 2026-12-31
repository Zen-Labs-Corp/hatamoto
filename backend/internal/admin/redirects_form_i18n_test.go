package admin

import (
	"errors"
	"net/url"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/redirect"
)

func TestRedirectFormFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, ff := pseudoRedirectsRig(t)
	rd := ff.add("/a", "/x", 301)
	rd.IsActive = false
	ff.add("/taken", "/y", 301)
	edit := redirectsBase + "/" + rd.ID.String() + "/edit"

	// the New redirect and Edit redirect pages
	for _, tc := range []struct{ name, path, title string }{{"new", redirectsBase + "/new", "New redirect"}, {"edit", edit, "Edit redirect"}} {
		body := g.do("GET", tc.path, "owner-token", nil, nil).Body.String()
		wantAt(t, body, "<title>", tc.title, " · Hatamoto")
		wantAt(t, body, `<h1>`, tc.title, `</h1>`)
		wantAt(t, body, `for="source">`, "From", ` <span class="hm-field__req"><span class="hm-visually-hidden">(</span>`+P("Required")+`<span`)
		wantAt(t, body, `for="target">`, "To", ` <span class="hm-field__req">`)
		wantAt(t, body, `for="code">`, "Type", `</label>`)
		wantAt(t, body, `id="source-help">`, "The address visitors ask for. Use * for one segment or a trailing ** for the rest, for example /blog/**. Exact rules win over wildcard rules.", `</p>`)
		wantAt(t, body, `<option value="302">`, "302: moved temporarily", `</option>`)
		wantAt(t, body, `<option value="308">`, "308: permanent, keeps the request method", `</option>`)
		wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="/admin/settings/redirects"><span>`, "Cancel", `</span></a><button type="submit" class="hm-btn hm-btn--primary"><span>`+P("Save redirect")+`</span>`)
		if tc.name == "edit" {
			wantAt(t, body, `type="checkbox" role="switch" id="active" name="active" value="1"><span>`, "Redirect is on", `</span>`)
		}
	}

	// every refusal, in the summary and under its field
	for _, tc := range []struct {
		name   string
		form   url.Values
		store  error
		field  string
		label  string
		msg    string
		status int
	}{
		{"empty source", url.Values{"source": {""}, "target": {"/x"}, "code": {"301"}}, nil, "source", "From", msgRedirErrSourceEmpty, 422},
		{"bad source", url.Values{"source": {"a"}, "target": {"/x"}, "code": {"301"}}, nil, "source", "From", msgRedirErrSourceShape, 422},
		{"empty target", url.Values{"source": {"/n"}, "target": {""}, "code": {"301"}}, nil, "target", "To", msgRedirErrTargetEmpty, 422},
		{"bad target", url.Values{"source": {"/n"}, "target": {"//evil.example"}, "code": {"301"}}, nil, "target", "To", msgRedirErrTargetShape, 422},
		{"self target", url.Values{"source": {"/n"}, "target": {"/n"}, "code": {"301"}}, nil, "target", "To", msgRedirErrSelf, 422},
		{"bad code", url.Values{"source": {"/n"}, "target": {"/x"}, "code": {"200"}}, nil, "code", "Type", msgRedirErrCode, 422},
		{"invalid pattern", url.Values{"source": {"/a/b*c"}, "target": {"/x"}, "code": {"301"}}, redirect.ErrInvalidPattern, "source", "From", msgRedirErrPattern, 422},
		{"unsafe pattern", url.Values{"source": {"/**"}, "target": {"/x"}, "code": {"301"}}, redirect.ErrUnsafePattern, "source", "From", msgRedirErrUnsafe, 422},
		{"external target", url.Values{"source": {"/n"}, "target": {"/x"}, "code": {"301"}}, redirect.ErrExternalTarget, "target", "To", msgRedirErrExternal, 422},
		{"duplicate source", url.Values{"source": {"/taken"}, "target": {"/z"}, "code": {"301"}}, nil, "source", "From", msgRedirSourceExists, 422},
	} {
		ff.create = tc.store
		rec := g.do("POST", redirectsBase, "owner-token", tc.form, nil)
		ff.create = nil
		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.name, rec.Code, tc.status)
			continue
		}
		body, want := rec.Body.String(), pl.T(tc.msg)
		wantEsc(t, body, `<a href="#`+tc.field+`">`+P(tc.label)+`: `, want, `</a>`)
		wantEsc(t, body, `<p class="hm-field__error" id="`+tc.field+`-error">`, want, `</p>`)
	}

	// saving shows the same messages, and each success has its flash
	body := g.do("POST", edit, "owner-token", url.Values{"source": {"/a"}, "target": {""}, "code": {"301"}}, nil).Body.String()
	wantEsc(t, body, `<a href="#target">`+P("To")+`: `, pl.T(msgRedirErrTargetEmpty), `</a>`)
	rec := g.do("POST", redirectsBase, "owner-token", url.Values{"source": {"/fresh"}, "target": {"/z"}, "code": {"301"}}, nil)
	if got, want := flashOfRedirect(t, g.a, rec), pl.T(msgRedirCreated); got != want {
		t.Errorf("create flash = %q, want %q", got, want)
	}
	rec = g.do("POST", edit, "owner-token", url.Values{"source": {"/a"}, "target": {"/x2"}, "code": {"301"}, "active": {"1"}}, nil)
	if got, want := flashOfRedirect(t, g.a, rec), pl.T(msgRedirSaved); got != want {
		t.Errorf("save flash = %q, want %q", got, want)
	}

	// a store failure that is not the editor's to fix
	ff.create = errors.New("boom")
	rec = g.do("POST", redirectsBase, "owner-token", url.Values{"source": {"/n"}, "target": {"/x"}, "code": {"301"}}, nil)
	ff.create = nil
	if rec.Code != 500 {
		t.Errorf("create failure: status %d, want 500", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The redirect could not be created.")
	ff.update = errors.New("boom")
	rec = g.do("POST", edit, "owner-token", url.Values{"source": {"/a"}, "target": {"/x"}, "code": {"301"}}, nil)
	ff.update = nil
	if rec.Code != 500 {
		t.Errorf("save failure: status %d, want 500", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The redirect could not be saved.")
}

func TestRedirectErrFollowsLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	for _, tc := range []struct {
		err   error
		field string
		id    string
		en    string
	}{
		{redirect.ErrInvalidPattern, "source", msgRedirErrPattern, "Wildcards must be whole segments: * for one segment, ** as the last segment to match the rest. Example: /blog/*/old"},
		{redirect.ErrUnsafePattern, "source", msgRedirErrUnsafe, "This wildcard rule is unsafe: start with a fixed segment (not * or **) and do not send visitors to an address the rule matches itself"},
		{redirect.ErrExternalTarget, "target", msgRedirErrExternal, "The public demo only redirects to a path on this site, such as /new-page."},
		{redirect.ErrDuplicateSourcePath, "source", msgRedirSourceExists, "A redirect from this address already exists"},
		{redirect.ErrInvalidStatusCode, "code", msgRedirErrCode, "Choose a redirect type"},
	} {
		if field, msg, ok := redirectErr(adminEnglish(), tc.err); !ok || field != tc.field || msg != tc.en {
			t.Errorf("English %v = %q, %q, %v; want %q, %q", tc.err, field, msg, ok, tc.field, tc.en)
		}
		if field, msg, ok := redirectErr(pl, tc.err); !ok || field != tc.field || msg != pl.T(tc.id) || msg == tc.en {
			t.Errorf("pseudo %v = %q, %q, %v; want %q, %q", tc.err, field, msg, ok, tc.field, pl.T(tc.id))
		}
	}
	if _, _, ok := redirectErr(pl, errors.New("boom")); ok {
		t.Error("an unknown error is reported as the editor's to fix")
	}
}
