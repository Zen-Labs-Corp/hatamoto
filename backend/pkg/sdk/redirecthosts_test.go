package sdk

import (
	"strings"
	"testing"
)

func hostsManifest(sdk string, allowed []string, redirect ...string) Manifest {
	return Manifest{Name: "payer", Version: "0.1.0", SDK: sdk, AllowedHosts: allowed, RedirectHosts: redirect}
}

func TestRedirectHostsValid(t *testing.T) {
	both := []string{"checkout.example.com", "pay.example.com"}
	if err := hostsManifest("^0.32", both, both...).Validate(); err != nil {
		t.Errorf("Validate = %v", err)
	}
}

func TestRedirectHostsRefused(t *testing.T) {
	ok := []string{"checkout.example.com"}
	five := []string{"a.example.com", "b.example.com", "c.example.com", "d.example.com", "e.example.com"}
	tests := []struct {
		name    string
		allowed []string
		hosts   []string
	}{
		{"five", five, five},
		{"star", []string{"*"}, []string{"*"}},
		{"wildcard", []string{"*.example.com"}, []string{"*.example.com"}},
		{"leading dot", []string{".example.com"}, []string{".example.com"}},
		{"scheme", []string{"https://checkout.example.com"}, []string{"https://checkout.example.com"}},
		{"port", []string{"checkout.example.com:443"}, []string{"checkout.example.com:443"}},
		{"path", []string{"checkout.example.com/x"}, []string{"checkout.example.com/x"}},
		{"uppercase", []string{"Checkout.example.com"}, []string{"Checkout.example.com"}},
		{"trailing dot", []string{"checkout.example.com."}, []string{"checkout.example.com."}},
		{"ipv4", []string{"192.0.2.1"}, []string{"192.0.2.1"}},
		{"ipv4 hex", []string{"127.0x1"}, []string{"127.0x1"}},
		{"ipv4 bare hex", []string{"example.0x"}, []string{"example.0x"}},
		{"one label", []string{"localhost"}, []string{"localhost"}},
		{"empty", []string{""}, []string{""}},
		{"leading hyphen", []string{"-a.example.com"}, []string{"-a.example.com"}},
		{"trailing hyphen", []string{"a-.example.com"}, []string{"a-.example.com"}},
		{"non-ascii", []string{"é.example.com"}, []string{"é.example.com"}},
		{"duplicate", ok, []string{"checkout.example.com", "checkout.example.com"}},
		{"not allowed", []string{"pay.example.com"}, ok},
		{"star allowed only", []string{"*"}, ok},
		{"wildcard allowed only", []string{"*.example.com"}, ok},
	}
	for _, tc := range tests {
		if err := hostsManifest("^0.32", tc.allowed, tc.hosts...).Validate(); err == nil {
			t.Errorf("%s: accepted %q", tc.name, tc.hosts)
		}
	}
}

func TestRedirectHostsNeedsSDK032(t *testing.T) {
	ok := []string{"checkout.example.com"}
	for _, r := range []string{"^0.31", ">=0.20"} {
		err := hostsManifest(r, ok, ok...).Validate()
		if err == nil || !strings.Contains(err.Error(), `declare "sdk": "^0.32"`) {
			t.Errorf("sdk %q: err = %v", r, err)
		}
	}
}

func TestRedirectHostsInertWhenAbsent(t *testing.T) {
	if err := hostsManifest("^0.22", nil).Validate(); err != nil {
		t.Errorf("Validate = %v", err)
	}
}
