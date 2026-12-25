package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/jsonx"
)

func TestAPIKeyScopesList(t *testing.T) {
	s := &Server{logger: quietLogger()}
	rec := httptest.NewRecorder()
	s.handleGetAPIKeyScopes(rec, httptest.NewRequest(http.MethodGet, "/api/v1/api-keys/scopes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Scopes []struct {
			Scope       string `json:"scope"`
			Description string `json:"description"`
		} `json:"scopes"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &body, jsonx.Stored); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, sc := range body.Scopes {
		got[sc.Scope] = sc.Description
	}
	for _, sc := range auth.ValidScopes() {
		if got[string(sc)] == "" {
			t.Errorf("scope %s is not listed with a description", sc)
		}
	}
	if d := got["write:themes"]; !strings.Contains(d, "owner-created keys only") {
		t.Errorf("write:themes description = %q", d)
	}
}
