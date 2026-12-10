package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

type fakeAccessGetter struct {
	acc entity.Access
	err error
}

func (f fakeAccessGetter) Get(context.Context, uuid.UUID) (entity.Access, error) { return f.acc, f.err }

func viewMedia() *media.Media {
	u := "/media/2026/a.png"
	return &media.Media{
		ID: uuid.New(), Filename: "a.png", OriginalFilename: "a.png", MimeType: "image/png",
		StoragePath: "2026/a.png", PublicURL: &u,
		Variants: []media.ImageVariant{{Size: "small", Path: "2026/a_small.png", URL: "/media/2026/a_small.png"}},
	}
}

func TestMediaViewGatedHidesLocation(t *testing.T) {
	m := viewMedia()
	for name, g := range map[string]fakeAccessGetter{
		"members": {acc: entity.Access{Level: entity.LevelMembers}},
		"tiers":   {acc: entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold"}}},
		"error":   {err: errors.New("db down")},
	} {
		raw, err := jsonx.Marshal(mediaView(context.Background(), g, m))
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		for _, leak := range []string{"public_url", "storage_path", "variants", "/media/", "a_small"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s: %q leaks in %s", name, leak, out)
			}
		}
		if !strings.Contains(out, `"access":{"level":`) {
			t.Errorf("%s: no access in %s", name, out)
		}
	}
	raw, _ := jsonx.Marshal(mediaView(context.Background(), fakeAccessGetter{acc: entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold"}}}, m))
	if !strings.Contains(string(raw), `"access":{"level":"tiers","tiers":["gold"]}`) {
		t.Errorf("tiers missing: %s", raw)
	}
}

func TestMediaViewPublicUnchanged(t *testing.T) {
	m := viewMedia()
	want, _ := jsonx.Marshal(m)
	got, _ := jsonx.Marshal(mediaView(context.Background(), fakeAccessGetter{acc: entity.Access{Level: entity.LevelPublic}}, m))
	if string(got) != string(want) {
		t.Errorf("public item changed:\n got %s\nwant %s", got, want)
	}
}
