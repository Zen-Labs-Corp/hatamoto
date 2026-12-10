package pluginhost

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/sdk"
)

// mediaFakeRepo serves a fixed set of media rows.
type mediaFakeRepo struct {
	media.Repository
	rows map[uuid.UUID]*media.Media
}

func (r *mediaFakeRepo) GetByID(_ context.Context, id uuid.UUID) (*media.Media, error) {
	if m := r.rows[id]; m != nil {
		return m, nil
	}
	return nil, media.ErrMediaNotFound
}

func (r *mediaFakeRepo) List(_ context.Context, f *media.ListMediaFilter, _, _ int) (*media.PagedResult, error) {
	var items []*media.Media
	for _, m := range r.rows {
		if m.Private && (f == nil || !f.IncludePrivate) {
			continue
		}
		c := *m
		items = append(items, &c)
	}
	return &media.PagedResult{Items: items, Total: len(items)}, nil
}

const mediaLinkSecret = "a-server-secret-of-some-length"

type mediaRig struct {
	api     *API
	priv    *media.Media // an image in a private folder
	privDoc *media.Media // a PDF in a private folder
	pub     *media.Media // a public image
	audits  []string
}

// newMediaRig builds an API whose plugin "a" holds grants.
func newMediaRig(t *testing.T, grants ...string) *mediaRig {
	t.Helper()
	r := &mediaRig{
		priv:    &media.Media{ID: uuid.New(), Filename: "p.png", OriginalFilename: "p.png", MimeType: "image/png", FileSize: 100, StoragePath: "k/p.png", Private: true, CreatedAt: time.Now()},
		privDoc: &media.Media{ID: uuid.New(), Filename: "d.pdf", OriginalFilename: "d.pdf", MimeType: "application/pdf", FileSize: 50, StoragePath: "k/d.pdf", Private: true, CreatedAt: time.Now()},
		pub:     &media.Media{ID: uuid.New(), Filename: "u.png", OriginalFilename: "u.png", MimeType: "image/png", FileSize: 10, StoragePath: "k/u.png"},
	}
	rows := map[uuid.UUID]*media.Media{}
	for _, m := range []*media.Media{r.priv, r.privDoc, r.pub} {
		rows[m.ID] = m
	}
	svc := Services{
		Media:      media.NewService(&mediaFakeRepo{rows: rows}, media.Config{UploadDir: t.TempDir(), PrivateDir: t.TempDir() + "/private"}, slog.New(slog.NewTextHandler(io.Discard, nil))),
		MediaLinks: pmlink.New(mediaLinkSecret),
		Paths:      fileLinkPaths{base: "https://example.test"},
		MediaLinkAudit: func(_ context.Context, plugin, action, target string, _ map[string]any) {
			r.audits = append(r.audits, plugin+" "+action+" "+target)
		},
	}
	g := NewGrantStore(nil)
	if err := g.Set(context.Background(), "a", grants); err != nil {
		t.Fatal(err)
	}
	r.api = NewAPI(svc, g, func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p}, p == "a" }, nil)
	return r
}

func (r *mediaRig) call(t *testing.T, fn string, args any) sdk.CallResponse {
	t.Helper()
	return sealCall(t, r.api, "a", fn, args)
}

func signArgs(ids []string, size string, ttl int) map[string]any {
	return map[string]any{"ids": ids, "size": size, "ttl_s": ttl}
}

func TestMediaSignMints(t *testing.T) {
	r := newMediaRig(t, sdk.PermMediaPrivate)
	ids := []string{r.privDoc.ID.String(), r.priv.ID.String()}
	args := signArgs(ids, "original", 3600)
	args["download"] = true
	args["filename"] = "report.pdf"
	resp := r.call(t, sdk.FnMediaSign, args)
	if !resp.OK {
		t.Fatalf("sign: %+v", resp.Error)
	}
	var links []sdk.MediaLink
	if err := jsonx.UnmarshalPinned(resp.Result, &links); err != nil || len(links) != 2 {
		t.Fatalf("links = %+v (%v)", links, err)
	}
	signer := pmlink.New(mediaLinkSecret)
	for i, l := range links {
		if l.ID != ids[i] {
			t.Errorf("link %d is for %s, want %s (ids order)", i, l.ID, ids[i])
		}
		const prefix = "https://example.test" + pmlink.Prefix
		if !strings.HasPrefix(l.URL, prefix) {
			t.Fatalf("url %q lacks prefix %q", l.URL, prefix)
		}
		exp, err := time.Parse(time.RFC3339, l.ExpiresAt)
		if err != nil || !strings.HasSuffix(l.ExpiresAt, "Z") {
			t.Fatalf("expires_at %q: %v", l.ExpiresAt, err)
		}
		c, ok := signer.Verify(strings.TrimPrefix(l.URL, prefix), time.Now())
		if !ok || c.ID.String() != ids[i] || c.Kind != pmlink.KindFile || c.Size != "original" || !c.Download ||
			c.Filename != "report.pdf" || !c.Exp.Equal(exp) {
			t.Errorf("token %d verifies to %+v %v", i, c, ok)
		}
	}
	if len(r.audits) != 1 || r.audits[0] != "a media.sign "+ids[0] {
		t.Errorf("audits = %q, want one media.sign", r.audits)
	}
}

