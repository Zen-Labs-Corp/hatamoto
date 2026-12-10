package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// zeroReader yields zero bytes forever; bodies are built from it so no test
// holds a large literal.
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

var (
	id3Head  = append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 32)...)
	jpegHead = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
)

// genBody is head followed by zeros up to size bytes.
func genBody(head []byte, size int64) io.Reader {
	return io.MultiReader(bytes.NewReader(head), io.LimitReader(zeroReader{}, size-int64(len(head))))
}

func kindLimitConfig() Config { return Config{MaxSizeMB: 10, MaxAVSizeMB: 300} }

func tooLarge(t *testing.T, err error, limitMB int) {
	t.Helper()
	var fe *FileTooLargeError
	if !errors.Is(err, ErrFileTooLarge) || !errors.As(err, &fe) || fe.LimitMB != limitMB {
		t.Errorf("err = %v, want file too large with limit %d", err, limitMB)
	}
}

func TestUploadAVLimitByKind(t *testing.T) {
	svc := newTestService(t, kindLimitConfig())
	ctx := context.Background()
	const size = 50 << 20
	if _, err := svc.Upload(ctx, nil, genBody(id3Head, size), "song.mp3", "", size); err != nil {
		t.Fatalf("50 MiB mp3: %v", err)
	}
	_, err := svc.Upload(ctx, nil, genBody(jpegHead, size), "photo.jpg", "", size)
	tooLarge(t, err, 10)
}

func TestUploadBodyLongerThanDeclaredRefused(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		cfg   Config
		head  []byte
		file  string
		limit int
	}{
		"png": {Config{MaxSizeMB: 10, MaxAVSizeMB: 300}, pngBytes(t, 4, 4), "p.png", 10},
		// The AV limit is above the general one, so the 12 MiB body is cut by the AV limit itself.
		"mp3": {Config{MaxSizeMB: 1, MaxAVSizeMB: 2}, id3Head, "s.mp3", 2},
	} {
		t.Run(name, func(t *testing.T) {
			svc := newTestService(t, c.cfg)
			body := genBody(c.head, 12<<20+int64(len(c.head)))
			_, err := svc.Upload(ctx, nil, body, c.file, "", 1<<20)
			tooLarge(t, err, c.limit)
			var left []string
			_ = filepath.WalkDir(svc.config.UploadDir, func(p string, d os.DirEntry, _ error) error {
				if !d.IsDir() {
					left = append(left, p)
				}
				return nil
			})
			if len(left) != 0 {
				t.Errorf("files left after a refused upload: %v", left)
			}
		})
	}
}

func TestReplaceAVLimitByKind(t *testing.T) {
	svc := newTestService(t, Config{MaxSizeMB: 1, MaxAVSizeMB: 5})
	ctx := context.Background()
	m := uploadTest(t, svc, "a.mp3", append(append([]byte(nil), id3Head...), make([]byte, 1000)...))
	const ok, big = 3 << 20, 6 << 20
	if _, err := svc.Replace(ctx, m.ID, genBody(id3Head, ok), "a.mp3", ok); err != nil {
		t.Fatalf("3 MiB replace: %v", err)
	}
	_, err := svc.Replace(ctx, m.ID, genBody(id3Head, big), "a.mp3", big)
	tooLarge(t, err, 5)
	// A body longer than it declared is caught by the written check.
	_, err = svc.Replace(ctx, m.ID, genBody(id3Head, big), "a.mp3", 1000)
	tooLarge(t, err, 5)
}

func TestStageBlobAVLimitByKind(t *testing.T) {
	svc := newTestService(t, Config{MaxSizeMB: 1, MaxAVSizeMB: 5})
	ctx, run := context.Background(), uuid.New()
	if _, err := svc.StageBlob(ctx, run, genBody(id3Head, 3<<20), "a.mp3"); err != nil {
		t.Fatalf("3 MiB mp3: %v", err)
	}
	_, err := svc.StageBlob(ctx, run, genBody(id3Head, 6<<20), "b.mp3")
	tooLarge(t, err, 5)
	_, err = svc.StageBlob(ctx, run, genBody(jpegHead, 3<<20), "c.jpg")
	tooLarge(t, err, 1)
}
