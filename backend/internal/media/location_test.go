package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/image/webp"
)

func runStrip(t *testing.T, in []byte, mime string) ([]byte, bool, error) {
	t.Helper()
	dst, err := os.CreateTemp(t.TempDir(), "strip-*")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	changed, err := stripLocation(dst, bytes.NewReader(in), mime)
	if err != nil {
		return nil, false, err
	}
	out, err := os.ReadFile(dst.Name())
	if err != nil {
		t.Fatal(err)
	}
	return out, changed, nil
}

func mustStrip(t *testing.T, in []byte, mime string) []byte {
	t.Helper()
	out, changed, err := runStrip(t, in, mime)
	if err != nil || !changed {
		t.Fatalf("strip: changed=%v err=%v", changed, err)
	}
	again, changed2, err := runStrip(t, out, mime)
	if err != nil || changed2 || !bytes.Equal(again, out) {
		t.Fatalf("second pass: changed=%v err=%v equal=%v", changed2, err, bytes.Equal(again, out))
	}
	return out
}

func jpegSegment(marker byte, payload []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// withJPEGMeta inserts APP1 Exif (GPS) and APP1 XMP right after SOI.
func withJPEGMeta(t *testing.T, jpg []byte, extra ...[]byte) (out, lat []byte) {
	t.Helper()
	tiff, lat := testEXIF(t, false, true)
	out = append(out, jpg[:2]...)
	out = append(out, jpegSegment(0xE1, append([]byte(jpegExifPrefix), tiff...))...)
	out = append(out, jpegSegment(0xE1, append([]byte(jpegXMPPrefix), testXMPPacket...))...)
	for _, e := range extra {
		out = append(out, e...)
	}
	return append(out, jpg[2:]...), lat
}

func fromSOS(b []byte) []byte { return b[bytes.Index(b, []byte{0xFF, 0xDA}):] }

func TestStripLocationJPEG(t *testing.T) {
	photo := jpegPhoto(t, 32, 24)
	in, lat := withJPEGMeta(t, photo)
	out := mustStrip(t, in, "image/jpeg")
	if len(out) != len(in) {
		t.Errorf("length changed %d -> %d", len(in), len(out))
	}
	if bytes.Contains(out, lat) || bytes.Contains(out, []byte("Amsterdam")) || bytes.Contains(out, []byte("52,31.2N")) {
		t.Error("location survived")
	}
	if !bytes.Contains(out, []byte("(c) Some Author")) {
		t.Error("dc:rights lost")
	}
	tiff := out[bytes.Index(out, []byte(jpegExifPrefix))+len(jpegExifPrefix):]
	if v, ok := exifTag(t, tiff, 0x0112); !ok || binary.LittleEndian.Uint16(v) != 6 {
		t.Errorf("orientation = %v %v", v, ok)
	}
	if v, _ := exifTag(t, tiff, 0x010f); string(v) != "TestCamera\x00" {
		t.Errorf("make = %q", v)
	}
	if !bytes.Equal(fromSOS(out), fromSOS(in)) {
		t.Error("scan data changed")
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
}

func TestStripLocationJPEGTrailingBytes(t *testing.T) {
	in, _ := withJPEGMeta(t, jpegPhoto(t, 16, 16))
	in = append(in, "trailing garbage"...)
	out := mustStrip(t, in, "image/jpeg")
	if !bytes.HasSuffix(out, []byte("trailing garbage")) || !bytes.Equal(fromSOS(out), fromSOS(in)) {
		t.Error("tail not copied verbatim")
	}
}

func TestStripLocationJPEGMalformedEXIF(t *testing.T) {
	bad := jpegSegment(0xE1, append([]byte(jpegExifPrefix), "II*\x00\xff\xff\xff\xff"...))
	photo := jpegPhoto(t, 16, 16)
	in := append(append(append([]byte(nil), photo[:2]...), bad...), photo[2:]...)
	out, changed, err := runStrip(t, in, "image/jpeg")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if bytes.Contains(out, []byte(jpegExifPrefix)) {
		t.Error("malformed EXIF segment kept")
	}
	if !bytes.Equal(out, photo) {
		t.Error("only the bad segment should be removed")
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
}

func TestStripLocationJPEGExtendedXMPDropped(t *testing.T) {
	payload := append([]byte(jpegXMPExtPrefix), make([]byte, 40)...)
	payload = append(payload, `<rdf:Description xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:GPSLatitude="52"/>`...)
	photo := jpegPhoto(t, 16, 16)
	in := append(append(append([]byte(nil), photo[:2]...), jpegSegment(0xE1, payload)...), photo[2:]...)
	out := mustStrip(t, in, "image/jpeg")
	if !bytes.Equal(out, photo) {
		t.Error("extended XMP segment not dropped")
	}
}

type pngChunk struct {
	typ  string
	data []byte
}

func readPNGChunks(t *testing.T, b []byte) []pngChunk {
	t.Helper()
	var cs []pngChunk
	for p := 8; p < len(b); {
		n := int(binary.BigEndian.Uint32(b[p:]))
		typ := string(b[p+4 : p+8])
		data := b[p+8 : p+8+n]
		want := binary.BigEndian.Uint32(b[p+8+n:])
		if got := crc32.ChecksumIEEE(b[p+4 : p+8+n]); got != want {
			t.Fatalf("bad CRC in %s", typ)
		}
		cs = append(cs, pngChunk{typ, data})
		p += 12 + n
	}
	return cs
}

func pngChunkBytes(typ string, data []byte) []byte {
	b := make([]byte, 4, 12+len(data))
	binary.BigEndian.PutUint32(b, uint32(len(data)))
	b = append(b, typ...)
	b = append(b, data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

func pngWithMeta(t *testing.T, compressed bool) (in, lat []byte) {
	t.Helper()
	base := pngBytes(t, 20, 10)
	tiff, lat := testEXIF(t, true, true)
	text := []byte(testXMPPacket)
	flag := byte(0)
	if compressed {
		var zb bytes.Buffer
		zw := zlib.NewWriter(&zb)
		zw.Write(text)
		zw.Close()
		text, flag = zb.Bytes(), 1
	}
	itxt := append([]byte(pngXMPKeyword+"\x00"), flag, 0, 0, 0)
	itxt = append(itxt, text...)
	// insert before the first IDAT
	idat := bytes.Index(base, []byte("IDAT")) - 4
	in = append(in, base[:idat]...)
	in = append(in, pngChunkBytes("eXIf", tiff)...)
	in = append(in, pngChunkBytes("iTXt", itxt)...)
	in = append(in, base[idat:]...)
	return in, lat
}

func TestStripLocationPNG(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		in, lat := pngWithMeta(t, compressed)
		out := mustStrip(t, in, "image/png")
		if bytes.Contains(out, lat) {
			t.Error("GPS survived")
		}
		var idatIn, idatOut []byte
		for _, c := range readPNGChunks(t, in) {
			if c.typ == "IDAT" {
				idatIn = append(idatIn, c.data...)
			}
		}
		for _, c := range readPNGChunks(t, out) {
			switch c.typ {
			case "IDAT":
				idatOut = append(idatOut, c.data...)
			case "eXIf":
				if _, ok := exifTag(t, c.data, tagGPSIFD); ok {
					t.Error("GPS pointer in eXIf")
				}
			case "iTXt":
				text := c.data[len(pngXMPKeyword)+5:]
				if compressed {
					zr, err := zlib.NewReader(bytes.NewReader(text))
					if err != nil {
						t.Fatal(err)
					}
					if text, err = io.ReadAll(zr); err != nil {
						t.Fatal(err)
					}
				}
				if strings.Contains(string(text), "Amsterdam") || strings.Contains(string(text), "GPSLatitude") {
					t.Errorf("compressed=%v: XMP location survived", compressed)
				}
				if !strings.Contains(string(text), "(c) Some Author") {
					t.Error("dc:rights lost")
				}
			}
		}
		if !bytes.Equal(idatIn, idatOut) {
			t.Error("IDAT changed")
		}
		if _, err := png.Decode(bytes.NewReader(out)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStripLocationPNGTrailingAndTruncated(t *testing.T) {
	in, _ := pngWithMeta(t, false)
	withTail := append(append([]byte(nil), in...), "after IEND"...)
	out := mustStrip(t, withTail, "image/png")
	if !bytes.HasSuffix(out, []byte("after IEND")) {
		t.Error("bytes after IEND lost")
	}
	// cut inside the image data: copied as is, nothing to strip there
	cut := in[:len(in)-20]
	if out, _, err := runStrip(t, cut, "image/png"); err != nil || len(out) != len(cut) {
		t.Errorf("truncated PNG: err = %v", err)
	}
	// cut inside a metadata chunk: the chunk is dropped
	i := bytes.Index(in, []byte("eXIf"))
	out, changed, err := runStrip(t, in[:i+4+10], "image/png")
	if err != nil || !changed || bytes.Contains(out, []byte("eXIf")) {
		t.Errorf("truncated eXIf: changed=%v err=%v", changed, err)
	}
}

func webpChunk(fourcc string, data []byte) []byte {
	b := append([]byte(fourcc), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(data)))
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func webpWithMeta(t *testing.T) (in, image, lat []byte) {
	t.Helper()
	const w, h = 24, 16
	photo := webpPhoto(t, w, h)
	// image chunks of the encoder output, without its own VP8X
	for p := 12; p < len(photo); {
		n := int(binary.LittleEndian.Uint32(photo[p+4:]))
		end := p + 8 + n + n%2
		if string(photo[p:p+4]) != "VP8X" {
			image = append(image, photo[p:end]...)
		}
		p = end
	}
	vp8x := make([]byte, 10)
	vp8x[0] = 0x08 | 0x04
	vp8x[4], vp8x[7] = w-1, h-1
	tiff, lat := testEXIF(t, false, true)
	body := []byte("WEBP")
	body = append(body, webpChunk("VP8X", vp8x)...)
	body = append(body, image...)
	body = append(body, webpChunk("EXIF", tiff)...)
	body = append(body, webpChunk("XMP ", []byte(testXMPPacket))...)
	in = append([]byte("RIFF\x00\x00\x00\x00"), body...)
	binary.LittleEndian.PutUint32(in[4:], uint32(len(in)-8))
	return in, image, lat
}

func TestStripLocationWebP(t *testing.T) {
	in, imageChunks, lat := webpWithMeta(t)
	out := mustStrip(t, in, "image/webp")
	if got := binary.LittleEndian.Uint32(out[4:]); int(got) != len(out)-8 {
		t.Errorf("RIFF size %d, want %d", got, len(out)-8)
	}
	if !bytes.Contains(out, imageChunks) {
		t.Error("image chunk bytes changed")
	}
	if bytes.Contains(out, lat) || bytes.Contains(out, []byte("Amsterdam")) {
		t.Error("location survived")
	}
	if !bytes.Contains(out, []byte("(c) Some Author")) {
		t.Error("dc:rights lost")
	}
	if _, err := webp.DecodeConfig(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
}

func TestStripLocationWebPMalformedEXIFClearsFlag(t *testing.T) {
	in, imageChunks, _ := webpWithMeta(t)
	i := bytes.Index(in, []byte("EXIF"))
	in[i+8] = 'X' // break the byte-order mark
	out, changed, err := runStrip(t, in, "image/webp")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if bytes.Contains(out, []byte("EXIF")) {
		t.Error("EXIF chunk kept")
	}
	if out[20]&0x08 != 0 {
		t.Error("VP8X EXIF flag not cleared")
	}
	if int(binary.LittleEndian.Uint32(out[4:])) != len(out)-8 || !bytes.Contains(out, imageChunks) {
		t.Error("RIFF size or image chunk wrong")
	}
}

func TestStripLocationNoMetadata(t *testing.T) {
	for mime, in := range map[string][]byte{
		"image/jpeg": jpegPhoto(t, 16, 16),
		"image/png":  pngBytes(t, 8, 8),
	} {
		out, changed, err := runStrip(t, in, mime)
		if err != nil || changed || !bytes.Equal(out, in) {
			t.Errorf("%s: changed=%v err=%v equal=%v", mime, changed, err, bytes.Equal(out, in))
		}
	}
}

func TestStripLocationInvalid(t *testing.T) {
	for _, mime := range []string{"image/jpeg", "image/png", "image/webp"} {
		if _, _, err := runStrip(t, []byte("not an image at all"), mime); !errors.Is(err, ErrInvalidFile) {
			t.Errorf("%s: err = %v", mime, err)
		}
	}
}

func TestStripLocationBody(t *testing.T) {
	in, lat := withJPEGMeta(t, jpegPhoto(t, 16, 16))
	f, done, err := stripLocationBody(bytes.NewReader(in), "image/jpeg", int64(len(in))+10)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	done()
	if bytes.Contains(got, lat) || len(got) == 0 {
		t.Error("body not stripped")
	}
	if _, err := os.Stat(f.Name()); err == nil {
		t.Error("temp file not removed")
	}

	// longer than max: raw bytes come back for the caller's size check
	f, done, err = stripLocationBody(bytes.NewReader(in), "image/jpeg", 10)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	got, _ = io.ReadAll(f)
	if !bytes.Equal(got, in[:11]) {
		t.Errorf("oversized input: got %d bytes, want first 11 raw", len(got))
	}
}

// Many empty chunks before the metadata must not end the walk early: the
// location after them is still removed and nothing is truncated.
func TestStripLocationWebPManyChunks(t *testing.T) {
	in, imageChunks, lat := webpWithMeta(t)
	i := bytes.Index(in, []byte("EXIF"))
	junk := bytes.Repeat(webpChunk("JUNK", nil), maxWebpChunks+1)
	in = append(append(append([]byte(nil), in[:i]...), junk...), in[i:]...)
	binary.LittleEndian.PutUint32(in[4:], uint32(len(in)-8))
	out := mustStrip(t, in, "image/webp")
	if bytes.Contains(out, lat) || bytes.Contains(out, []byte("Amsterdam")) {
		t.Error("location survived")
	}
	if !bytes.Contains(out, imageChunks) || !bytes.Contains(out, junk) {
		t.Error("chunks lost")
	}
	if int(binary.LittleEndian.Uint32(out[4:])) != len(out)-8 {
		t.Error("RIFF size wrong")
	}
}

// A tiny file that declares a huge metadata chunk is handled without
// allocating the declared size.
func TestStripLocationDeclaredLengthNotAllocated(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), 0x04, 0x00, 0x00, 0x00, 'i', 'T', 'X', 't')
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBP"), 'E', 'X', 'I', 'F', 0x00, 0x00, 0x00, 0x04)
	for mime, in := range map[string][]byte{"image/png": png, "image/webp": webp} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := runStrip(t, in, mime)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Errorf("%s: err = %v", mime, err)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
			t.Errorf("%s: allocated %d bytes for a tiny file", mime, got)
		}
	}
}

// Files image/jpeg and the WebP readers accept must not be refused by the
// strip: junk between JPEG segments, a file ending before its scan, WebP bytes
// after the RIFF payload, bytes after EOI/IEND.
func TestStripLocationLenient(t *testing.T) {
	photo := jpegPhoto(t, 16, 16)
	app, lat := withJPEGMeta(t, photo)
	t.Run("jpeg junk before marker", func(t *testing.T) {
		in := append(append(append([]byte(nil), app[:2]...), 0x00, 0x00, 0x13), app[2:]...)
		out := mustStrip(t, in, "image/jpeg")
		if bytes.Contains(out, lat) || !bytes.Contains(out, []byte{0x00, 0x00, 0x13}) {
			t.Error("location kept or junk lost")
		}
		if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("jpeg ends before scan", func(t *testing.T) {
		in := app[:bytes.Index(app, []byte{0xFF, 0xDA})]
		out := mustStrip(t, in, "image/jpeg")
		if bytes.Contains(out, lat) {
			t.Error("location kept")
		}
		if _, _, err := runStrip(t, photo[:2], "image/jpeg"); err != nil {
			t.Errorf("SOI only: %v", err)
		}
	})
	t.Run("jpeg cut inside APP1", func(t *testing.T) {
		in := app[:bytes.Index(app, []byte(jpegExifPrefix))+12]
		out, changed, err := runStrip(t, in, "image/jpeg")
		if err != nil || !changed || bytes.Contains(out, []byte("Exif")) {
			t.Errorf("changed=%v err=%v", changed, err)
		}
	})
	t.Run("jpeg after EOI kept", func(t *testing.T) {
		in := append(append([]byte(nil), app...), "tail"...)
		if out := mustStrip(t, in, "image/jpeg"); !bytes.HasSuffix(out, append(photo[len(photo)-2:], "tail"...)) {
			t.Error("tail lost")
		}
	})
	t.Run("png short trailing bytes", func(t *testing.T) {
		in, lat := pngWithMeta(t, false)
		in = append(in[:len(in)-12], "x"...) // no IEND, then 1 stray byte
		if out, _, err := runStrip(t, in, "image/png"); err != nil || !bytes.HasSuffix(out, []byte("x")) || bytes.Contains(out, lat) {
			t.Errorf("err=%v", err)
		}
	})
	t.Run("webp bytes after RIFF", func(t *testing.T) {
		in, image, lat := webpWithMeta(t)
		tail := []byte("trailing bytes after the riff payload")
		in = append(in, tail...)
		out := mustStrip(t, in, "image/webp")
		if !bytes.HasSuffix(out, tail) || bytes.Contains(out, lat) || !bytes.Contains(out, image) {
			t.Fatal("tail lost, location kept or image changed")
		}
		if got := int(binary.LittleEndian.Uint32(out[4:])); got != len(out)-8-len(tail) {
			t.Errorf("RIFF size %d, want %d", got, len(out)-8-len(tail))
		}
		if _, err := webp.DecodeConfig(bytes.NewReader(out)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("webp short trailing bytes", func(t *testing.T) {
		in, _, _ := webpWithMeta(t)
		binary.LittleEndian.PutUint32(in[4:], 0) // unusable size: walk to the end
		in = append(in, "abc"...)
		if out, _, err := runStrip(t, in, "image/webp"); err != nil || !bytes.HasSuffix(out, []byte("abc")) {
			t.Errorf("err=%v", err)
		}
	})
}
