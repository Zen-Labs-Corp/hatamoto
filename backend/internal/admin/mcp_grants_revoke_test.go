package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/auth"
)

// grntRevoker records whose MCP connections were revoked.
type grntRevoker struct {
	mu    sync.Mutex
	calls []uuid.UUID
}

func (f *grntRevoker) RevokeGrantsForUser(_ context.Context, id uuid.UUID) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	return 1, nil
}

func (f *grntRevoker) got() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func TestLogoutAllRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newRig(t, func(d *Deps) { d.Grants = f })
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{"all": {"1"}}, nil); rec.Code != 303 {
		t.Fatalf("logout all: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.owner.ID}) {
		t.Fatalf("revoked %v, want the owner once", got)
	}
}

func TestLogoutPlainKeepsGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newRig(t, func(d *Deps) { d.Grants = f })
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("logout: %d", rec.Code)
	}
	if got := f.got(); len(got) != 0 {
		t.Fatalf("plain logout revoked %v", got)
	}
}

func TestLogoutAllWithoutGrantsWired(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{"all": {"1"}}, nil); rec.Code != 303 {
		t.Fatalf("logout all without grants: %d", rec.Code)
	}
}

func TestRecoveryCodesRegenerateRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newTwoFactorSecRig(t)
	g.a.deps.Grants = f
	g.tf.totpOn, g.tf.left = true, 3
	g.grant()
	if rec := g.do("POST", "/admin/profile/security/codes", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("regenerate: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.owner.ID}) {
		t.Fatalf("revoked %v, want the owner once", got)
	}
}

func TestDeleteUserRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newOwnerRig(t, true)
	g.a.deps.Grants = f
	if rec := g.do("POST", "/admin/settings/users/"+g.editor.ID.String()+"/delete", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.editor.ID}) {
		t.Fatalf("revoked %v, want the editor once", got)
	}
}

// failRevoker is a GrantRevoker whose revoke always fails.
type failRevoker struct{}

func (failRevoker) RevokeGrantsForUser(context.Context, uuid.UUID) (int64, error) {
	return 0, errors.New("db down")
}

// revokeFailures records the audit events and returns them with the cookies of a response.
func revokeFailures(events *[]AuditEvent) func(context.Context, AuditEvent) {
	return func(_ context.Context, e AuditEvent) {
		if e.Action == AuditMCPRevokeFailed {
			*events = append(*events, e)
		}
	}
}

func cookieByName(cs []*http.Cookie, name string) *http.Cookie {
	for _, c := range cs {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func wantRevokeFailed(t *testing.T, events []AuditEvent, target uuid.UUID, reason string) {
	t.Helper()
	if len(events) != 1 {
		t.Fatalf("revoke_failed events = %+v, want 1", events)
	}
	e := events[0]
	if e.Result != audit.ResultError || e.Target != target.String() || e.Detail["reason"] != reason {
		t.Errorf("event = %+v, want result error, target %s, reason %s", e, target, reason)
	}
}

func TestLogoutAllGrantRevokeFailureIsShown(t *testing.T) {
	t.Parallel()

	var events []AuditEvent
	g := newRig(t, func(d *Deps) { d.Grants = failRevoker{}; d.Audit = revokeFailures(&events) })
	rec := g.do("POST", "/admin/logout", "owner-token", url.Values{"all": {"1"}}, nil)
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "Signed out, but MCP clients are still connected") {
		t.Fatalf("logout all = %d, want the 500 page", rec.Code)
	}
	if c := cookieByName(rec.Result().Cookies(), auth.SessionCookieName); c == nil || c.MaxAge >= 0 {
		t.Errorf("session cookie not cleared: %+v", c)
	}
	wantRevokeFailed(t, events, g.owner.ID, "sign_out_all")
}

func TestRecoveryCodesGrantRevokeFailureIsShown(t *testing.T) {
	t.Parallel()

	var events []AuditEvent
	g := newTwoFactorSecRig(t)
	g.a.deps.Grants = failRevoker{}
	g.a.deps.Audit = revokeFailures(&events)
	g.tf.totpOn, g.tf.left = true, 3
	g.grant()
	rec := g.do("POST", "/admin/profile/security/codes", "owner-token", url.Values{}, nil)
	if rec.Code != 303 {
		t.Fatalf("regenerate: %d", rec.Code)
	}
	c := cookieByName(rec.Result().Cookies(), flashCookie)
	if c == nil {
		t.Fatal("no error flash set")
	}
	req := httptest.NewRequest("GET", "/admin/profile/security", nil)
	req.AddCookie(c)
	if fl := g.a.takeFlash(httptest.NewRecorder(), req); fl == nil || fl.Kind != "error" || fl.Message != msgGrantsNotRevoked {
		t.Errorf("flash = %+v, want the error", fl)
	}
	wantRevokeFailed(t, events, g.owner.ID, "sign_out_others")
}

func TestDeleteUserGrantRevokeFailureIsShown(t *testing.T) {
	t.Parallel()

	var events []AuditEvent
	g := newOwnerRig(t, true)
	g.a.deps.Grants = failRevoker{}
	g.a.deps.Audit = revokeFailures(&events)
	rec := g.do("POST", "/admin/settings/users/"+g.editor.ID.String()+"/delete", "owner-token", url.Values{}, nil)
	if rec.Code != 303 {
		t.Fatalf("delete: %d", rec.Code)
	}
	c := cookieByName(rec.Result().Cookies(), flashCookie)
	if c == nil {
		t.Fatal("no flash set")
	}
	req := httptest.NewRequest("GET", "/admin/settings/users", nil)
	req.AddCookie(c)
	fl := g.a.takeFlash(httptest.NewRecorder(), req)
	if fl == nil || fl.Kind != "error" {
		t.Errorf("flash = %+v, want an error", fl)
	}
	wantRevokeFailed(t, events, g.editor.ID, "user_deleted")
}
