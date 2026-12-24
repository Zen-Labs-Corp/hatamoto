package pluginhost

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/sdk"
)

// pagedMediaRepo answers List the way a database does: in a stable order,
// honouring limit and offset.
type pagedMediaRepo struct{ *mediaFakeRepo }

func (r pagedMediaRepo) List(ctx context.Context, f *media.ListMediaFilter, limit, offset int) (*media.PagedResult, error) {
	all, _ := r.mediaFakeRepo.List(ctx, f, 0, 0)
	sort.Slice(all.Items, func(i, j int) bool { return all.Items[i].Filename < all.Items[j].Filename })
	return &media.PagedResult{Items: all.Items[min(offset, len(all.Items)):min(offset+limit, len(all.Items))], Total: all.Total}, nil
}

// A plugin that pages by the size of each answer must see every row once:
// the service and the host function clamp a page to the same size.
func TestMediaListPagesThroughEveryItem(t *testing.T) {
	const total = 250
	rows := map[uuid.UUID]*media.Media{}
	for i := range total {
		m := &media.Media{ID: uuid.New(), Filename: fmt.Sprintf("f%03d.png", i), OriginalFilename: "f.png", MimeType: "image/png", StoragePath: fmt.Sprintf("k/f%03d.png", i)}
		rows[m.ID] = m
	}
	svc := Services{Media: media.NewService(pagedMediaRepo{&mediaFakeRepo{rows: rows}}, media.Config{UploadDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))}
	g := NewGrantStore(nil)
	if err := g.Set(context.Background(), "a", []string{sdk.PermMediaRead}); err != nil {
		t.Fatal(err)
	}
	api := NewAPI(svc, g, func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p}, p == "a" }, nil)

	for _, ask := range []int{0, 150, 200, 500} {
		seen := map[string]bool{}
		for offset, pages := 0, 0; offset < total; pages++ {
			resp := sealCall(t, api, "a", sdk.FnMediaList, map[string]any{"limit": ask, "offset": offset})
			if !resp.OK {
				t.Fatalf("limit %d offset %d: %+v", ask, offset, resp.Error)
			}
			var res mediaListResult
			if err := jsonx.UnmarshalPinned(resp.Result, &res); err != nil {
				t.Fatal(err)
			}
			if want := min(media.ClampListLimit(ask), total-offset); len(res.Items) != want {
				t.Fatalf("limit %d offset %d: %d items, want %d", ask, offset, len(res.Items), want)
			}
			for _, it := range res.Items {
				seen[it.ID] = true
			}
			offset += len(res.Items)
			if pages > total {
				t.Fatal("paging does not end")
			}
		}
		if len(seen) != total {
			t.Errorf("limit %d: saw %d distinct items, want %d", ask, len(seen), total)
		}
	}
}
