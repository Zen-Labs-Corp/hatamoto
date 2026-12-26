//go:build integration

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/user"
)

// actorUsers is editUsers with a fixed user ID, so the acting user is known.
type actorUsers struct{ id uuid.UUID }

func (u actorUsers) GetByID(context.Context, uuid.UUID) (*user.User, error) {
	return &user.User{ID: u.id, Role: user.RoleOwner}, nil
}

// siteConfigChangedBy returns changed_by of the newest site_config history row
// whose snapshot carries the unique company name.
func siteConfigChangedBy(t *testing.T, srv *Server, ctx context.Context, name string) *uuid.UUID {
	t.Helper()
	var got *uuid.UUID
	err := srv.db.Pool().QueryRow(ctx, `SELECT changed_by FROM hatamoto_history
		WHERE kind = 'site_config' AND snapshot->>'company_name' = $1 ORDER BY id DESC LIMIT 1`, name).Scan(&got)
	if err != nil {
		t.Fatalf("site_config history row for %q: %v", name, err)
	}
	return got
}

// An admin save stamps the signed-in user on the site_config history row.
func TestHistoryActor_AdminSettingsSave_Integration(t *testing.T) {
	srv, ctx := localeCheckServer(t)
	f := newSettingsSaveFixture(t, srv, ctx)
	actor := uuid.New()
	d := f.srv.adminDeps
	d.Sessions, d.Users, d.AdminPath = fixedSess{id: uuid.New()}, actorUsers{id: actor}, "/admin"
	d.People = nil // no profile-completion detour
	a, err := admin.New(d)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.Mount(httpx.NewGroup(mux, ""))

	do := func(method, path string, body url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body.Encode()))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "good"})
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if method == http.MethodGet {
			req.Header.Set("Sec-Fetch-Mode", "navigate")
			req.Header.Set("Sec-Fetch-Dest", "document")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	page := do(http.MethodGet, "/admin/settings/general", nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET settings: %d %s", page.Code, page.Body)
	}
	m := regexp.MustCompile(`name="_csrf" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if m == nil {
		t.Fatal("no csrf token in the settings page")
	}
	name := "Actor IT " + actor.String()[:8]
	rec := do(http.MethodPost, "/admin/settings/general/identity", url.Values{
		"_csrf": {m[1]}, "name": {name}, "url": {"https://save-it.example.test"}, "timezone": {"UTC"},
		"language": {"en"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST identity: %d %s", rec.Code, rec.Body)
	}
	if got := siteConfigChangedBy(t, srv, ctx, name); got == nil || *got != actor {
		t.Fatalf("changed_by = %v, want %s", got, actor)
	}
}

// A write with no user on the context (a background job) records no actor.
func TestHistoryActor_BackgroundWriteNotRecorded_Integration(t *testing.T) {
	srv, ctx := localeCheckServer(t)
	_ = newSettingsSaveFixture(t, srv, ctx)
	name := "Job IT " + uuid.NewString()[:8]
	if _, err := srv.siteConfig.Update(context.Background(), siteconfig.UpdateInput{CompanyName: &name}); err != nil {
		t.Fatal(err)
	}
	if got := siteConfigChangedBy(t, srv, ctx, name); got != nil {
		t.Fatalf("changed_by = %s, want NULL", got)
	}
}
