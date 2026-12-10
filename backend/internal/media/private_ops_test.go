package media

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func privateImage(t *testing.T) (*Service, *privRepo, string, string, *Media) {
	t.Helper()
	svc, repo, uploads, priv := newPrivateService(t)
	m := uploadInto(t, svc, "Secret")
	if _, err := svc.SetFolderPrivate(context.Background(), "Secret", true, nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	return svc, repo, uploads, priv, repo.items[m.ID]
}

func TestRegenerateVariantsOfPrivateImageStaysPrivate(t *testing.T) {
	svc, repo, uploads, priv, m := privateImage(t)
	bg := context.Background()
	// Drop the copies so the rebuild has to write them again.
	for _, v := range m.Variants {
		if err := svc.priv.Delete(bg, v.Path); err != nil {
			t.Fatal(err)
		}
	}
	got, err := svc.RegenerateVariants(bg, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Private || len(got.Variants) == 0 {
		t.Fatalf("after rebuild = private %v variants %d", got.Private, len(got.Variants))
	}
	for _, v := range got.Variants {
		if v.URL != "" {
			t.Errorf("variant %s has URL %q", v.Size, v.URL)
		}
	}
	if n := len(filesUnder(t, priv)); n != 1+len(got.Variants) {
		t.Fatalf("private dir holds %v", filesUnder(t, priv))
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
	if !repo.items[m.ID].Private {
		t.Fatal("row lost its private flag")
	}
}

func TestRemoveStaleDeletesFromThePrivateStore(t *testing.T) {
	svc, _, _, priv, m := privateImage(t)
	bg := context.Background()
	// A rebuild that makes fewer copies leaves the old ones stale.
	stale := m.Variants[0].Path
	svc.staleMu.Lock()
	svc.stale = append(svc.stale, staleBlob{key: stale, private: true})
	svc.staleMu.Unlock()
	before := len(filesUnder(t, priv))
	svc.RemoveStale(bg)
	if after := len(filesUnder(t, priv)); after != before-1 {
		t.Fatalf("private files %d -> %d", before, after)
	}
}

func TestReplaceOfPrivateFileStaysPrivate(t *testing.T) {
	svc, repo, uploads, priv, m := privateImage(t)
	data := pngBytes(t, 1200, 700)
	got, err := svc.Replace(context.Background(), m.ID, bytes.NewReader(data), "b.png", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if got.FileSize != int64(len(data)) || !got.Private || got.PublicURL != nil {
		t.Fatalf("after replace = size %d private %v url %v", got.FileSize, got.Private, got.PublicURL)
	}
	for _, v := range got.Variants {
		if v.URL != "" {
			t.Errorf("variant %s has URL %q", v.Size, v.URL)
		}
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
	if n := len(filesUnder(t, priv)); n != 1+len(got.Variants) {
		t.Fatalf("private dir holds %v", filesUnder(t, priv))
	}
	if !repo.items[m.ID].Private {
		t.Fatal("row lost its private flag")
	}
}

func TestReplaceOfPrivateFileOnObjectStorage(t *testing.T) {
	svc, repo, fake := s3PrivateService(t)
	m := uploadInto(t, svc, "Secret")
	if _, err := svc.SetFolderPrivate(context.Background(), "Secret", true, nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	data := pngBytes(t, 1200, 700)
	got, err := svc.Replace(context.Background(), m.ID, bytes.NewReader(data), "b.png", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if countPrefix(fake, "media/") != 0 || countPrefix(fake, "media-private/") != 1+len(got.Variants) {
		t.Fatalf("objects: public %d private %d", countPrefix(fake, "media/"), countPrefix(fake, "media-private/"))
	}
	if !repo.items[m.ID].Private {
		t.Fatal("row lost its private flag")
	}
}

func TestDeleteOfPrivateFileRemovesPrivateBlobs(t *testing.T) {
	svc, _, uploads, priv, m := privateImage(t)
	if n := len(filesUnder(t, priv)); n == 0 {
		t.Fatal("no private files to delete")
	}
	if err := svc.Delete(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	if left := filesUnder(t, priv); len(left) != 0 {
		t.Fatalf("private dir holds %v", left)
	}
	if left := filesUnder(t, uploads); len(left) != 0 {
		t.Fatalf("public dir holds %v", left)
	}
}

func TestMediaKeysLeavesOutPrivateRows(t *testing.T) {
	pub := &Media{StoragePath: "a/pub.png", Variants: []ImageVariant{{Path: "a/pub_medium.png"}}}
	priv := &Media{StoragePath: "a/priv.png", Private: true, Variants: []ImageVariant{{Path: "a/priv_medium.png"}}}
	got := MediaKeys([]*Media{pub, priv})
	if len(got) != 2 || got[0] != "a/pub.png" || got[1] != "a/pub_medium.png" {
		t.Fatalf("MediaKeys = %v", got)
	}
	if n := len(allKeys([]*Media{pub, priv})); n != 4 {
		t.Fatalf("allKeys = %d keys", n)
	}
}
