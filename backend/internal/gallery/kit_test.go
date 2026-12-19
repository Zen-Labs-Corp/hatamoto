package gallery

import (
	"slices"
	"testing"
)

func TestKitLedgerKey(t *testing.T) {
	if got := KitLedgerKey("hotel"); got != "kit-hotel" {
		t.Fatalf("KitLedgerKey = %q", got)
	}
}

func TestKitProbes(t *testing.T) {
	probes, reasons := KitProbes([]KitPage{
		{Slug: "home", Name: "Welcome", Home: true},
		{Slug: "rooms", Name: "Rooms", Path: "/rooms"},
		{Slug: "suite", Name: "Suite", Path: "/rooms/suite"},
		{Slug: "lost", Name: "Lost"},
	})
	want := []Probe{
		{Kind: "page:home", Path: "/", Status: 200},
		{Kind: "page:rooms", Path: "/rooms", Status: 200, Want: "Rooms"},
		{Kind: "page:suite", Path: "/rooms/suite", Status: 200, Want: "Suite"},
		{Kind: KindNotFound, Path: "/404.html", Status: 404},
	}
	if !slices.Equal(probes, want) {
		t.Errorf("probes = %+v", probes)
	}
	if !slices.Equal(reasons, []string{"page:lost: no public path"}) {
		t.Errorf("reasons = %v", reasons)
	}
}
