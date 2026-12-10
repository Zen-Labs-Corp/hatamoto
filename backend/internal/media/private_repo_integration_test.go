//go:build integration

package media

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestPrivateRepoHidesAndRoundTrips(t *testing.T) {
	repo := scratchMediaRepo(t)
	bg := context.Background()
	mk := func(folder string, private bool) *Media {
		m := &Media{ID: uuid.New(), Filename: "a.png", OriginalFilename: "a.png", MimeType: "image/png",
			StorageProvider: "local", StoragePath: "k/" + uuid.NewString(), Folder: folder, Private: private}
		if err := repo.Create(bg, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	pub := mk("/", false)
	priv := mk("/Secret", true)

	res, err := repo.List(bg, &ListMediaFilter{}, 50, 0)
	if err != nil || res.Total != 1 || res.Items[0].ID != pub.ID {
		t.Fatalf("default list = %+v %v", res, err)
	}
	if res, err = repo.List(bg, nil, 50, 0); err != nil || res.Total != 1 {
		t.Fatalf("nil filter list = %+v %v", res, err)
	}
	res, err = repo.List(bg, &ListMediaFilter{IncludePrivate: true}, 50, 0)
	if err != nil || res.Total != 2 {
		t.Fatalf("opt-in list = %+v %v", res, err)
	}
	got, err := repo.GetByID(bg, priv.ID)
	if err != nil || !got.Private {
		t.Fatalf("GetByID private = %+v %v", got, err)
	}

	// An empty private folder is still a folder.
	if err := repo.SetFolderPrivate(bg, "/Empty", true, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.FolderPrivate(bg, "empty"); err != nil || !ok {
		t.Fatalf("FolderPrivate(empty) = %v %v", ok, err)
	}
	if ok, err := repo.FolderPrivate(bg, "/Nope"); err != nil || ok {
		t.Fatalf("FolderPrivate(Nope) = %v %v", ok, err)
	}
	fs, err := repo.Folders(bg)
	if err != nil {
		t.Fatal(err)
	}
	var sawEmpty bool
	for _, f := range fs {
		if f.Name == "/Empty" {
			sawEmpty = f.Private && f.Count == 0
		}
	}
	if !sawEmpty {
		t.Fatalf("Folders = %+v", fs)
	}

	ids, err := repo.FolderIDs(bg, "secret", true)
	if err != nil || len(ids) != 1 || ids[0] != priv.ID {
		t.Fatalf("FolderIDs = %v %v", ids, err)
	}

	// SetLocation moves a row back to the public side.
	url := "/media/new.png"
	priv.Private, priv.StoragePath, priv.PublicURL = false, "k/new.png", &url
	if err := repo.SetLocation(bg, priv); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.GetByID(bg, priv.ID)
	if got.Private || got.StoragePath != "k/new.png" || got.PublicURL == nil || *got.PublicURL != url {
		t.Fatalf("after SetLocation = %+v", got)
	}

	// ReferencedKeys leaves private rows out.
	priv.Private, priv.PublicURL = true, nil
	if err := repo.SetLocation(bg, priv); err != nil {
		t.Fatal(err)
	}
	keys, err := repo.ReferencedKeys(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keys["k/new.png"]; ok {
		t.Fatal("ReferencedKeys includes a private key")
	}
	if _, ok := keys[pub.StoragePath]; !ok {
		t.Fatal("ReferencedKeys misses a public key")
	}
	pk, err := repo.ReferencedPrivateKeys(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pk["k/new.png"]; !ok || len(pk) != 1 {
		t.Fatalf("ReferencedPrivateKeys = %v", pk)
	}
}
