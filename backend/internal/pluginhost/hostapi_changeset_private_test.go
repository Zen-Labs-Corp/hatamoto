package pluginhost

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/sdk"
)

// attachPrivateAPI builds an API for plugin "a" holding grants, with a media
// service that has a private store only when withPrivate is set.
func attachPrivateAPI(t *testing.T, withPrivate bool, sdkRange string, grants ...string) *API {
	t.Helper()
	cfg := media.Config{UploadDir: t.TempDir()}
	if withPrivate {
		cfg.PrivateDir = t.TempDir() + "/private"
	}
	svc := Services{Media: media.NewService(&mediaFakeRepo{rows: map[uuid.UUID]*media.Media{}}, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))}
	g := NewGrantStore(nil)
	if err := g.Set(context.Background(), "a", grants); err != nil {
		t.Fatal(err)
	}
	return NewAPI(svc, g, func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p, SDK: sdkRange}, p == "a" }, nil)
}

func callAttach(t *testing.T, a *API, phase string, private bool) sdk.CallResponse {
	t.Helper()
	args := map[string]any{"source_key": "k", "handle": "h"}
	if private {
		args["private"] = true
	}
	in, err := jsonx.MarshalPinned(map[string]any{"fn": sdk.FnChangesetMediaAttach, "args": args})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRun(context.Background(), RunCtx{RunID: uuid.New(), Plugin: "a", Name: "x", Phase: phase})
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(a.Call(ctx, "a", in), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestMediaAttachPrivateNeedsGrant(t *testing.T) {
	a := attachPrivateAPI(t, true, "^0.38")
	resp := callAttach(t, a, sdk.RunPhaseTransform, true)
	if resp.OK || resp.Error.Code != sdk.ErrCapabilityDenied || resp.Error.Capability != sdk.PermMediaPrivate {
		t.Fatalf("private without media.private: %+v", resp)
	}
	// Without the flag the grant is not needed: the call gets past the check and
	// fails later, on the missing run state.
	resp = callAttach(t, a, sdk.RunPhaseTransform, false)
	if !resp.OK && resp.Error.Code == sdk.ErrCapabilityDenied {
		t.Fatalf("a public attach needs no media.private: %+v", resp)
	}
}

func TestMediaAttachPrivateUnavailable(t *testing.T) {
	a := attachPrivateAPI(t, false, "^0.38", sdk.PermMediaPrivate)
	resp := callAttach(t, a, sdk.RunPhaseTransform, true)
	if resp.OK || resp.Error.Code != sdk.ErrUnavailable {
		t.Fatalf("no private store: %+v, want unavailable", resp)
	}
}

func TestMediaAttachPrivateNeedsSDK038(t *testing.T) {
	for _, rng := range []string{"^0.37", "^0.36", ">=0.32 <0.37"} {
		a := attachPrivateAPI(t, true, rng, sdk.PermMediaPrivate)
		resp := callAttach(t, a, sdk.RunPhaseTransform, true)
		if resp.OK || resp.Error.Code != sdk.ErrInvalidArgument {
			t.Fatalf("manifest %s: %+v, want invalid_argument", rng, resp)
		}
	}
}

func TestMediaAttachPrivatePhaseDenied(t *testing.T) {
	a := attachPrivateAPI(t, true, "^0.38", sdk.PermMediaPrivate)
	resp := callAttach(t, a, sdk.RunPhaseFetch, true)
	if resp.OK || resp.Error.Code != sdk.ErrPhaseDenied {
		t.Fatalf("fetch phase: %+v, want phase_denied", resp)
	}
}
