package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestReplaceAVIFKeepsAddressSwapsCopies(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	old := uploadTest(t, svc, "hero.avif", avifBytes(t, 400, 300))

	fresh := avifBytes(t, 1100, 700)
	got, err := replaceTest(svc, old, "new.avif", fresh)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != old.ID || got.StoragePath != old.StoragePath {
		t.Errorf("identity changed: %+v vs %+v", got, old)
	}
	if !bytes.Equal(readStored(t, svc, old.StoragePath), fresh) {
		t.Error("the new bytes are not served at the same path")
	}
	if *got.Width != 1100 || *got.Height != 700 {
		t.Errorf("dimensions %dx%d", *got.Width, *got.Height)
	}
	if large := variantBy(got, "large", ""); large == nil || !strings.HasSuffix(large.Path, ".avif") {
		t.Errorf("no AVIF large copy: %+v", got.Variants)
	}
}

func TestReplaceAVIFFailureLeavesOldIntact(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	orig := avifBytes(t, 400, 300)
	m := uploadTest(t, svc, "hero.avif", orig)
	variants := len(m.Variants)

	real := createUpload
	createUpload = func(p string) (io.WriteCloser, error) {
		if strings.Contains(p, "replace-") {
			return nil, errors.New("disk full")
		}
		return real(p)
	}
	t.Cleanup(func() { createUpload = real })

	if _, err := replaceTest(svc, m, "hero.avif", avifBytes(t, 64, 64)); !errors.Is(err, ErrStorageFailed) {
		t.Fatalf("err = %v", err)
	}
	if !bytes.Equal(readStored(t, svc, m.StoragePath), orig) {
		t.Error("the old file was damaged")
	}
	stored, _ := svc.repo.GetByID(context.Background(), m.ID)
	if stored.FileSize != int64(len(orig)) || len(stored.Variants) != variants {
		t.Errorf("row changed: %+v", stored)
	}
}

func TestReplaceAVIFKindMismatch(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	avif := uploadTest(t, svc, "a.avif", avifBytes(t, 64, 64))
	if _, err := replaceTest(svc, avif, "x.png", pngBytes(t, 8, 8)); !errors.Is(err, ErrReplaceKind) {
		t.Errorf("AVIF item replaced by PNG: err = %v", err)
	}
	png := uploadTest(t, svc, "p.png", pngBytes(t, 8, 8))
	if _, err := replaceTest(svc, png, "x.avif", avifBytes(t, 64, 64)); !errors.Is(err, ErrReplaceKind) {
		t.Errorf("PNG item replaced by AVIF: err = %v", err)
	}
}

func TestStageAndAttachAVIF(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	ctx := context.Background()
	key, err := svc.StageBlob(ctx, uuid.New(), bytes.NewReader(avifBytes(t, 1100, 700)), "pic.avif")
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.prepareAttach(ctx, MediaOp{StagedKey: key, Filename: "pic.avif", Origin: "plug"})
	if err != nil {
		t.Fatal(err)
	}
	if m.MimeType != "image/avif" || len(m.Variants) == 0 {
		t.Errorf("unexpected record: %+v", m)
	}
	bad := append(avifHead(), make([]byte, 64)...)
	if _, err := svc.StageBlob(ctx, uuid.New(), bytes.NewReader(bad), "bad.avif"); !errors.Is(err, ErrInvalidFile) {
		t.Errorf("bad AVIF staged: err = %v", err)
	}
}

func TestRegenerateVariantsAVIF(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	ctx := context.Background()
	data := avifBytes(t, 1100, 700)
	m := uploadTest(t, svc, "hero.avif", data)
	large := variantBy(m, "large", "")
	if large == nil {
		t.Fatalf("no large copy: %+v", m.Variants)
	}
	if err := os.Remove(filepath.Join(svc.config.UploadDir, large.Path)); err != nil {
		t.Fatal(err)
	}

	got, err := svc.RegenerateVariants(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	again := variantBy(got, "large", "")
	if again == nil {
		t.Fatalf("no large copy after regenerate: %+v", got.Variants)
	}
	if _, err := os.Stat(filepath.Join(svc.config.UploadDir, again.Path)); err != nil {
		t.Errorf("rebuilt copy missing: %v", err)
	}
	if !bytes.Equal(readStored(t, svc, m.StoragePath), data) {
		t.Error("original modified")
	}
}