func TestMediaSignRefusals(t *testing.T) {
	r := newMediaRig(t, sdk.PermMediaPrivate)
	priv, doc, pub := r.priv.ID.String(), r.privDoc.ID.String(), r.pub.ID.String()
	unknown := uuid.NewString()
	many := make([]string, sdk.MaxMediaSignIDs+1)
	for i := range many {
		many[i] = uuid.NewString()
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want string // must appear in the message
	}{
		{"no ids", signArgs(nil, "original", 60), "ids"},
		{"too many", signArgs(many, "original", 60), "ids"},
		{"duplicate", signArgs([]string{priv, priv}, "original", 60), priv},
		{"bad id", signArgs([]string{"nope"}, "original", 60), "nope"},
		{"ttl low", signArgs([]string{priv}, "original", 59), "ttl_s"},
		{"ttl high", signArgs([]string{priv}, "original", 86401), "ttl_s"},
		{"bad size", signArgs([]string{priv}, "huge", 60), "size"},
		{"no size", signArgs([]string{priv}, "", 60), "size"},
		{"unknown id", signArgs([]string{priv, unknown}, "original", 60), unknown},
		{"public id", signArgs([]string{pub}, "original", 60), pub},
		{"non-image copy", signArgs([]string{priv, doc}, "thumbnail", 60), doc},
		{"slash in filename", map[string]any{"ids": []string{priv}, "size": "original", "ttl_s": 60, "filename": "a/b"}, "filename"},
		{"long filename", map[string]any{"ids": []string{priv}, "size": "original", "ttl_s": 60, "filename": strings.Repeat("x", 201)}, "filename"},
		{"unknown field", map[string]any{"ids": []string{priv}, "size": "original", "ttl_s": 60, "extra": 1}, ""},
	} {
		resp := r.call(t, sdk.FnMediaSign, c.args)
		if resp.OK || resp.Error.Code != sdk.ErrInvalidArgument || !strings.Contains(resp.Error.Message, c.want) {
			t.Errorf("%s: %+v, want invalid_argument naming %q", c.name, resp, c.want)
		}
	}
	if len(r.audits) != 0 {
		t.Errorf("a refused call was audited: %q", r.audits)
	}
}

func TestMediaSignNeedsGrant(t *testing.T) {
	r := newMediaRig(t, sdk.PermMediaRead)
	resp := r.call(t, sdk.FnMediaSign, signArgs([]string{r.priv.ID.String()}, "original", 60))
	if resp.OK || resp.Error.Code != sdk.ErrCapabilityDenied || resp.Error.Capability != sdk.PermMediaPrivate {
		t.Fatalf("no grant: %+v", resp)
	}
}

func TestMediaSignUnavailable(t *testing.T) {
	r := newMediaRig(t, sdk.PermMediaPrivate)
	r.api.svc.MediaLinks = nil
	resp := r.call(t, sdk.FnMediaSign, signArgs([]string{r.priv.ID.String()}, "original", 60))
	if resp.OK || resp.Error.Code != sdk.ErrUnavailable {
		t.Fatalf("no signer: %+v", resp)
	}
}

