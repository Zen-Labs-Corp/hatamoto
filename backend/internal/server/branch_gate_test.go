package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
)

var branchTestNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

type fakeBranches map[uuid.UUID]*branch.Branch

func (f fakeBranches) Get(_ context.Context, id uuid.UUID) (*branch.Branch, error) {
	if b, ok := f[id]; ok {
		return b, nil
	}
	return nil, branch.ErrNotFound
}

// branchTestGate is a gate over fake sessions and branches; validations counts session checks.
type branchTestGate struct {
	*branchGate
	validations *int
}

func newTestBranchGate(sessions map[string]*auth.Claims, branches fakeBranches) branchTestGate {
	n := new(int)
	return branchTestGate{&branchGate{
		key: previewKeyFor("test-secret", "hatamoto/branch"),
		validate: func(_ context.Context, tok string) (*auth.Claims, error) {
			*n++
			if c, ok := sessions[tok]; ok {
				return c, nil
			}
			return nil, errors.New("invalid")
		},
		branches: branches,
		kinds: func(context.Context, int64) (map[changeset.Kind]bool, error) {
			return map[changeset.Kind]bool{changeset.KindEntity: true, changeset.KindTerm: true}, nil
		},
		colsQuery: func(context.Context) ([]string, error) { return []string{"id", "status"}, nil },
		defaults:  func(context.Context) (history.Defaults, error) { return history.Defaults{}, nil },
		adminPath: func() string { return "/admin" },
		secure:    func(*http.Request) bool { return false },
		now:       func() time.Time { return branchTestNow },
	}, n}
}

