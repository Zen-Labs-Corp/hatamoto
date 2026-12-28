package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"testing"

	"hatamoto.dev/core/internal/media/modern"
)

// avifBytes encodes a w x h still AVIF with the product encoder.
func avifBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x + y), 255})
		}
	}
	var buf bytes.Buffer
	if err := modern.Encode(context.Background(), &buf, img, modern.AVIF, 60); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAVIFIsImageWithVariants(t *testing.T) {
	for mime, want := range map[string]bool{"image/avif": true, "image/heic": false, "image/heif": false} {
		m := &Media{MimeType: mime}
		if m.IsImage() != want || m.SupportsVariants() != want {
			t.Errorf("%s: IsImage=%v SupportsVariants=%v, want %v", mime, m.IsImage(), m.SupportsVariants(), want)
		}
	}
}

func TestEncodeImageAVIF(t *testing.T) {
	var b bytes.Buffer
	if err := encodeImage(context.Background(), &b, image.NewRGBA(image.Rect(0, 0, 32, 24)), "image/avif"); err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(&b)
	if err != nil || format != "avif" || cfg.Width != 32 || cfg.Height != 24 {
		t.Fatalf("DecodeConfig = %+v %q %v", cfg, format, err)
	}
}
