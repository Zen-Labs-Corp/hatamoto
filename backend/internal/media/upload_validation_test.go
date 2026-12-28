package media

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageTypeAndExtensionAllowed(t *testing.T) {
	for _, c := range []struct {
		ext, mime string
		want      bool
	}{
		{".webp", "image/jpeg", true},
		{".JPG", "image/webp", true},
		{".png", "image/gif", true},
		{".html", "image/png", false},
		{".svg", "image/png", false},
		{".png", "text/html; charset=utf-8", false},
		{".png", "image/svg+xml", false},
		{".pdf", "image/png", false},
		{".png", "application/pdf", false},
	} {
		if got := ImageTypeAndExtensionAllowed(c.ext, c.mime); got != c.want {
			t.Errorf("%s/%s = %v, want %v", c.ext, c.mime, got, c.want)
		}
	}
}

func TestVariantExtKeepsTheOriginalExtension(t *testing.T) {
	if variantExt("image/webp", ".webp") != ".webp" || variantExt("image/png", ".png") != ".png" {
		t.Error("variantExt wrong")
	}
}

func avifHead() []byte { return []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf") }

func TestSniffContentTypeKnowsAVIF(t *testing.T) {
	if got := SniffContentType(avifHead()); got != "image/avif" {
		t.Errorf("avif sniffed as %q", got)
	}
	if got := SniffContentType([]byte("\x00\x00\x00\x1cftypavis\x00\x00\x00\x00")); got != "image/avif" {
		t.Errorf("avis sniffed as %q", got)
	}
	if got := SniffContentType([]byte("\x89PNG\r\n\x1a\n")); got != "image/png" {
		t.Errorf("png sniffed as %q", got)
	}
	if !ExtensionMatchesMIME(".avif", "image/avif") || ExtensionMatchesMIME(".png", "image/avif") {
		t.Error("avif extension pairing wrong")
	}
}

func TestSniffUploadAVIF(t *testing.T) {
	avis := "\x00\x00\x00\x1cftypavis\x00\x00\x00\x00avismif1miaf"
	cases := []struct {
		name string
		head string
		want bool
	}{
		{"still", string(avifHead()), true},
		{"sequence major", avis, false},
		{"sequence compatible", "\x00\x00\x00\x18ftypavif\x00\x00\x00\x00avifavis", false},
		{"size zero hides brands", "\x00\x00\x00\x00ftypavif\x00\x00\x00\x00avifavis", false},
		{"size one hides brands", "\x00\x00\x00\x01ftypavif\x00\x00\x00\x00avifavis", false},
		{"size past the head", "\x00\x00\xff\xffftypavif\x00\x00\x00\x00avifavis", false},
		{"mif1 with avif", "\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1avif", false},
	}
	for _, c := range cases {
		got := SniffUpload([]byte(c.head))
		if (got == "image/avif") != c.want {
			t.Errorf("%s: sniffed %q", c.name, got)
		}
		if !c.want && (got == "image/heic" || got == "image/heif") {
			t.Errorf("%s: sniffed %q", c.name, got)
		}
	}
	if got := SniffContentType([]byte(avis)); got != "image/avif" {
		t.Errorf("serving an avis head sniffed %q", got)
	}
}

func TestUploadStillAVIFOriginal(t *testing.T) {
	svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
	data := avifBytes(t, 1100, 700)
	m := uploadTest(t, svc, "hero.avif", data)
	if m.MimeType != "image/avif" || m.Width == nil || m.Height == nil || *m.Width != 1100 || *m.Height != 700 {
		t.Fatalf("stored %q %v x %v", m.MimeType, m.Width, m.Height)
	}
	if !bytes.Equal(readStored(t, svc, m.StoragePath), data) {
		t.Error("the stored bytes differ from the upload")
	}
	large := variantBy(m, "large", "")
	if large == nil || !strings.HasSuffix(large.Path, ".avif") {
		t.Fatalf("no original-format large copy: %+v", m.Variants)
	}
	if variantBy(m, "large", "image/webp") == nil {
		t.Error("no WebP large copy")
	}
	for _, v := range m.Variants {
		if v.Format == "image/avif" {
			t.Errorf("unexpected AVIF modern copy %+v", v)
		}
	}
}

func TestUploadRefusesBadAVIF(t *testing.T) {
	avis := append([]byte("\x00\x00\x00\x1cftypavis\x00\x00\x00\x00avismif1miaf"), make([]byte, 64)...)
	cases := []struct {
		name      string
		file      string
		data      []byte
		maxPixels int
		want      error
	}{
		{"fake head", "a.avif", append(avifHead(), make([]byte, 64)...), defaultMaxPixels, ErrInvalidFile},
		{"truncated", "b.avif", avifBytes(t, 64, 64)[:200], defaultMaxPixels, ErrInvalidFile},
		{"png bytes", "c.avif", pngBytes(t, 8, 8), defaultMaxPixels, ErrInvalidMimeType},
		{"sequence", "d.avif", avis, defaultMaxPixels, ErrInvalidMimeType},
		{"too many pixels", "e.avif", avifBytes(t, 64, 64), 100, ErrImageTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := newTestService(t, Config{MaxPixels: c.maxPixels})
			_, err := svc.Upload(context.Background(), nil, bytes.NewReader(c.data), c.file, "", int64(len(c.data)))
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			_ = filepath.WalkDir(svc.config.UploadDir, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					t.Errorf("blob left behind: %s", p)
				}
				return nil
			})
		})
	}
}

