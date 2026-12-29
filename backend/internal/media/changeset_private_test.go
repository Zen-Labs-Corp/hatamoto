package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func stageAudio(t *testing.T, svc *Service) (string, []byte) {
	t.Helper()
	data := audioBytes("ID3\x03\x00\x00\x00\x00\x00\x00")
	key, err := svc.StageBlob(context.Background(), uuid.New(), bytes.NewReader(data), "ep.mp3")
	if err != nil {
		t.Fatal(err)
	}
	return key, data
}

func TestPrepareAttachPrivateStoresOnlyPrivately(t *testing.T) {
	svc, _, uploads, priv := newPrivateService(t)
	ctx := context.Background()
	key, data := stageAudio(t, svc)
	m, err := svc.prepareAttach(ctx, MediaOp{StagedKey: key, Filename: "ep.mp3", Origin: "plug", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private || m.PublicURL != nil || m.MimeType != "audio/mpeg" || m.FileSize != int64(len(data)) {
		t.Fatalf("row = private %v url %v mime %s size %d", m.Private, m.PublicURL, m.MimeType, m.FileSize)
	}
	if _, err := os.Stat(filepath.Join(priv, filepath.FromSlash(m.StoragePath))); err != nil {
		t.Errorf("bytes are not in the private root: %v", err)
	}
	for _, f := range filesUnder(t, uploads) {
		if filepath.Base(f) == filepath.Base(m.StoragePath) {
			t.Errorf("a public copy of the private file exists: %s", f)
		}
	}
	svc.RemoveFiles(ctx, m)
	if got := filesUnder(t, priv); len(got) != 0 {
		t.Errorf("RemoveFiles left %v in the private root", got)
	}
}

func TestPrepareAttachPrivateFolderImpliesPrivate(t *testing.T) {
	svc, repo, _, priv := newPrivateService(t)
	ctx := context.Background()
	if err := repo.SetFolderPrivate(ctx, "/Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	key, _ := stageAudio(t, svc)
	m, err := svc.prepareAttach(ctx, MediaOp{StagedKey: key, Filename: "ep.mp3", Origin: "plug", Folder: "Secret"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private || m.PublicURL != nil || m.Folder != "/Secret" {
		t.Fatalf("row = private %v url %v folder %q", m.Private, m.PublicURL, m.Folder)
	}
	if len(filesUnder(t, priv)) != 1 {
		t.Errorf("private root holds %v", filesUnder(t, priv))
	}
}

func TestPrepareAttachPrivateUnavailable(t *testing.T) {
	svc := newTestService(t, Config{})
	key, _ := stageAudio(t, svc)
	_, err := svc.prepareAttach(context.Background(), MediaOp{StagedKey: key, Filename: "ep.mp3", Origin: "plug", Private: true})
	if !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("err = %v, want ErrPrivateUnavailable", err)
	}
	if got := filesUnder(t, svc.uploadRoot()); len(got) != 1 {
		t.Errorf("only the staged file may exist, got %v", got)
	}
}

func TestPrepareAttachPrivateSkipsPublicQuota(t *testing.T) {
	base := t.TempDir()
	svc := NewService(&privRepo{}, Config{UploadDir: filepath.Join(base, "u"), BaseURL: "/media", MaxSizeMB: 10, MaxTotalBytes: 1 << 20, PrivateDir: filepath.Join(base, "p")}, nil)
	key, _ := stageAudio(t, svc)
	if err := os.WriteFile(filepath.Join(svc.uploadRoot(), "filler"), make([]byte, 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.prepareAttach(context.Background(), MediaOp{StagedKey: key, Filename: "ep.mp3", Origin: "plug", Private: true}); err != nil {
		t.Fatalf("a private attach is measured against the public quota: %v", err)
	}
}
