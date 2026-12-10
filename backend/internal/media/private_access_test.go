package media

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPrivateObjectSizes(t *testing.T) {
	svc, _, _, _ := newPrivateService(t)
	img := &Media{Private: true, MimeType: "image/png", StoragePath: "d/o.png", Variants: []ImageVariant{
		{Size: "thumbnail", Path: "d/o_thumbnail.png"},
		{Size: "medium", Path: "d/o_medium.webp", Format: "image/webp"},
		{Size: "medium", Path: "d/o_medium.png"},
	}}
	gif := &Media{Private: true, MimeType: "image/gif", StoragePath: "d/g.gif"}
	pdf := &Media{Private: true, MimeType: "application/pdf", StoragePath: "d/p.pdf"}
	pub := &Media{MimeType: "image/png", StoragePath: "d/pub.png"}
	for _, tc := range []struct {
		name string
		m    *Media
		size string
		key  string
		err  error
	}{
		{"original", img, "original", "d/o.png", nil},
		{"thumbnail", img, "thumbnail", "d/o_thumbnail.png", nil},
		{"original-format medium", img, "medium", "d/o_medium.png", nil},
		{"missing large falls back", img, "large", "d/o.png", nil},
		{"gif falls back", gif, "thumbnail", "d/g.gif", nil},
		{"gif original", gif, "original", "d/g.gif", nil},
		{"pdf original", pdf, "original", "d/p.pdf", nil},
		{"pdf thumbnail refused", pdf, "thumbnail", "", ErrSizeNotAvailable},
		{"unknown size", img, "huge", "", ErrSizeNotAvailable},
		{"empty size", img, "", "", ErrSizeNotAvailable},
		{"public refused", pub, "original", "", ErrNotPrivate},
	} {
		st, key, err := svc.PrivateObject(tc.m, tc.size)
		if !errors.Is(err, tc.err) || key != tc.key || (err == nil && st == nil) {
			t.Errorf("%s: PrivateObject = %v, %q, %v; want %q, %v", tc.name, st, key, err, tc.key, tc.err)
		}
	}
	if svc.PrivateStore() == nil {
		t.Error("PrivateStore is nil with private storage configured")
	}
	plain := NewService(&privRepo{}, Config{UploadDir: t.TempDir(), BaseURL: "/media"}, quiet())
	if plain.PrivateStore() != nil {
		t.Error("PrivateStore is set without private storage")
	}
	if _, _, err := plain.PrivateObject(img, "original"); !errors.Is(err, ErrPrivateUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
}

// usageRepo answers Usage from a fixed table keyed by the file stem.
type usageRepo struct {
	privRepo
	uses map[string][]Usage
	asks int
}

func (r *usageRepo) Usage(_ context.Context, stem string) ([]Usage, error) {
	r.asks++
	return r.uses[stem], nil
}

func TestFolderUsageDedupsAndStops(t *testing.T) {
	page1, page2, page3 := uuid.New(), uuid.New(), uuid.New()
	repo := &usageRepo{uses: map[string][]Usage{}}
	svc := NewService(repo, Config{UploadDir: t.TempDir(), BaseURL: "/media"}, quiet())
	add := func(stem string, private bool, uses ...Usage) {
		m := &Media{ID: uuid.New(), Filename: stem + ".png", Folder: "/Gallery", Private: private}
		if repo.items == nil {
			repo.items = map[uuid.UUID]*Media{}
		}
		repo.items[m.ID] = m
		repo.uses[stem] = uses
	}
	add("a", false, Usage{Kind: "entity", ID: page1, Name: "One"}, Usage{Kind: "site", Name: "Site logo"})
	add("b", true, Usage{Kind: "entity", ID: page1, Name: "One"}, Usage{Kind: "entity", ID: page2, Name: "Two"})
	add("c", false, Usage{Kind: "entity", ID: page3, Name: "Three"}, Usage{Kind: "site", Name: "Site favicon"})
	other := &Media{ID: uuid.New(), Filename: "z.png", Folder: "/Other"}
	repo.items[other.ID] = other
	repo.uses["z"] = []Usage{{Kind: "entity", ID: uuid.New(), Name: "Elsewhere"}}

	all, files, err := svc.FolderUsage(context.Background(), "gallery", 100)
	if err != nil || files != 3 {
		t.Fatalf("files = %d, err %v", files, err)
	}
	names := map[string]int{}
	for _, u := range all {
		names[u.Name]++
	}
	if len(all) != 5 || names["One"] != 1 || names["Elsewhere"] != 0 {
		t.Fatalf("usage = %+v", all)
	}
	few, files, err := svc.FolderUsage(context.Background(), "Gallery", 2)
	if err != nil || len(few) != 2 || files != 3 {
		t.Fatalf("limited = %+v files %d err %v", few, files, err)
	}
}
