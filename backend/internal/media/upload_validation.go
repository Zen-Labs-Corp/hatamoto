package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"slices"
	"strings"
)

// mimeToExts maps each ALLOWED sniffed MIME type to the file extension(s)
// permitted for it. It is the one allowlist of the library. image/svg+xml is
// stored only after SanitizeSVG has rewritten the bytes.
var mimeToExts = map[string][]string{
	"image/jpeg":      {".jpg", ".jpeg"},
	"image/png":       {".png"},
	"image/gif":       {".gif"},
	"image/webp":      {".webp"},
	"image/avif":      {".avif"},
	"image/heic":      {".heic", ".heif"}, // stored as-is: no copies, no preview (not IsImage)
	"image/heif":      {".heif", ".heic"}, // a .heic may carry major brand mif1
	svgMIME:           {".svg"},
	"application/pdf": {".pdf"},
	"video/mp4":       {".mp4", ".m4a"}, // an M4A sniffs as video/mp4 when a compatible brand starts with mp4
	"video/webm":      {".webm"},
	"audio/mpeg":      {".mp3"},
	"audio/wave":      {".wav"},
	"application/ogg": {".ogg", ".oga"},
	// Office and OpenDocument files are ZIP containers: see documents.go.
	zipMIME: {".zip", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp"},
}

// SniffLen is how many leading bytes the sniffers look at.
const SniffLen = 1024

const svgMIME = "image/svg+xml"

// SniffUpload is the one sniff of every upload path: an svg root element
// (after a BOM, whitespace, an xml declaration and comments) is image/svg+xml,
// then a still AVIF (major brand avif, no avis sequence brand), then HEIC/HEIF
// by ftyp brand, anything else is http.DetectContentType.
func SniffUpload(head []byte) string {
	if hasSVGRoot(head) {
		return svgMIME
	}
	if mt := sniffAVIF(head); mt != "" {
		return mt
	}
	if mt := sniffHEIF(head); mt != "" {
		return mt
	}
	mt := http.DetectContentType(head)
	if mt == "application/octet-stream" && isMP3Frames(head) {
		return "audio/mpeg"
	}
	return mt
}

// isMP3Frames reports whether head starts with MPEG audio layer III frames.
// http.DetectContentType knows an MP3 by its ID3 tag only, which many encoders
// leave out. One frame header is 11 set bits and a few fields, too little to
// tell by, so a second header must follow exactly where the first frame ends.
// Frames too long for head (over about 1 KB) are not recognised.
func isMP3Frames(head []byte) bool {
	n := mp3FrameLen(head)
	return n > 0 && n+4 <= len(head) && mp3FrameLen(head[n:]) > 0 && head[n+1] == head[1]
}

// mp3FrameLen is the length in bytes of the layer III frame that starts b, 0
// when b does not start with a valid header.
func mp3FrameLen(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 || b[1]>>1&3 != 1 {
		return 0
	}
	rates := [4]int{11025, 0, 22050, 44100} // MPEG 2.5, reserved, 2, 1
	version, bitrate, rate := b[1]>>3&3, b[2]>>4, b[2]>>2&3
	if version == 1 || bitrate == 0 || bitrate == 15 || rate == 3 {
		return 0
	}
	hz := rates[version]
	switch rate {
	case 1:
		hz = hz * 48000 / 44100
	case 2:
		hz = hz * 32000 / 44100
	}
	kbps := [15]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[bitrate]
	samples := 72
	if version == 3 {
		kbps, samples = [15]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[bitrate], 144
	}
	return samples*kbps*1000/hz + int(b[2]>>1&1)
}

// sniffAVIF names a still AVIF: major brand avif and no avis among the
// compatible brands. A sequence is not an allowed upload.
func sniffAVIF(head []byte) string {
	if len(head) < 16 || string(head[4:8]) != "ftyp" || string(head[8:12]) != "avif" {
		return ""
	}
	size := int(binary.BigEndian.Uint32(head[:4]))
	// Size 0 (to end of file) and 1 (64-bit size) or a box past the head hide
	// part of the brand list, so an avis brand could be missed: refuse.
	if size < 16 || size > len(head) {
		return ""
	}
	for i := 16; i+4 <= size; i += 4 {
		if string(head[i:i+4]) == "avis" {
			return ""
		}
	}
	return "image/avif"
}

var heicBrands = []string{"heic", "heix", "heim", "heis", "hevc", "hevx"}

// sniffHEIF names an ISO-BMFF ftyp head whose brands are HEIF's: image/heic
// when any brand is HEVC-coded, image/heif for mif1/msf1 alone. Any avif or
// avis brand returns "" (a still AVIF is sniffed by sniffAVIF first), and so
// does any mp4* brand (Go's sniffer keeps those as video/mp4).
func sniffHEIF(head []byte) string {
	if len(head) < 16 || string(head[4:8]) != "ftyp" {
		return ""
	}
	end := min(int(binary.BigEndian.Uint32(head[:4])), len(head))
	if end < 16 {
		return ""
	}
	brands := []string{string(head[8:12])}
	for i := 16; i+4 <= end; i += 4 {
		brands = append(brands, string(head[i:i+4]))
	}
	heic, heif := false, false
	for _, b := range brands {
		switch {
		case b == "avif" || b == "avis" || strings.HasPrefix(b, "mp4"):
			return ""
		case slices.Contains(heicBrands, b):
			heic = true
		case b == "mif1" || b == "msf1":
			heif = true
		}
	}
	switch {
	case heic:
		return "image/heic"
	case heif:
		return "image/heif"
	}
	return ""
}

// SniffContentType is SniffUpload plus AVIF, which Go does not know. It is for
// serving and restoring stored files.
func SniffContentType(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if brand := string(head[8:12]); brand == "avif" || brand == "avis" {
			return "image/avif"
		}
	}
	return SniffUpload(head)
}

