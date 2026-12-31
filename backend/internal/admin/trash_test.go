package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/trash"
	"hatamoto.dev/core/internal/user"
)

// fakeTrash is a TrashService over a fixed list that records every write call.
type fakeTrash struct {
	mu         sync.Mutex
	items      []trash.Item
	calls      []string
	restoreErr error
	days       int
}

func (f *fakeTrash) List(context.Context) ([]trash.Item, error) { return f.items, nil }
func (f *fakeTrash) Count(context.Context) (int, error)         { return len(f.items), nil }
func (f *fakeTrash) Restore(_ context.Context, k trash.Kind, id uuid.UUID) error {
	f.record("restore " + string(k) + " " + id.String())
	return f.restoreErr
}
func (f *fakeTrash) Purge(_ context.Context, k trash.Kind, id uuid.UUID) error {
	f.record("purge " + string(k) + " " + id.String())
	return nil
}
func (f *fakeTrash) Empty(context.Context) (int, error) { f.record("empty"); return len(f.items), nil }
func (f *fakeTrash) RetentionDays(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.days == 0 {
		return 30, nil
	}
	return f.days, nil
}
func (f *fakeTrash) SetRetentionDays(_ context.Context, d int) error {
	f.mu.Lock()
	f.days = d
	f.mu.Unlock()
	f.record(fmt.Sprintf("retention %d", d))
	return nil
}

func (f *fakeTrash) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeTrash) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// trashRig is a rig with a fake Trash holding one entry by a stranger and one by the author.
type trashRig struct {
	*rig
	svc               *fakeTrash
	author            *user.User
	strangerID, ownID uuid.UUID
}

func newTrashRig(t *testing.T, withItems bool) *trashRig {
	t.Helper()
	author := &user.User{ID: uuid.New(), Email: "au@example.com", Role: user.RoleAuthor}
	svc := &fakeTrash{}
	tr := &trashRig{svc: svc, author: author, strangerID: uuid.New(), ownID: uuid.New()}
	if withItems {
		svc.items = []trash.Item{
			{Kind: trash.KindEntity, ID: tr.strangerID, Title: "Stranger page", TypeLabel: "Page", DaysLeft: 12,
				Object: authz.Object{Kind: "entity", ID: tr.strangerID.String(), Schema: "page", CreatedBy: uuid.NewString(), Status: "published"}},
			{Kind: trash.KindEntity, ID: tr.ownID, Title: "Own page", TypeLabel: "Page", DaysLeft: 29,
				Object: authz.Object{Kind: "entity", ID: tr.ownID.String(), Schema: "page", CreatedBy: author.ID.String(), Status: "draft"}},
		}
	}
	tr.rig = newRig(t, func(d *Deps) {
		d.Trash = svc
		d.Users.(fakeUsers)[author.ID] = author
	})
	return tr
}

func TestTrashPageRolesAndRows(t *testing.T) {
	t.Parallel()

	g := newTrashRig(t, true)
	owner := g.do("GET", "/admin/trash", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Stranger page", "Own page", "Restore", "Delete forever", "Empty trash", "12d"} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner page lacks %q", want)
		}
	}
	if issues := a11y.Check(owner, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	editor := g.do("GET", "/admin/trash", "editor-token", nil, nil).Body.String()
	if !strings.Contains(editor, "Restore") || !strings.Contains(editor, "Stranger page") {
		t.Error("editor does not see the rows and Restore")
	}
	if strings.Contains(editor, "Delete forever") || strings.Contains(editor, "Empty trash") {
		t.Error("editor sees owner-only actions")
	}
	author := g.do("GET", "/admin/trash", g.freshToken(g.author.ID), nil, nil).Body.String()
	if !strings.Contains(author, "Own page") || strings.Contains(author, "Stranger page") {
		t.Errorf("author rows wrong: own=%v stranger=%v", strings.Contains(author, "Own page"), strings.Contains(author, "Stranger page"))
	}
}