func branchRequest(target string, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

func TestBranchSignParse(t *testing.T) {
	g := newTestBranchGate(nil, nil)
	bid, uid := uuid.New(), uuid.New()
	tok := g.sign(bid, uid, branchTestNow.Add(time.Hour))
	gotB, gotU, ok := g.parse(tok)
	if !ok || gotB != bid || gotU != uid {
		t.Fatalf("round trip = %v %v %v", gotB, gotU, ok)
	}
	enc, sig, _ := strings.Cut(tok, ".")
	for name, bad := range map[string]string{
		"tampered sig":  enc + "." + sig[:len(sig)-2] + "AA",
		"tampered body": enc[:len(enc)-2] + "AA." + sig,
		"no dot":        enc,
		"empty":         "",
		"expired":       g.sign(bid, uid, branchTestNow.Add(-time.Second)),
	} {
		if _, _, ok := g.parse(bad); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	other := &branchGate{key: previewKeyFor("test-secret", "hatamoto/as-of"), now: g.now}
	if _, _, ok := other.parse(tok); ok {
		t.Error("token verified under another key")
	}
}

func TestBranchPresent(t *testing.T) {
	for cookie, want := range map[string]bool{
		"hm_branch=abc":            true,
		"a=b; hm_branch=abc; c=d":  true,
		"a=b; theme=dark":          false,
		"xhm_branch_other=1":       false,
		"hm_as_of=1; hm_preview=2": false,
		"":                         false,
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if got := branchPresent(r); got != want {
			t.Errorf("%q = %v, want %v", cookie, got, want)
		}
	}
	g := newTestBranchGate(nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Cookie", "a=b; theme=dark")
	if n := testing.AllocsPerRun(100, func() { g.verify(r) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
	var nilGate *branchGate
	if nilGate.verify(r) {
		t.Error("nil gate verified")
	}
}

func TestBranchGateRequestSource(t *testing.T) {
	editor, other, reviewer, super := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	open := &branch.Branch{ID: uuid.New(), Name: "Spring", Status: branch.StatusOpen, ChangesetID: 7}
	merged := &branch.Branch{ID: uuid.New(), Name: "Old", Status: branch.StatusMerged, ChangesetID: 8}
	g := newTestBranchGate(map[string]*auth.Claims{
		"editor":   {UserID: editor, Role: "editor"},
		"other":    {UserID: other, Role: "editor"},
		"reviewer": {UserID: reviewer, Role: "read-only"},
		"super":    {UserID: super, Role: "read-only", IsSuperadmin: true},
	}, fakeBranches{open.ID: open, merged.ID: merged})
	sess := func(v string) *http.Cookie { return &http.Cookie{Name: auth.SessionCookieName, Value: v} }
	cookieFor := func(b *branch.Branch, uid uuid.UUID) *http.Cookie {
		return &http.Cookie{Name: branchCookie, Value: g.sign(b.ID, uid, branchTestNow.Add(time.Hour))}
	}

	if _, _, ok := g.requestSource(branchRequest("/", sess("editor"))); ok || *g.validations != 0 {
		t.Errorf("no cookie: ok = %v, session checks = %d", ok, *g.validations)
	}
	var nilGate *branchGate
	if _, _, ok := nilGate.requestSource(branchRequest("/", cookieFor(open, editor))); ok {
		t.Error("nil gate rendered a branch")
	}

	cases := []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"no session", branchRequest("/", cookieFor(open, editor)), false},
		{"bad session", branchRequest("/", cookieFor(open, editor), sess("nope")), false},
		{"wrong user", branchRequest("/", cookieFor(open, editor), sess("other")), false},
		{"no branch.use", branchRequest("/", cookieFor(open, reviewer), sess("reviewer")), false},
		{"closed branch", branchRequest("/", cookieFor(merged, editor), sess("editor")), false},
		{"missing branch", branchRequest("/", cookieFor(&branch.Branch{ID: uuid.New()}, editor), sess("editor")), false},
		{"bad signature", branchRequest("/", &http.Cookie{Name: branchCookie, Value: "x.y"}, sess("editor")), false},
		{"editor", branchRequest("/", cookieFor(open, editor), sess("editor")), true},
		{"superadmin", branchRequest("/", cookieFor(open, super), sess("super")), true},
	}
	for _, c := range cases {
		src, bar, ok := g.requestSource(c.r)
		if ok != c.want {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.want)
		}
		if !ok {
			continue
		}
		if got := strings.Join(src.Tables(), " "); got != "hatamoto_entities hatamoto_terms" {
			t.Errorf("%s: tables = %q", c.name, got)
		}
		if bar.name != "Spring" || bar.href != "/admin/branches/"+open.ID.String() || bar.link {
			t.Errorf("%s: bar = %+v", c.name, bar)
		}
	}

	src, b, ended, ok := g.forLink(context.Background(), open.ID, true)
	if !ok || ended || b != open || src == nil {
		t.Errorf("forLink open = %v %v", ok, ended)
	}
	if _, _, ended, ok := g.forLink(context.Background(), merged.ID, false); ok || !ended {
		t.Errorf("forLink merged = ok %v ended %v", ok, ended)
	}
	if _, _, ended, ok := g.forLink(context.Background(), uuid.New(), false); ok || !ended {
		t.Errorf("forLink missing = ok %v ended %v", ok, ended)
	}
	g.kinds = func(context.Context, int64) (map[changeset.Kind]bool, error) { return nil, errors.New("down") }
	if _, _, ended, ok := g.forLink(context.Background(), open.ID, false); ok || ended {
		t.Errorf("forLink on a read error = ok %v ended %v, want neither", ok, ended)
	}
}

func TestBranchEntry(t *testing.T) {
	editor, reviewer := uuid.New(), uuid.New()
	open := &branch.Branch{ID: uuid.New(), Name: "Spring", Status: branch.StatusOpen}
	merged := &branch.Branch{ID: uuid.New(), Name: "Old", Status: branch.StatusMerged}
	g := newTestBranchGate(map[string]*auth.Claims{
		"editor":   {UserID: editor, Role: "editor"},
		"reviewer": {UserID: reviewer, Role: "read-only"},
	}, fakeBranches{open.ID: open, merged.ID: merged})
	s := &Server{branchView: g.branchGate}
	do := func(target, session, site string) *httptest.ResponseRecorder {
		r := branchRequest(target)
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		if session != "" {
			r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: session})
		}
		w := httptest.NewRecorder()
		s.handleBranchEntry(w, r)
		return w
	}
	set := branchEntryPath + "?" + branchParam + "=" + open.ID.String()

	if w := do(set, "", "same-origin"); w.Code != http.StatusNotFound {
		t.Errorf("anonymous = %d, want 404", w.Code)
	}
	if w := do(set, "reviewer", "same-origin"); w.Code != http.StatusNotFound {
		t.Errorf("no branch.use = %d, want 404", w.Code)
	}
	if w := do(set, "editor", "cross-site"); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("cross-site = %d cookies %v, want 403 and none", w.Code, w.Result().Cookies())
	}
	if w := do(set, "editor", ""); w.Code != http.StatusForbidden {
		t.Errorf("no same-site signal = %d, want 403", w.Code)
	}
	if w := do(branchEntryPath+"?branch="+merged.ID.String(), "editor", "same-origin"); w.Code != http.StatusNotFound {
		t.Errorf("closed branch = %d, want 404", w.Code)
	}
	if w := do(branchEntryPath+"?branch="+uuid.NewString(), "editor", "same-origin"); w.Code != http.StatusNotFound {
		t.Errorf("unknown branch = %d, want 404", w.Code)
	}
	if w := do(branchEntryPath+"?branch=junk", "editor", "same-origin"); w.Code != http.StatusBadRequest {
		t.Errorf("junk = %d, want 400", w.Code)
	}

	w := do(set+"&next=/news/", "editor", "same-origin")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/news/" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("editor = %d %q %q", w.Code, w.Header().Get("Location"), w.Header().Get("Cache-Control"))
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != branchCookie || !cs[0].HttpOnly || cs[0].MaxAge != 7200 || cs[0].Path != "/" || cs[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cs)
	}
	if b, u, ok := g.parse(cs[0].Value); !ok || b != open.ID || u != editor {
		t.Errorf("cookie value parsed as %v %v %v", b, u, ok)
	}

	for next, want := range map[string]string{
		"https://evil.test/": "/", "//evil.test": "/", "///evil.test": "/", "/\\evil.test": "/", "/\t/evil.test": "/", "/\n/evil.test": "/", "": "/", "/news/?a=1": "/news/?a=1",
	} {
		if w := do(set+"&next="+url.QueryEscape(next), "editor", "same-origin"); w.Header().Get("Location") != want {
			t.Errorf("next %q -> %q, want %q", next, w.Header().Get("Location"), want)
		}
	}

	// Clearing needs no same-site signal, no open branch and no session.
	w = do(branchEntryPath+"?branch=off&next=/x", "editor", "")
	cs = w.Result().Cookies()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/x" || len(cs) != 1 || cs[0].MaxAge != -1 || cs[0].Value != "" {
		t.Errorf("off = %d %+v", w.Code, cs)
	}
	// A stranded cookie must be clearable without a session.
	if w := do(branchEntryPath+"?branch=off", "", ""); w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Errorf("off without session = %d %+v, want 303 and a cleared cookie", w.Code, w.Result().Cookies())
	}
	{
		w := &Server{}
		rec := httptest.NewRecorder()
		w.handleBranchEntry(rec, branchRequest(set))
		if rec.Code != http.StatusNotFound {
			t.Errorf("no gate = %d, want 404", rec.Code)
		}
	}
}