func TestMediaSignPhaseDenied(t *testing.T) {
	r := newMediaRig(t, sdk.PermMediaPrivate)
	in, err := jsonx.MarshalPinned(map[string]any{"fn": sdk.FnMediaSign, "args": signArgs([]string{r.priv.ID.String()}, "original", 60)})
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{sdk.RunPhaseFetch, sdk.RunPhaseTransform} {
		ctx := WithRun(context.Background(), RunCtx{RunID: uuid.New(), Plugin: "a", Name: "x", Phase: phase})
		var resp sdk.CallResponse
		if err := jsonx.UnmarshalPinned(r.api.Call(ctx, "a", in), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.OK || resp.Error.Code != sdk.ErrPhaseDenied {
			t.Errorf("%s phase: %+v, want phase_denied", phase, resp)
		}
	}
}

type bundleSink struct{ got []*media.Bundle }

func (s *bundleSink) Create(_ context.Context, b *media.Bundle) error {
	s.got = append(s.got, b)
	return nil
}

func bundleArgs(ids []string, size string, ttl int) map[string]any {
	return map[string]any{"ids": ids, "size": size, "ttl_s": ttl, "name": "photos.zip"}
}

func newBundleRig(t *testing.T, grants ...string) (*mediaRig, *bundleSink) {
	t.Helper()
	r := newMediaRig(t, grants...)
	sink := &bundleSink{}
	r.api.svc.MediaBundles = sink
	return r, sink
}

func TestMediaBundleMints(t *testing.T) {
	r, sink := newBundleRig(t, sdk.PermMediaPrivate)
	ids := []string{r.privDoc.ID.String(), r.priv.ID.String()}
	resp := r.call(t, sdk.FnMediaBundle, bundleArgs(ids, "original", 3600))
	if !resp.OK {
		t.Fatalf("bundle: %+v", resp.Error)
	}
	var out sdk.MediaBundle
	if err := jsonx.UnmarshalPinned(resp.Result, &out); err != nil || len(out.Parts) != 1 {
		t.Fatalf("result = %+v (%v)", out, err)
	}
	if len(sink.got) != 1 {
		t.Fatalf("stored %d bundles", len(sink.got))
	}
	b := sink.got[0]
	if b.Plugin != "a" || b.Size != "original" || b.Name != "photos.zip" || len(b.Parts) != 1 || len(b.Parts[0].Entries) != 2 {
		t.Fatalf("stored bundle = %+v", b)
	}
	if out.Parts[0].Bytes != b.Parts[0].Bytes || out.Parts[0].Bytes < r.priv.FileSize+r.privDoc.FileSize {
		t.Errorf("part bytes = %d, stored %d", out.Parts[0].Bytes, b.Parts[0].Bytes)
	}
	const prefix = "https://example.test" + pmlink.Prefix
	if !strings.HasPrefix(out.Parts[0].URL, prefix) || strings.Contains(out.Parts[0].URL, ids[0]) {
		t.Fatalf("url = %q", out.Parts[0].URL)
	}
	c, ok := pmlink.New(mediaLinkSecret).Verify(strings.TrimPrefix(out.Parts[0].URL, prefix), time.Now())
	if !ok || c.Kind != pmlink.KindBundle || c.ID != b.ID || c.Part != 0 || !c.Exp.Equal(b.ExpiresAt) {
		t.Errorf("token verifies to %+v %v", c, ok)
	}
	if len(r.audits) != 1 || r.audits[0] != "a media.bundle "+b.ID.String() {
		t.Errorf("audits = %q", r.audits)
	}
}

func TestMediaBundleSplitsIntoParts(t *testing.T) {
	r, sink := newBundleRig(t, sdk.PermMediaPrivate)
	old := media.MaxPartBytes
	t.Cleanup(func() { media.MaxPartBytes = old })
	one, err := media.PlanParts([]media.BundleEntry{{Name: "p.png", Size: 100}})
	if err != nil {
		t.Fatal(err)
	}
	media.MaxPartBytes = one[0].Bytes + 10 // the larger file fills a part
	resp := r.call(t, sdk.FnMediaBundle, bundleArgs([]string{r.privDoc.ID.String(), r.priv.ID.String()}, "original", 60))
	if !resp.OK {
		t.Fatalf("bundle: %+v", resp.Error)
	}
	var out sdk.MediaBundle
	if err := jsonx.UnmarshalPinned(resp.Result, &out); err != nil || len(out.Parts) != 2 || len(sink.got[0].Parts) != 2 {
		t.Fatalf("result = %+v (%v)", out, err)
	}
	if out.Parts[0].URL == out.Parts[1].URL {
		t.Error("parts share one URL")
	}
}

func TestMediaBundleRefusals(t *testing.T) {
	r, sink := newBundleRig(t, sdk.PermMediaPrivate)
	priv, doc, pub := r.priv.ID.String(), r.privDoc.ID.String(), r.pub.ID.String()
	unknown := uuid.NewString()
	many := make([]string, sdk.MaxMediaBundleIDs+1)
	for i := range many {
		many[i] = uuid.NewString()
	}
	named := func(name string) map[string]any {
		a := bundleArgs([]string{priv}, "original", 60)
		a["name"] = name
		return a
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"no ids", bundleArgs(nil, "original", 60), "ids"},
		{"too many", bundleArgs(many, "original", 60), "ids"},
		{"duplicate", bundleArgs([]string{priv, priv}, "original", 60), priv},
		{"ttl low", bundleArgs([]string{priv}, "original", 59), "ttl_s"},
		{"ttl high", bundleArgs([]string{priv}, "original", 86401), "ttl_s"},
		{"bad size", bundleArgs([]string{priv}, "huge", 60), "size"},
		{"unknown id", bundleArgs([]string{priv, unknown}, "original", 60), unknown},
		{"public id", bundleArgs([]string{pub}, "original", 60), pub},
		{"non-image copy", bundleArgs([]string{doc}, "medium", 60), doc},
		{"no name", named(""), "name"},
		{"slash in name", named("a/b.zip"), "name"},
		{"quote in name", named(`a".zip`), "name"},
	} {
		resp := r.call(t, sdk.FnMediaBundle, c.args)
		if resp.OK || resp.Error.Code != sdk.ErrInvalidArgument || !strings.Contains(resp.Error.Message, c.want) {
			t.Errorf("%s: %+v, want invalid_argument naming %q", c.name, resp, c.want)
		}
	}
	if len(sink.got) != 0 || len(r.audits) != 0 {
		t.Errorf("a refused call stored %d bundles, %d audits", len(sink.got), len(r.audits))
	}
}