func TestTrashEmptyState(t *testing.T) {
	t.Parallel()

	g := newTrashRig(t, false)
	body := g.do("GET", "/admin/trash", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Trash is empty") || !strings.Contains(body, "30 days") || strings.Contains(body, "Empty trash") {
		t.Errorf("empty state wrong:\n%s", body)
	}
}

func TestTrashOwnerOnlyWrites(t *testing.T) {
	t.Parallel()

	g := newTrashRig(t, true)
	purge := "/admin/trash/entity/" + g.ownID.String() + "/purge"
	for _, c := range []struct{ method, path string }{{"POST", purge}, {"GET", purge}, {"POST", "/admin/trash/empty"}, {"GET", "/admin/trash/empty"}} {
		if rec := g.do(c.method, c.path, "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
			t.Errorf("editor %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if len(g.svc.called()) != 0 {
		t.Errorf("a refused editor reached the service: %v", g.svc.called())
	}
	if rec := g.do("GET", purge, "owner-token", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "This cannot be undone.") {
		t.Errorf("owner confirm = %d", rec.Code)
	}
	if rec := g.do("POST", purge, "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther {
		t.Errorf("owner purge = %d", rec.Code)
	}
	if rec := g.do("POST", "/admin/trash/empty", "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther {
		t.Errorf("owner empty = %d", rec.Code)
	}
	want := []string{"purge entity " + g.ownID.String(), "empty"}
	if got := g.svc.called(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestTrashRestoreErrors(t *testing.T) {
	t.Parallel()

	g := newTrashRig(t, true)
	path := "/admin/trash/entity/" + g.ownID.String() + "/restore"
	for _, c := range []struct {
		err   error
		code  int
		flash string
	}{
		{nil, 303, "Restored."},
		{entity.ErrSlugAlreadyExists, 303, "A live item uses this address. Change its address, then restore."},
		{entity.ErrParentTrashed, 303, "Restore its parent first."},
		{entity.ErrLocaleTaken, 303, "Another copy already uses this language."},
		{entity.ErrNotAllowed, 403, ""},
	} {
		g.svc.restoreErr = c.err
		rec := g.do("POST", path, "editor-token", url.Values{}, nil)
		if rec.Code != c.code {
			t.Errorf("restore with %v = %d, want %d", c.err, rec.Code, c.code)
			continue
		}
		if c.flash != "" {
			if got := flashOfRedirect(t, g.a, rec); !strings.Contains(got, c.flash) {
				t.Errorf("restore with %v flash = %q, want %q", c.err, got, c.flash)
			}
		}
	}
	if rec := g.do("POST", "/admin/trash/other/"+g.ownID.String()+"/restore", "editor-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("unknown kind = %d, want 404", rec.Code)
	}
}

func TestTrashMediaRestoreNeedsTheRow(t *testing.T) {
	t.Parallel()

	g := newTrashRig(t, true)
	if rec := g.do("POST", "/admin/trash/media/"+uuid.NewString()+"/restore", "editor-token", url.Values{}, nil); rec.Code != http.StatusForbidden {
		t.Errorf("media not listed = %d, want 403", rec.Code)
	}
	if len(g.svc.called()) != 0 {
		t.Errorf("service called: %v", g.svc.called())
	}
}

func TestTrashUnavailable(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if rec := g.do("GET", "/admin/trash", "owner-token", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("nil Trash = %d, want 503", rec.Code)
	}
}

func TestTrashNavAppearsWithItems(t *testing.T) {
	t.Parallel()

	const link = `href="/admin/trash"`
	empty := newTrashRig(t, false)
	if body := empty.do("GET", "/admin/media", "owner-token", nil, nil).Body.String(); strings.Contains(body, link) {
		t.Error("the Trash item shows while Trash is empty")
	}
	full := newTrashRig(t, true)
	if body := full.do("GET", "/admin/media", "owner-token", nil, nil).Body.String(); !strings.Contains(body, link) {
		t.Error("the Trash item is missing while Trash holds items")
	}
}
