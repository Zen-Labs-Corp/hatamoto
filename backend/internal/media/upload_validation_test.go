package media

import (
	"bytes"
	"context"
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

func TestUploadStillRefusesAVIFOriginals(t *testing.T) {
	svc := newTestService(t, Config{})
	body := append(avifHead(), make([]byte, 64)...)
	if _, err := svc.Upload(context.Background(), nil, bytes.NewReader(body), "a.avif", "", int64(len(body))); err == nil {
		t.Fatal("an AVIF upload must still be refused")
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
