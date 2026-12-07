package pluginhost

import (
	"context"
	"testing"

	"hatamoto.dev/sdk"
)

func TestAccessOptions_Provider(t *testing.T) {
	r := newCommentRig(t)
	if _, ok := ListAccessOptions(context.Background(), r.rt, r.engine); ok {
		t.Fatal("options without a provider")
	}
	if err := r.rt.Grants().Set(context.Background(), "members", []sdk.Permission{sdk.PermBuilderData}); err != nil {
		t.Fatal(err)
	}
	r.loadProvider(t, "members", "refuse", 0)
	got, ok := ListAccessOptions(context.Background(), r.rt, r.engine)
	if !ok {
		t.Fatal("no options from the provider")
	}
	want := []AccessOption{{"members", "", "Members"}, {"paid", "", "Paid"}, {"tiers", "pro", "Pro"}, {"tiers", "founding", "Founding"}}
	if len(got.Options) != len(want) {
		t.Fatalf("options = %v, want %v", got.Options, want)
	}
	for i := range want {
		if got.Options[i] != want[i] {
			t.Errorf("option %d = %v, want %v", i, got.Options[i], want[i])
		}
	}
}

func TestAccessOptions_DropsBadItems(t *testing.T) {
	item := func(title string, attrs map[string]string) sdk.BuilderDataItem {
		return sdk.BuilderDataItem{Title: title, Attrs: attrs}
	}
	got := accessOptionsOf([]sdk.BuilderDataItem{
		item("Members", map[string]string{"level": "members"}),
		item("Members again", map[string]string{"level": "members"}),
		item("Public", map[string]string{"level": "public"}),
		item("Odd", map[string]string{"level": "vip"}),
		item("Pro", map[string]string{"level": "tiers", "tier": "Pro"}),
		item("No tier", map[string]string{"level": "tiers"}),
		item("", map[string]string{"level": "paid"}),
		item("Gold", map[string]string{"level": "tiers", "tier": "gold"}),
	})
	if len(got) != 2 || got[0].Label != "Members" || got[1].Tier != "gold" {
		t.Fatalf("options = %v", got)
	}
}
