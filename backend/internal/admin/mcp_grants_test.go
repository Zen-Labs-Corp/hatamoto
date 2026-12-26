package admin

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/mcpoauth"
)

// fakeGrants is an MCPGrantsStore that records the calls and answers with canned rows or errors.
type fakeGrants struct {
	rows      []mcpoauth.GrantView
	listErr   error
	revokeErr error
	listedFor []uuid.UUID
	listedAll int
	ownCalls  [][2]uuid.UUID // user, grant
	anyCalls  [][2]uuid.UUID // grant, by
}

func (f *fakeGrants) ListForUser(_ context.Context, u uuid.UUID) ([]mcpoauth.GrantView, error) {
	f.listedFor = append(f.listedFor, u)
	return f.rows, f.listErr
}

func (f *fakeGrants) ListAll(context.Context) ([]mcpoauth.GrantView, error) {
	f.listedAll++
	return f.rows, f.listErr
}

func (f *fakeGrants) RevokeOwn(_ context.Context, u, g uuid.UUID) error {
	f.ownCalls = append(f.ownCalls, [2]uuid.UUID{u, g})
	return f.revokeErr
}

func (f *fakeGrants) RevokeAny(_ context.Context, g, by uuid.UUID) error {
	f.anyCalls = append(f.anyCalls, [2]uuid.UUID{g, by})
	return f.revokeErr
}

func newGrantsRig(t *testing.T, st *fakeGrants) *perfRig {
	t.Helper()
	p := newPerfRig(t, nil)
	if st != nil {
		p.a.deps.MCPGrants = st
	}
	return p
}

func assertDisconnectAudit(t *testing.T, p *perfRig, id uuid.UUID, by string) {
	t.Helper()
	if len(p.events) != 1 {
		t.Fatalf("audit = %+v, want one event", p.events)
	}
	e := p.events[0]
	if e.Action != "mcp_oauth.revoke" || e.Target != id.String() || len(e.Detail) != 1 || e.Detail["by"] != by {
		t.Errorf("audit = %+v", e)
	}
	assertAuditSafe(t, p.events)
}

func flashCookieOf(rec *httptest.ResponseRecorder) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == flashCookie {
			return c.Value
		}
	}
	return ""
}

func TestConnectedAppDisconnectOwn(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	path := "/admin/profile/connected-apps/" + id.String() + "/disconnect"
	st := &fakeGrants{}
	p := newGrantsRig(t, st)
	rec := p.do("POST", path, "editor-token", url.Values{}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/profile#connected-apps" {
		t.Fatalf("POST = %d, Location %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(st.ownCalls) != 1 || st.ownCalls[0] != [2]uuid.UUID{uuid.MustParse(userIDOf(p, "editor-token")), id} || len(st.anyCalls) != 0 {
		t.Errorf("calls own %v any %v", st.ownCalls, st.anyCalls)
	}
	assertDisconnectAudit(t, p, id, "self")
	if flashCookieOf(rec) == "" {
		t.Error("no flash")
	}
}

func TestConnectedAppDisconnectOwnNotFound(t *testing.T) {
	t.Parallel()

	st := &fakeGrants{revokeErr: mcpoauth.ErrNotFound}
	p := newGrantsRig(t, st)
	rec := p.do("POST", "/admin/profile/connected-apps/"+uuid.NewString()+"/disconnect", "editor-token", url.Values{}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/profile#connected-apps" || flashCookieOf(rec) == "" {
		t.Fatalf("POST = %d, Location %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(p.events) != 0 {
		t.Errorf("audit = %+v", p.events)
	}
}

func TestConnectedAppDisconnectOwnErrors(t *testing.T) {
	t.Parallel()

	good := "/admin/profile/connected-apps/" + uuid.NewString() + "/disconnect"
	st := &fakeGrants{revokeErr: errors.New("db down")}
	p := newGrantsRig(t, st)
	if rec := p.do("POST", good, "editor-token", url.Values{}, nil); rec.Code != 500 || !strings.Contains(rec.Body.String(), "could not be disconnected") {
		t.Errorf("store error = %d", rec.Code)
	}
	if len(p.events) != 0 {
		t.Errorf("audit = %+v", p.events)
	}
	st.ownCalls = nil
	if rec := p.do("POST", "/admin/profile/connected-apps/nope/disconnect", "editor-token", url.Values{}, nil); rec.Code != 404 || len(st.ownCalls) != 0 {
		t.Errorf("malformed id = %d, calls %v", rec.Code, st.ownCalls)
	}
	if rec := newGrantsRig(t, nil).do("POST", good, "editor-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("nil store = %d", rec.Code)
	}
}

func TestConnectedAppDisconnectOwner(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	path := "/admin/settings/connected-apps/" + id.String() + "/disconnect"
	st := &fakeGrants{}
	p := newGrantsRig(t, st)
	rec := p.do("POST", path, "owner-token", url.Values{}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/settings/connected-apps" {
		t.Fatalf("POST = %d, Location %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(st.anyCalls) != 1 || st.anyCalls[0] != [2]uuid.UUID{id, uuid.MustParse(userIDOf(p, "owner-token"))} || len(st.ownCalls) != 0 {
		t.Errorf("calls any %v own %v", st.anyCalls, st.ownCalls)
	}
	assertDisconnectAudit(t, p, id, "owner")

	p.events = nil
	if rec := p.do("POST", path, "editor-token", url.Values{}, nil); rec.Code != 403 || len(st.anyCalls) != 1 || len(p.events) != 0 {
		t.Errorf("editor = %d, calls %v", rec.Code, st.anyCalls)
	}
	if rec := newGrantsRig(t, nil).do("POST", path, "owner-token", url.Values{}, nil); rec.Code != 503 {
		t.Errorf("nil store = %d", rec.Code)
	}
}

func TestGrantAccessLabel(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		want   string
	}{
		{nil, "Read only"},
		{[]string{"read:content"}, "Read only"},
		{[]string{"read:content", "write:content"}, "Read and edit"},
	} {
		if got := grantAccessLabel(tc.scopes); got != tc.want {
			t.Errorf("grantAccessLabel(%v) = %q, want %q", tc.scopes, got, tc.want)
		}
	}
}

func TestGrantLastUsed(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	if got := grantLastUsed(now, nil); got != "Never" {
		t.Errorf("nil = %q", got)
	}
	ago := now.Add(-2 * time.Hour)
	if got := grantLastUsed(now, &ago); got != "2h ago" {
		t.Errorf("2h = %q", got)
	}
}
