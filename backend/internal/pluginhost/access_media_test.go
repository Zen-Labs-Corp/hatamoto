package pluginhost

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

const testMediaID = "0b8f6f1e-6c1a-4a53-9a3e-0d9c1d7f2a11"

func TestAccessProvider_GrantedMedia(t *testing.T) {
	ok := map[string]string{"hmp_members_s": "ok"}
	bad := map[string]string{"hmp_members_s": "bad"}
	tiers := sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"gold"}}
	cases := []struct {
		name    string
		sdkR    string
		mode    string
		cookies map[string]string
		id      string
		req     sdk.AccessRequirement
		want    bool
	}{
		{"granted", "^0.32", "grant-media", ok, testMediaID, membersReq, true},
		{"granted tiers", "^0.32", "grant-media", ok, testMediaID, tiers, true},
		{"wrong cookie", "^0.32", "grant-media", bad, testMediaID, membersReq, false},
		{"old sdk range not asked", "^0.31", "grant-all", ok, testMediaID, membersReq, false},
		{"error", "^0.32", "error", ok, testMediaID, membersReq, false},
		{"sleep", "^0.32", "sleep", ok, testMediaID, membersReq, false},
		{"empty id", "^0.32", "grant-all", ok, "", membersReq, false},
		{"public level", "^0.32", "grant-all", ok, testMediaID, sdk.AccessRequirement{Level: sdk.AccessPublic}, false},
		{"unknown level", "^0.32", "grant-all", ok, testMediaID, sdk.AccessRequirement{Level: "vip"}, false},
		{"tiers without slugs", "^0.32", "grant-all", ok, testMediaID, sdk.AccessRequirement{Level: sdk.AccessTiers}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newCommentRig(t)
			m := providerManifest("members", tc.mode, 0)
			m.SDK = tc.sdkR
			if st := r.rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
				t.Fatalf("not loaded: %s", st.Error)
			}
			if got := r.checker().GrantedMedia(context.Background(), tc.cookies, tc.id, tc.req); got != tc.want {
				t.Fatalf("GrantedMedia = %v, want %v", got, tc.want)
			}
		})
	}
}
