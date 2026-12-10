package server

import (
	"context"
	"hatamoto.dev/core/internal/jsonx"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
