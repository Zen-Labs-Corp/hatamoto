package server

import (
	"bytes"
	"context"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/i18n"
)

type fakeUnsubscriber struct {
	unsubscribed []uuid.UUID
	muted        map[uuid.UUID]bool
	calls        int
}

func (f *fakeUnsubscriber) UnsubscribeReplies(_ context.Context, id uuid.UUID) (int64, error) {
	f.calls++
	f.unsubscribed = append(f.unsubscribed, id)
	return 1, nil
}

func (f *fakeUnsubscriber) SetModeratorMuted(_ context.Context, id uuid.UUID, muted bool) error {
	f.calls++
	if f.muted == nil {
		f.muted = map[uuid.UUID]bool{}
	}
	f.muted[id] = muted
	return nil
}

var unsubscribeTestKey = comment.UnsubscribeKey("unsubscribe-test-secret")

func unsubscribeServe(store commentUnsubscriber, method, token, body string) *httptest.ResponseRecorder {
	h := commentUnsubscribeHandler(store, unsubscribeTestKey,
		func(context.Context) (string, string, string) { return "Site", "https://site.test", "/admin" },
		slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	r := httptest.NewRequest(method, commentUnsubscribePrefix+token, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.SetPathValue("token", token)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestCommentUnsubscribeGetNeverMutates(t *testing.T) {
	id := uuid.New()
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, id)
	for _, m := range []string{http.MethodGet, http.MethodHead} {
		f := &fakeUnsubscriber{}
		w := unsubscribeServe(f, m, tok, "")
		if w.Code != http.StatusOK || f.calls != 0 {
			t.Fatalf("%s: code %d, store calls %d", m, w.Code, f.calls)
		}
		if m == http.MethodGet && !strings.Contains(w.Body.String(), `action="`+commentUnsubscribePrefix+tok+`"`) {
			t.Errorf("GET page has no form to the token: %s", w.Body.String())
		}
		if m == http.MethodHead && w.Body.Len() != 0 {
			t.Errorf("HEAD wrote a body")
		}
		h := w.Header()
		if h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s headers = %v", m, h)
		}
	}
}

func TestCommentUnsubscribePost(t *testing.T) {
	cid, uid := uuid.New(), uuid.New()
	rTok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, cid)
	mTok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeModerator, uid)

	f := &fakeUnsubscriber{}
	if w := unsubscribeServe(f, http.MethodPost, rTok, "List-Unsubscribe=One-Click"); w.Code != http.StatusOK {
		t.Fatalf("one-click POST = %d", w.Code)
	}
	if len(f.unsubscribed) != 1 || f.unsubscribed[0] != cid {
		t.Errorf("unsubscribed = %v, want [%s]", f.unsubscribed, cid)
	}

	f = &fakeUnsubscriber{}
	w := unsubscribeServe(f, http.MethodPost, mTok, "List-Unsubscribe=One-Click")
	if !f.muted[uid] || !strings.Contains(w.Body.String(), "Turn them back on") {
		t.Errorf("moderator POST: muted=%v body=%s", f.muted, w.Body.String())
	}

	unsubscribeServe(f, http.MethodPost, mTok, "action=resubscribe")
	if muted, ok := f.muted[uid]; !ok || muted {
		t.Errorf("resubscribe left muted = %v", f.muted[uid])
	}

	f = &fakeUnsubscriber{}
	unsubscribeServe(f, http.MethodPost, rTok, "action=resubscribe")
	if len(f.unsubscribed) != 1 || len(f.muted) != 0 {
		t.Errorf("a commenter cannot resubscribe: unsubscribed=%v muted=%v", f.unsubscribed, f.muted)
	}
}

func TestCommentUnsubscribeBadTokenAndBody(t *testing.T) {
	f := &fakeUnsubscriber{}
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if w := unsubscribeServe(f, m, "nonsense", "List-Unsubscribe=One-Click"); w.Code != http.StatusNotFound ||
			!strings.Contains(w.Body.String(), "This link is not valid.") {
			t.Errorf("%s bad token = %d %q", m, w.Code, w.Body.String())
		}
	}
	other := comment.UnsubscribeToken(comment.UnsubscribeKey("another secret"), comment.UnsubscribeReplies, uuid.New())
	if w := unsubscribeServe(f, http.MethodPost, other, ""); w.Code != http.StatusNotFound {
		t.Errorf("token of another key = %d", w.Code)
	}
	if f.calls != 0 {
		t.Errorf("store touched %d times by invalid requests", f.calls)
	}
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	w := unsubscribeServe(f, http.MethodPost, tok, "x="+strings.Repeat("a", 2048))
	if w.Code != http.StatusRequestEntityTooLarge || f.calls != 0 {
		t.Errorf("big body = %d, store calls %d", w.Code, f.calls)
	}
	if w := unsubscribeServe(f, http.MethodPut, tok, ""); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("PUT = %d allow %q", w.Code, w.Header().Get("Allow"))
	}
}

func TestCommentUnsubscribeTokenIsRedacted(t *testing.T) {
	if got := redactPreviewToken(commentUnsubscribePrefix + "X"); got != commentUnsubscribePrefix+"<token>" {
		t.Errorf("redactPreviewToken = %q", got)
	}
}

