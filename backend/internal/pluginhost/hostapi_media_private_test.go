package pluginhost

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

type mediaListResult struct {
	Items []mediaDTO `json:"items"`
	Total int        `json:"total"`
}

func (r *mediaRig) callCtx(t *testing.T, ctx context.Context, fn string, args any) sdk.CallResponse {
	t.Helper()
	in, err := jsonx.MarshalPinned(map[string]any{"fn": fn, "args": args})
	if err != nil {
		t.Fatal(err)
	}
	var resp sdk.CallResponse
	if err := jsonx.UnmarshalPinned(r.api.Call(ctx, "a", in), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func (r *mediaRig) listIDs(t *testing.T, ctx context.Context) map[string]mediaDTO {
	t.Helper()
	resp := r.callCtx(t, ctx, sdk.FnMediaList, map[string]any{})
	if !resp.OK {
		t.Fatalf("media.list: %+v", resp.Error)
	}
	var res mediaListResult
	if err := jsonx.UnmarshalPinned(resp.Result, &res); err != nil {
		t.Fatal(err)
	}
	out := map[string]mediaDTO{}
	for _, it := range res.Items {
		out[it.ID] = it
	}
	return out
}

func TestMediaListGetPrivateRule(t *testing.T) {
	bg := context.Background()
	priv := func(r *mediaRig) string { return r.priv.ID.String() }

	t.Run("media.read only hides private", func(t *testing.T) {
		r := newMediaRig(t, sdk.PermMediaRead)
		got := r.listIDs(t, bg)
		if _, ok := got[priv(r)]; ok || len(got) != 1 {
			t.Fatalf("list = %v, want the public item only", got)
		}
		if _, ok := got[r.pub.ID.String()]; !ok {
			t.Fatal("public item missing")
		}
		resp := r.callCtx(t, bg, sdk.FnMediaGet, map[string]any{"id": priv(r)})
		if resp.OK || resp.Error.Code != sdk.ErrNotFound {
			t.Fatalf("get private: %+v, want not_found", resp)
		}
		if resp := r.callCtx(t, bg, sdk.FnMediaGet, map[string]any{"id": r.pub.ID.String()}); !resp.OK {
			t.Fatalf("get public: %+v", resp.Error)
		}
	})

	t.Run("media.read and media.private see private without public_url", func(t *testing.T) {
		r := newMediaRig(t, sdk.PermMediaRead, sdk.PermMediaPrivate)
		got := r.listIDs(t, bg)
		if len(got) != 3 {
			t.Fatalf("list = %v, want all three", got)
		}
		if it, ok := got[priv(r)]; !ok || it.PublicURL != nil {
			t.Fatalf("private item = %+v %v", it, ok)
		}
		resp := r.callCtx(t, bg, sdk.FnMediaGet, map[string]any{"id": priv(r)})
		if !resp.OK {
			t.Fatalf("get private: %+v", resp.Error)
		}
		var dto mediaDTO
		if err := jsonx.UnmarshalPinned(resp.Result, &dto); err != nil || dto.ID != priv(r) || dto.PublicURL != nil {
			t.Fatalf("dto = %+v (%v)", dto, err)
		}
	})

	t.Run("fetch phase hides private even with both", func(t *testing.T) {
		r := newMediaRig(t, sdk.PermMediaRead, sdk.PermMediaPrivate)
		r.api.svc.PublicMediaStems = func(_ context.Context, stems []string) (map[string]bool, error) {
			out := map[string]bool{}
			for _, s := range stems {
				out[s] = true
			}
			return out, nil
		}
		ctx := WithRun(bg, RunCtx{RunID: uuid.New(), Plugin: "a", Name: "x", Phase: sdk.RunPhaseFetch})
		got := r.listIDs(t, ctx)
		if _, ok := got[priv(r)]; ok || len(got) != 1 {
			t.Fatalf("fetch list = %v, want the public item only", got)
		}
		resp := r.callCtx(t, ctx, sdk.FnMediaGet, map[string]any{"id": priv(r)})
		if resp.OK || resp.Error.Code != sdk.ErrNotFound {
			t.Fatalf("fetch get private: %+v, want not_found", resp)
		}
	})

	t.Run("media.private alone is not enough", func(t *testing.T) {
		r := newMediaRig(t, sdk.PermMediaPrivate)
		resp := r.callCtx(t, bg, sdk.FnMediaList, map[string]any{})
		if resp.OK || resp.Error.Code != sdk.ErrCapabilityDenied || resp.Error.Capability != sdk.PermMediaRead {
			t.Fatalf("list: %+v, want capability_denied for media.read", resp)
		}
	})
}
