//go:build integration

package media

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestListExcludeMimes(t *testing.T) {
	repo := scratchMediaRepo(t)
	bg := context.Background()
	for _, mime := range []string{"image/png", "image/heic", "image/heif", "image/avif"} {
		m := &Media{ID: uuid.New(), Filename: "a", OriginalFilename: "a", MimeType: mime,
			StorageProvider: "local", StoragePath: "k/" + uuid.NewString(), Folder: "/"}
		if err := repo.Create(bg, m); err != nil {
			t.Fatal(err)
		}
	}
	res, err := repo.List(bg, &ListMediaFilter{MimeType: "image/", ExcludeMimes: NotEmbeddableImageMIMEs}, 50, 0)
	if err != nil || res.Total != 2 {
		t.Fatalf("filtered list = %+v %v", res, err)
	}
	for _, it := range res.Items {
		if it.MimeType != "image/png" && it.MimeType != "image/avif" {
			t.Fatalf("unexpected %s in filtered list", it.MimeType)
		}
	}
}

func TestRebuildSourceIncludesAVIF(t *testing.T) {
	repo := scratchMediaRepo(t)
	bg := context.Background()
	ids := map[string]uuid.UUID{}
	for _, mime := range []string{"image/png", "image/avif", "image/heic"} {
		m := &Media{ID: uuid.New(), Filename: "a", OriginalFilename: "a", MimeType: mime,
			StorageProvider: "local", StoragePath: "k/" + uuid.NewString(), Folder: "/"}
		if err := repo.Create(bg, m); err != nil {
			t.Fatal(err)
		}
		ids[mime] = m.ID
	}
	if n, err := repo.CountImages(bg); err != nil || n != 2 {
		t.Fatalf("CountImages = %d %v, want 2", n, err)
	}
	items, err := repo.ListImagesAfter(bg, uuid.Nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	var gotAVIF, gotHEIC bool
	for _, it := range items {
		gotAVIF = gotAVIF || it.ID == ids["image/avif"]
		gotHEIC = gotHEIC || it.ID == ids["image/heic"]
	}
	if !gotAVIF || gotHEIC {
		t.Fatalf("ListImagesAfter avif=%v heic=%v", gotAVIF, gotHEIC)
	}
}