func TestCommentUnsubscribeRoutes(t *testing.T) {
	f := newRenderFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{NotFound: true}, pageOutcome{Status: 404, NotFound: true}, nil
	}
	r, h := baseRouter()
	mountRenderRoutes(r, renderRoutes{
		pages: f.h, assets: stub("assets"), robots: stub("robots"), sitemap: stub("sitemap"),
		subSitemap: stub("sub"), llms: stub("llms"), xsl: stub("xsl"), formPost: stub("form"),
		commentUnsubscribe: stub("unsubscribe"), commentPost: stub("post"),
	})
	for _, c := range []struct{ method, path, want string }{
		{"GET", commentUnsubscribePrefix + "abc", "unsubscribe"},
		{"POST", commentUnsubscribePrefix + "abc", "unsubscribe"},
		{"POST", "/-/comments/" + uuid.NewString(), "post"},
	} {
		if got := commentRoutesDo(h, c.method, c.path).Body.String(); got != c.want {
			t.Errorf("%s %s -> %q, want %q", c.method, c.path, got, c.want)
		}
	}
}

// oldUnsubscribeTmpl is the page template as it was before its text became
// catalog strings: the English output must stay byte for byte the same.
var oldUnsubscribeTmpl = template.Must(template.New("unsubscribe").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
<title>{{if eq .State 2}}Link not valid{{else}}Comment emails{{end}}</title>
<style>body{font:1rem/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem}button{font:inherit;padding:.5rem 1.25rem}</style>
</head>
<body>
<main>
{{if eq .State 2}}<h1>Link not valid</h1>
<p>This link is not valid.</p>
{{else if eq .State 1}}<h1>You are unsubscribed</h1>
<p>You will not get these emails from {{.SiteName}} any more.</p>
{{if .Moderator}}<form method="post" action="{{.Action}}"><input type="hidden" name="action" value="resubscribe"><button type="submit">Turn them back on</button></form>{{end}}
{{else}}<h1>Stop these emails?</h1>
<p>{{.SiteName}} sends you comment emails. Confirm to stop them.</p>
<form method="post" action="{{.Action}}"><button type="submit">Stop these emails</button></form>
{{end}}</main>
</body>
</html>
`))

func unsubscribeServeText(store commentUnsubscriber, site string, text func(context.Context) i18n.Localizer, method, token, body string) *httptest.ResponseRecorder {
	h := commentUnsubscribeHandler(store, unsubscribeTestKey,
		func(context.Context) (string, string, string) { return site, "https://site.test", "/admin" },
		slog.New(slog.NewTextHandler(io.Discard, nil)), text)
	r := httptest.NewRequest(method, commentUnsubscribePrefix+token, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.SetPathValue("token", token)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestUnsubscribePageLocalized(t *testing.T) {
	l := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.unsubscribe.ask_title": "[nl] Stop?",
		"core.unsubscribe.ask_text":  "[nl] {site} mails",
	}}).For("nl")
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	w := unsubscribeServeText(&fakeUnsubscriber{}, "A & B's", func(context.Context) i18n.Localizer { return l }, http.MethodGet, tok, "")
	body := w.Body.String()
	for _, want := range []string{`<html lang="nl">`, `<h1>[nl] Stop?</h1>`, `[nl] A &amp; B&#39;s mails`, `>Stop these emails</button>`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
}

func TestCommentUnsubscribeErrorLocalized(t *testing.T) {
	l := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {"core.error.method": "[nl] Method"}}).For("nl")
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	text := func(context.Context) i18n.Localizer { return l }
	if w := unsubscribeServeText(&fakeUnsubscriber{}, "Site", text, http.MethodPut, tok, ""); w.Code != http.StatusMethodNotAllowed || w.Body.String() != "[nl] Method\n" {
		t.Errorf("localized: %d %q", w.Code, w.Body.String())
	}
	if w := unsubscribeServeText(&fakeUnsubscriber{}, "Site", nil, http.MethodPut, tok, ""); w.Code != http.StatusMethodNotAllowed || w.Body.String() != "Method not allowed\n" {
		t.Errorf("English: %d %q", w.Code, w.Body.String())
	}
}

func TestUnsubscribePageEnglishBytes(t *testing.T) {
	const site = "A & B's"
	noOverrides := i18n.NewResolver(i18n.Public(), nil).For("es-MX")
	modTok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeModerator, uuid.New())
	repTok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	cases := []struct {
		name, method, token, body string
		code                      int
		page                      any
	}{
		{"invalid", http.MethodGet, "bad", "", http.StatusNotFound, nil},
		{"ask", http.MethodGet, repTok, "", http.StatusOK, nil},
		{"done moderator", http.MethodPost, modTok, "", http.StatusOK, nil},
		{"resubscribed", http.MethodPost, modTok, "action=resubscribe", http.StatusOK, nil},
	}
	type oldPage struct {
		SiteName, Action string
		State            unsubscribeState
		Moderator        bool
	}
	cases[0].page = oldPage{SiteName: site, State: unsubscribeInvalid}
	cases[1].page = oldPage{SiteName: site, State: unsubscribeAsk, Action: commentUnsubscribePrefix + repTok}
	cases[2].page = oldPage{SiteName: site, State: unsubscribeDone, Action: commentUnsubscribePrefix + modTok, Moderator: true}
	cases[3].page = oldPage{SiteName: site, State: unsubscribeAsk, Action: commentUnsubscribePrefix + modTok, Moderator: true}
	for _, c := range cases {
		var want bytes.Buffer
		if err := oldUnsubscribeTmpl.Execute(&want, c.page); err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]func(context.Context) i18n.Localizer{
			"nil":          nil,
			"zero":         func(context.Context) i18n.Localizer { return i18n.Localizer{} },
			"no overrides": func(context.Context) i18n.Localizer { return noOverrides },
		} {
			w := unsubscribeServeText(&fakeUnsubscriber{}, site, text, c.method, c.token, c.body)
			if w.Code != c.code || w.Body.String() != want.String() {
				t.Errorf("%s/%s: code %d\n got: %s\nwant: %s", c.name, name, w.Code, w.Body, want.String())
			}
		}
	}
}