// hasSVGRoot reports whether the first element of head is <svg. The extension
// is never consulted: a .svg full of HTML is not an svg.
func hasSVGRoot(head []byte) bool {
	b := bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	for {
		b = bytes.TrimLeft(b, " \t\r\n")
		switch {
		case bytes.HasPrefix(b, []byte("<?")):
			i := bytes.Index(b, []byte("?>"))
			if i < 0 {
				return false
			}
			b = b[i+2:]
		case bytes.HasPrefix(b, []byte("<!--")):
			i := bytes.Index(b, []byte("-->"))
			if i < 0 {
				return false
			}
			b = b[i+3:]
		case len(b) >= 9 && bytes.EqualFold(b[:9], []byte("<!DOCTYPE")):
			// Skipped only so the sanitiser, which refuses it, can say why.
			end := bytes.IndexByte(b, '>')
			if i := bytes.IndexByte(b, '['); i >= 0 && i < end {
				j := bytes.Index(b, []byte("]>"))
				if j < 0 {
					return false
				}
				end = j + 1
			}
			if end < 0 {
				return false
			}
			b = b[end+1:]
		default:
			if len(b) < 5 || !bytes.EqualFold(b[:4], []byte("<svg")) {
				return false
			}
			switch b[4] {
			case ' ', '\t', '\r', '\n', '>', '/':
				return true
			}
			return false
		}
	}
}

// readSVG reads a whole svg (at most MaxSVGBytes+1) and sanitises it.
func readSVG(r io.Reader) ([]byte, []string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxSVGBytes+1))
	if err != nil {
		return nil, nil, err
	}
	return SanitizeSVG(raw)
}

// AllowedExtensionsForMIME returns the extensions permitted for a sniffed MIME
// type and whether the type is allowed at all.
func AllowedExtensionsForMIME(mimeType string) ([]string, bool) {
	exts, ok := mimeToExts[mimeType]
	return exts, ok
}

// MIMEForExtension returns the allowed MIME type a filename extension (with
// its leading dot, any case) belongs to, or "" when there is none.
func MIMEForExtension(ext string) string {
	ext = strings.ToLower(ext)
	if len(ext) > 1 {
		if mt := "image/" + ext[1:]; slices.Contains(mimeToExts[mt], ext) {
			return mt
		}
	}
	for mt, exts := range mimeToExts {
		for _, e := range exts {
			if e == ext {
				return mt
			}
		}
	}
	return ""
}

// ExtensionMatchesMIME reports whether a filename extension is consistent with
// the sniffed MIME type. It cross-validates content against the declared name
// so a .png full of JPEG bytes, or a .php renamed .jpg, is rejected. ext is
// matched case-insensitively and must include the leading dot.
func ExtensionMatchesMIME(ext, mimeType string) bool {
	exts, ok := mimeToExts[mimeType]
	if !ok {
		return false
	}
	ext = strings.ToLower(ext)
	return slices.Contains(exts, ext)
}

// ImageTypeAndExtensionAllowed reports whether the sniffed type and the
// extension are each an allowed image type, even when they do not pair.
// Resized copies of WebP uploads written by older versions are JPEG bytes
// under a .webp name; they must still restore. Only images qualify: html,
// svg, pdf and video never pass through here.
func ImageTypeAndExtensionAllowed(ext, mimeType string) bool {
	if !strings.HasPrefix(mimeType, "image/") {
		return false
	}
	if _, ok := mimeToExts[mimeType]; !ok {
		return false
	}
	ext = strings.ToLower(ext)
	if mimeType == svgMIME || ext == ".svg" { // svg pairs only with itself
		return false
	}
	for m, exts := range mimeToExts {
		if strings.HasPrefix(m, "image/") && slices.Contains(exts, ext) {
			return true
		}
	}
	return false
}
