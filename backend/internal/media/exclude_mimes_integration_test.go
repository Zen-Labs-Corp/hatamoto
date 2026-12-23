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
	if err != nil || res.Total != 1 || res.Items[0].MimeType != "image/png" {
		t.Fatalf("filtered list = %+v %v", res, err)
	}
}
