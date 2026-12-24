package server

import (
	"context"
	"hatamoto.dev/core/internal/jsonx"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/middleware"

	"github.com/google/uuid"
)

// ISC-7: the REST library hides private items, and the logo lookup never
// finds one.
func TestPrivateMediaHiddenOnREST(t *testing.T) {
	w := newPMWorld(t, nil)
	pub := w.upload(t, "", "public-logo.png")
	priv := w.upload(t, "Secret", "private-logo.png")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media", nil)
	rec := httptest.NewRecorder()
	w.s.handleMediaList(rec, req)
	var list struct {
		Media []struct{ ID uuid.UUID } `json:"media"`
		Total int                      `json:"total"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &list, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || list.Total != 1 || len(list.Media) != 1 || list.Media[0].ID != pub.ID {
		t.Errorf("list = %d %s", rec.Code, rec.Body.String())
	}

	get := func(id uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		w.s.handleMediaGet(rec, req)
		return rec
	}
	if rec := get(priv.ID); rec.Code != 404 || !strings.Contains(rec.Body.String(), "media not found") {
		t.Errorf("get private = %d %s", rec.Code, rec.Body.String())
	}
	if rec := get(pub.ID); rec.Code != 200 {
		t.Errorf("get public = %d", rec.Code)
	}

	// The logo lookup lists through the default filter.
	found, err := w.s.logoSearch()(context.Background(), "logo")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != pub.ID {
		t.Errorf("logo search found %d items, want only the public one", len(found))
	}
}

// A private file moves to a public folder over the API only with
// make_public: true; until then the call answers 409 and the file stays private.
func TestRESTMediaUpdateMakePublicConfirm(t *testing.T) {
	w := newPMWorld(t, nil)
	priv := w.upload(t, "Secret", "vault.png")

	put := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/x", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", priv.ID.String())
		ctx := middleware.ContextWithClaims(req.Context(), &auth.Claims{UserID: uuid.New(), Role: "owner"})
		rec := httptest.NewRecorder()
		w.s.handleMediaUpdate(rec, req.WithContext(ctx))
		return rec
	}

	rec := put(`{"folder":"/Open"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"make_public_required"`) {
		t.Fatalf("without make_public = %d %s", rec.Code, rec.Body.String())
	}
	if m, err := w.s.mediaService.Get(context.Background(), priv.ID); err != nil || !m.Private {
		t.Fatalf("file after refusal: private=%v err=%v", m != nil && m.Private, err)
	}
	if rec := put(`{"folder":"/Open","make_public":false}`); rec.Code != http.StatusConflict {
		t.Errorf("make_public false = %d", rec.Code)
	}

	if rec := put(`{"folder":"/Open","make_public":true}`); rec.Code != http.StatusOK {
		t.Fatalf("with make_public = %d %s", rec.Code, rec.Body.String())
	}
	if m, err := w.s.mediaService.Get(context.Background(), priv.ID); err != nil || m.Private {
		t.Errorf("file after confirm: private=%v err=%v", m != nil && m.Private, err)
	}
}