func TestMediaBundleEntryTooLarge(t *testing.T) {
	r, sink := newBundleRig(t, sdk.PermMediaPrivate)
	old := media.MaxPartBytes
	t.Cleanup(func() { media.MaxPartBytes = old })
	media.MaxPartBytes = 150 // an archive of one entry weighs more
	resp := r.call(t, sdk.FnMediaBundle, bundleArgs([]string{r.priv.ID.String()}, "original", 60))
	if resp.OK || resp.Error.Code != sdk.ErrInvalidArgument || !strings.Contains(resp.Error.Message, r.priv.ID.String()) {
		t.Fatalf("too large: %+v", resp)
	}
	if len(sink.got) != 0 {
		t.Error("a bundle was stored")
	}
}

func TestMediaBundleRateLimit(t *testing.T) {
	r, _ := newBundleRig(t, sdk.PermMediaPrivate)
	args := bundleArgs([]string{r.priv.ID.String()}, "original", 60)
	for i := 1; i <= 60; i++ {
		if resp := r.call(t, sdk.FnMediaBundle, args); !resp.OK {
			t.Fatalf("mint %d: %+v", i, resp.Error)
		}
	}
	if resp := r.call(t, sdk.FnMediaBundle, args); resp.OK || resp.Error.Code != sdk.ErrRateLimited {
		t.Fatalf("mint 61: %+v, want rate_limited", resp)
	}
	// media.sign has no mint limit.
	if resp := r.call(t, sdk.FnMediaSign, signArgs([]string{r.priv.ID.String()}, "original", 60)); !resp.OK {
		t.Errorf("sign after bundle limit: %+v", resp.Error)
	}
}

func TestMediaBundleGrantAndAvailability(t *testing.T) {
	r, _ := newBundleRig(t, sdk.PermMediaRead)
	args := bundleArgs([]string{r.priv.ID.String()}, "original", 60)
	if resp := r.call(t, sdk.FnMediaBundle, args); resp.OK || resp.Error.Code != sdk.ErrCapabilityDenied || resp.Error.Capability != sdk.PermMediaPrivate {
		t.Fatalf("no grant: %+v", resp)
	}
	r, _ = newBundleRig(t, sdk.PermMediaPrivate)
	r.api.svc.MediaBundles = nil
	if resp := r.call(t, sdk.FnMediaBundle, args); resp.OK || resp.Error.Code != sdk.ErrUnavailable {
		t.Fatalf("no store: %+v", resp)
	}
}

func TestMediaBundlePhaseDenied(t *testing.T) {
	r, _ := newBundleRig(t, sdk.PermMediaPrivate)
	in, err := jsonx.MarshalPinned(map[string]any{"fn": sdk.FnMediaBundle, "args": bundleArgs([]string{r.priv.ID.String()}, "original", 60)})
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{sdk.RunPhaseFetch, sdk.RunPhaseTransform} {
		ctx := WithRun(context.Background(), RunCtx{RunID: uuid.New(), Plugin: "a", Name: "x", Phase: phase})
		var resp sdk.CallResponse
		if err := jsonx.UnmarshalPinned(r.api.Call(ctx, "a", in), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.OK || resp.Error.Code != sdk.ErrPhaseDenied {
			t.Errorf("%s phase: %+v, want phase_denied", phase, resp)
		}
	}
}
