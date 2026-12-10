package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func assertNoLocation(t *testing.T, stored, lat []byte) {
	t.Helper()
	if bytes.Contains(stored, lat) || bytes.Contains(stored, []byte("Amsterdam")) || bytes.Contains(stored, []byte("GPSLatitude")) {
		t.Error("location tags survived in the stored original")
	}
}

func TestUploadStripsLocationJPEG(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	in, lat := withJPEGMeta(t, jpegPhoto(t, 64, 48))
	m := uploadTest(t, svc, "photo.jpg", in)
	stored := readStored(t, svc, m.StoragePath)

	assertNoLocation(t, stored, lat)
	tiff := stored[bytes.Index(stored, []byte(jpegExifPrefix))+len(jpegExifPrefix):]
	if _, ok := exifTag(t, tiff, tagGPSIFD); ok {
		t.Error("GPS pointer still in IFD0")
	}
	if v, ok := exifTag(t, tiff, 0x0112); !ok || binary.LittleEndian.Uint16(v) != 6 {
		t.Errorf("orientation = %v %v", v, ok)
	}
	if v, _ := exifTag(t, tiff, 0x010f); string(v) != "TestCamera\x00" {
		t.Errorf("make = %q", v)
	}
	if !bytes.Equal(fromSOS(stored), fromSOS(in)) {
		t.Error("scan data changed")
	}
	if m.FileSize != int64(len(stored)) {
		t.Errorf("FileSize %d, stored %d", m.FileSize, len(stored))
	}
}

func TestUploadStripsLocationPNGWebP(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})

	pngIn, pngLat := pngWithMeta(t, false)
	m := uploadTest(t, svc, "a.png", pngIn)
	stored := readStored(t, svc, m.StoragePath)
	assertNoLocation(t, stored, pngLat)
	if m.FileSize != int64(len(stored)) || len(stored) != len(pngIn) {
		t.Errorf("png: FileSize %d, stored %d, upload %d", m.FileSize, len(stored), len(pngIn))
	}

	webpIn, image, webpLat := webpWithMeta(t)
	m = uploadTest(t, svc, "a.webp", webpIn)
	stored = readStored(t, svc, m.StoragePath)
	assertNoLocation(t, stored, webpLat)
	if !bytes.Contains(stored, image) {
		t.Error("webp image chunks changed")
	}
	if got := binary.LittleEndian.Uint32(stored[4:]); int(got) != len(stored)-8 {
		t.Errorf("RIFF size %d, want %d", got, len(stored)-8)
	}
	if m.FileSize != int64(len(stored)) {
		t.Errorf("webp: FileSize %d, stored %d", m.FileSize, len(stored))
	}
}

func TestUploadKeepsCleanFileBytes(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	for name, in := range map[string][]byte{"a.jpg": jpegPhoto(t, 40, 30), "a.png": pngBytes(t, 20, 10)} {
		m := uploadTest(t, svc, name, in)
		if !bytes.Equal(readStored(t, svc, m.StoragePath), in) || m.FileSize != int64(len(in)) {
			t.Errorf("%s: a clean file was not stored byte for byte", name)
		}
	}
}

func TestReplaceStripsLocation(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	old := uploadTest(t, svc, "photo.jpg", jpegPhoto(t, 40, 30))
	in, lat := withJPEGMeta(t, jpegPhoto(t, 64, 48))
	got, err := replaceTest(svc, old, "photo.jpg", in)
	if err != nil {
		t.Fatal(err)
	}
	stored := readStored(t, svc, old.StoragePath)
	assertNoLocation(t, stored, lat)
	if got.FileSize != int64(len(stored)) {
		t.Errorf("FileSize %d, stored %d", got.FileSize, len(stored))
	}
	if !bytes.Equal(fromSOS(stored), fromSOS(in)) {
		t.Error("scan data changed")
	}
}

func TestS3UploadStripsLocation(t *testing.T) {
	e := newS3Env(t)
	in, lat := withJPEGMeta(t, jpegPhoto(t, 64, 48))
	m, err := e.svc.Upload(context.Background(), nil, bytes.NewReader(in), "photo.jpg", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	obj, ok := e.fake.Objects()["site/"+m.StoragePath]
	if !ok {
		t.Fatal("original not in the bucket")
	}
	assertNoLocation(t, obj.Data, lat)
	if m.FileSize != int64(len(obj.Data)) {
		t.Errorf("FileSize %d, stored %d", m.FileSize, len(obj.Data))
	}
	sum := sha256.Sum256(obj.Data)
	if obj.Meta[metaSHA256] != hex.EncodeToString(sum[:]) {
		t.Errorf("sha256 metadata %q does not match the stored bytes", obj.Meta[metaSHA256])
	}
	e.assertClean(t)
}

func TestUploadPrivateKeepsLocation(t *testing.T) {
	svc, repo, uploads, priv := newPrivateService(t)
	if err := repo.SetFolderPrivate(context.Background(), "/vault", true, nil); err != nil {
		t.Fatal(err)
	}
	in, _ := withJPEGMeta(t, jpegPhoto(t, 64, 48))
	m, err := svc.UploadInFolder(context.Background(), nil, bytes.NewReader(in), "photo.jpg", "/vault", int64(len(in)))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private {
		t.Fatal("upload to a private folder is not private")
	}
	stored, err := os.ReadFile(filepath.Join(priv, m.StoragePath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, in) {
		t.Error("a private original was rewritten")
	}
	if got := filesUnder(t, uploads); len(got) != 0 {
		t.Errorf("public store holds %v", got)
	}
}

func TestIsPublicFollowsPrivate(t *testing.T) {
	if !isPublic(&Media{}) || isPublic(&Media{Private: true}) {
		t.Error("isPublic must be the negation of Private")
	}
}

// stageAttachStripped stages a GPS jpeg, attaches it and returns the stored
// original with the bytes that were staged.
func stageAttachStripped(t *testing.T, svc *Service) (m *Media, stored, in, lat []byte) {
	t.Helper()
	ctx := context.Background()
	in, lat = withJPEGMeta(t, jpegPhoto(t, 64, 48))
	key, err := svc.StageBlob(ctx, uuid.New(), bytes.NewReader(in), "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	m, err = svc.prepareAttach(ctx, MediaOp{StagedKey: key, Filename: "photo.jpg", Origin: "plug"})
	if err != nil {
		t.Fatal(err)
	}
	rc, err := svc.store.Get(ctx, m.StoragePath)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	stored, _ = io.ReadAll(rc)
	return m, stored, in, lat
}

func TestAttachStagedStripsLocation(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	m, stored, in, lat := stageAttachStripped(t, svc)
	assertNoLocation(t, stored, lat)
	if !bytes.Equal(fromSOS(stored), fromSOS(in)) {
		t.Error("scan data changed")
	}
	if m.FileSize != int64(len(stored)) {
		t.Errorf("FileSize %d, stored %d", m.FileSize, len(stored))
	}
}

func TestS3AttachStagedStripsLocation(t *testing.T) {
	e := newS3Env(t)
	m, stored, _, lat := stageAttachStripped(t, e.svc)
	assertNoLocation(t, stored, lat)
	if m.FileSize != int64(len(stored)) {
		t.Errorf("FileSize %d, stored %d", m.FileSize, len(stored))
	}
}