const iphoneHEICHead = "\x00\x00\x00\x28ftypheic\x00\x00\x00\x00mif1MiHEMiPrmiafMiHBheic"

func TestSniffUploadHEIF(t *testing.T) {
	mp4 := "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"
	cases := []struct {
		name string
		head string
		want string
	}{
		{"iphone", iphoneHEICHead, "image/heic"},
		{"heix", "\x00\x00\x00\x18ftypheix\x00\x00\x00\x00mif1heix", "image/heic"},
		{"samsung", "\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1heic", "image/heic"},
		{"mif1 only", "\x00\x00\x00\x14ftypmif1\x00\x00\x00\x00mif1", "image/heif"},
		{"mp4", mp4, "video/mp4"},
	}
	for _, c := range cases {
		if got := SniffUpload([]byte(c.head + string(make([]byte, 32)))); got != c.want {
			t.Errorf("%s sniffed as %q, want %q", c.name, got, c.want)
		}
	}
	for name, h := range map[string][]byte{
		"avif":      avifHead(),
		"mif1+avif": []byte("\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1avif"),
	} {
		if got := SniffUpload(h); got == "image/heic" || got == "image/heif" {
			t.Errorf("%s sniffed as %q", name, got)
		}
	}
}

func TestHEICExtensionPairing(t *testing.T) {
	for _, c := range []struct {
		ext, mt string
		want    bool
	}{
		{".heic", "image/heic", true}, {".heif", "image/heic", true},
		{".heic", "image/heif", true}, {".png", "image/heic", false},
	} {
		if got := ExtensionMatchesMIME(c.ext, c.mt); got != c.want {
			t.Errorf("ExtensionMatchesMIME(%s, %s) = %v", c.ext, c.mt, got)
		}
	}
	for range 20 {
		if got := MIMEForExtension(".heic"); got != "image/heic" {
			t.Fatalf(".heic -> %q", got)
		}
		if got := MIMEForExtension(".heif"); got != "image/heif" {
			t.Fatalf(".heif -> %q", got)
		}
		if got := MIMEForExtension(".png"); got != "image/png" {
			t.Fatalf(".png -> %q", got)
		}
	}
}

func TestHEICIsNotAnImage(t *testing.T) {
	m := &Media{MimeType: "image/heic"}
	if m.IsImage() || m.SupportsVariants() {
		t.Error("HEIC must skip decoding and variants")
	}
}
