package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/previewpin"
)

// openPinStore answers Get and Site for one pin.
type openPinStore struct {
	fakePinStore
	pin    previewpin.Pin
	active bool
}

func (o *openPinStore) Get(_ context.Context, id uuid.UUID) (*previewpin.Pin, error) {
	if id != o.pin.ID {
		return nil, previewpin.ErrNotFound
	}
	return &o.pin, nil
}

func (o *openPinStore) Site(context.Context, uuid.UUID) (string, bool, time.Time, error) {
	return "Spring", o.active, previewSiteTestNow.Add(time.Hour), nil
}

func TestPreviewPinOpen(t *testing.T) {
	rig := newPinRig(t)
	pin := previewpin.Pin{ID: uuid.New(), SiteID: rig.siteID, PagePath: "/services"}
	store := &openPinStore{pin: pin, active: true}
	rig.s.previewPins = store
	role := "editor"
	rig.s.previewPinClaims = func(r *http.Request) *auth.Claims {
		if _, err := r.Cookie(auth.SessionCookieName); err != nil {
			return nil
		}
		return &auth.Claims{UserID: uuid.New(), Role: role}
	}

	do := func(id uuid.UUID, mod func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/-/preview/open?pin="+id.String(), nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Dest", "document")
		r.Header.Set("Sec-Fetch-User", "?1")
		r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "s"})
		if mod != nil {
			mod(r)
		}
		w := httptest.NewRecorder()
		rig.s.handlePreviewPinOpen(w, r)
		return w
	}

	w := do(pin.ID, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/services#hm-pin="+pin.ID.String() {
		t.Fatalf("editor = %d %q", w.Code, w.Header().Get("Location"))
	}
	var got *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == previewSiteCookie {
			got = c
		}
	}
	if got == nil {
		t.Fatal("no preview cookie")
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(got)
	if id, _, ok := rig.gate.cookieID(r); !ok || id != rig.siteID {
		t.Errorf("cookie does not name the site: %v %v", id, ok)
	}

	if w := do(pin.ID, func(r *http.Request) { r.Header.Del("Sec-Fetch-User") }); w.Code != 404 {
		t.Errorf("no Sec-Fetch-User = %d", w.Code)
	}
	if w := do(pin.ID, func(r *http.Request) { r.Header.Del("Cookie") }); w.Code != 404 {
		t.Errorf("no session = %d", w.Code)
	}
	if w := do(uuid.New(), nil); w.Code != 404 {
		t.Errorf("unknown pin = %d", w.Code)
	}
	role = "author"
	if w := do(pin.ID, nil); w.Code != 404 {
		t.Errorf("author = %d", w.Code)
	}
	role = "editor"
	store.active = false
	if w := do(pin.ID, nil); w.Code != http.StatusGone {
		t.Errorf("ended = %d", w.Code)
	}
	store.active = true
	store.pin.PagePath = "//x"
	if w := do(pin.ID, nil); w.Header().Get("Location") != "/#hm-pin="+pin.ID.String() {
		t.Errorf("unsafe path redirect = %q", w.Header().Get("Location"))
	}
}
