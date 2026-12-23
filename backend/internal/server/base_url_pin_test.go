package server

import (
	"net/http/httptest"
	"testing"
)

func TestPinnedBaseURLMatchesResolvers(t *testing.T) {
	s, err := routeShell()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://internal.example.test/", nil)
	if got := s.pinnedBaseURL(); got != "" {
		t.Errorf("unset: %q", got)
	}
	s.cfg.PublicSite.BaseURL = " https://site.example.net/ "
	pin := s.pinnedBaseURL()
	if pin != "https://site.example.net" || s.publicBaseURL(r) != pin || s.configuredBaseURL(r) != pin {
		t.Errorf("pin %q, public %q, configured %q", pin, s.publicBaseURL(r), s.configuredBaseURL(r))
	}
}
