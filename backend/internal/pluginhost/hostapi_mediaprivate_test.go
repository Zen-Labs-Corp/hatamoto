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
