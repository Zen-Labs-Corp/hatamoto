package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/menu"
)

// replaceStub records ReplaceMenu calls; err is returned from them.
type replaceStub struct {
	menu.Repository
	calls int
	items []menu.ReplaceItem
	err   error
}

func (r *replaceStub) ReplaceMenu(_ context.Context, _ uuid.UUID, _ *menu.UpdateMenuInput, items []menu.ReplaceItem) error {
	r.calls++
	r.items = items
	return r.err
}

func (r *replaceStub) GetMenuWithItems(_ context.Context, id uuid.UUID) (*menu.Menu, error) {
	return &menu.Menu{ID: id, Name: "Main", Slug: "main"}, nil
}

const replaceMenuID = "6f1b7a9e-0000-4000-8000-000000000001"

func putItems(t *testing.T, stub *replaceStub, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := &Server{logger: logger, menuService: menu.NewService(stub, logger)}
	req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	srv.handleReplaceMenuItems(rec, req)
	return rec
}

func TestReplaceMenuItemsNested(t *testing.T) {
	stub := &replaceStub{}
	rec := putItems(t, stub, replaceMenuID, `{"items":[
		{"key":"a","label":"About","link_type":"custom","url":"/about"},
		{"parent_key":"a","label":"Team","link_type":"custom","url":"/team"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"warnings":[]`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if len(stub.items) != 2 || stub.items[0].Parent != -1 || stub.items[1].Parent != 0 {
		t.Errorf("plan = %+v", stub.items)
	}
}

func TestReplaceMenuItemsWarnsOnMissingTarget(t *testing.T) {
	rec := putItems(t, &replaceStub{}, replaceMenuID, `{"items":[{"label":"Lonely","link_type":"custom"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no target") {
		t.Fatalf("got %d %s, want 200 with a warning", rec.Code, rec.Body)
	}
}

func TestReplaceMenuItemsRejectsBadItem(t *testing.T) {
	stub := &replaceStub{}
	rec := putItems(t, stub, replaceMenuID, `{"items":[{"label":" ","link_type":"none"}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "items[0]") || stub.calls != 0 {
		t.Fatalf("got %d %s, calls %d", rec.Code, rec.Body, stub.calls)
	}
}

func TestReplaceMenuItemsNeedsItems(t *testing.T) {
	stub := &replaceStub{}
	rec := putItems(t, stub, replaceMenuID, `{}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "items is required") || stub.calls != 0 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestReplaceMenuItemsEmptyListClears(t *testing.T) {
	stub := &replaceStub{}
	rec := putItems(t, stub, replaceMenuID, `{"items":[]}`)
	if rec.Code != http.StatusOK || stub.calls != 1 || stub.items == nil || len(stub.items) != 0 {
		t.Fatalf("got %d %s, calls %d, items %#v", rec.Code, rec.Body, stub.calls, stub.items)
	}
}

func TestReplaceMenuItemsErrors(t *testing.T) {
	ok := `{"items":[{"label":"A","link_type":"none"}]}`
	for name, c := range map[string]struct {
		id   string
		err  error
		want int
	}{
		"bad id":         {"x", nil, http.StatusBadRequest},
		"not found":      {replaceMenuID, menu.ErrMenuNotFound, http.StatusNotFound},
		"entity missing": {replaceMenuID, menu.ErrEntityMissing, http.StatusBadRequest},
	} {
		if rec := putItems(t, &replaceStub{err: c.err}, c.id, ok); rec.Code != c.want {
			t.Errorf("%s: got %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
}

func TestReplaceMenuItemsTooLongLabelIs400(t *testing.T) {
	stub := &replaceStub{}
	rec := putItems(t, stub, replaceMenuID, `{"items":[{"label":"`+strings.Repeat("a", 101)+`","link_type":"none"}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "items[0]: label") || stub.calls != 0 {
		t.Fatalf("got %d %s, calls %d", rec.Code, rec.Body, stub.calls)
	}
}
