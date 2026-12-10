package media

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
)

// isPublic reports whether m's stored original is served publicly. Every file
// is public today; private files (a later change) keep their metadata.
func isPublic(m *Media) bool { return true }

// canStripLocation reports the formats whose location tags are removed from
// stored originals.
func canStripLocation(mime string) bool {
	return mime == "image/jpeg" || mime == "image/png" || mime == "image/webp"
}

const (
	maxMetaChunk     = 64 << 20 // largest PNG/WebP metadata chunk buffered
	maxInflatedXMP   = 16 << 20
	jpegExifPrefix   = "Exif\x00\x00"
	jpegXMPPrefix    = "http://ns.adobe.com/xap/1.0/\x00"
	jpegXMPExtPrefix = "http://ns.adobe.com/xmp/extension/\x00"
	pngXMPKeyword    = "XML:com.adobe.xmp"
)

// outWriter counts the bytes written through a buffered writer.
type outWriter struct {
	bw *bufio.Writer
	n  int64
}

func (o *outWriter) Write(p []byte) (int, error) {
	n, err := o.bw.Write(p)
	o.n += int64(n)
	return n, err
}

func badFile(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidFile, fmt.Sprintf(format, a...))
}

// short maps a truncated read to ErrInvalidFile and keeps real I/O errors.
func short(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return badFile("truncated")
	}
	return err
}

// readN reads exactly n bytes, growing the buffer with the bytes that really
// arrive: a declared length must not decide the allocation.
func readN(in io.Reader, n int64) ([]byte, error) {
	var buf bytes.Buffer
	got, err := buf.ReadFrom(io.LimitReader(in, n))
	if err != nil {
		return nil, err
	}
	if got < n {
		return nil, badFile("truncated")
	}
	return buf.Bytes(), nil
}

// stripLocation copies src to dst with GPS (EXIF) and XMP location removed,
// every other byte unchanged. dst must be seekable (WebP RIFF size fix-up).
// A structure it cannot walk returns ErrInvalidFile (wrapped).
func stripLocation(dst io.WriteSeeker, src io.Reader, mime string) (changed bool, err error) {
	out := &outWriter{bw: bufio.NewWriter(dst)}
	in := bufio.NewReader(src)
	switch mime {
	case "image/jpeg":
		changed, err = stripJPEG(out, in)
	case "image/png":
		changed, err = stripPNG(out, in)
	case "image/webp":
		changed, err = stripWebP(out, in, dst)
	default:
		return false, badFile("unsupported type %q", mime)
	}
	if err != nil {
		return false, err
	}
	if err := out.bw.Flush(); err != nil {
		return false, err
	}
	return changed, nil
}

func stripJPEG(out *outWriter, in *bufio.Reader) (bool, error) {
	var soi [2]byte
	if _, err := io.ReadFull(in, soi[:]); err != nil {
		return false, short(err)
	}
	if soi != [2]byte{0xFF, 0xD8} {
		return false, badFile("not a JPEG")
	}
	out.Write(soi[:])
	changed := false
	// The walk is as tolerant as image/jpeg: bytes between segments that are
	// not a marker are skipped (copied unchanged) and a file that ends at a
	// segment boundary before its scan is accepted. A segment cut short is
	// the only place metadata could hide, so a cut-short APP1 is dropped.
	for {
		b, err := in.ReadByte()
		if err == io.EOF {
			return changed, nil
		}
		if err != nil {
			return false, err
		}
		if b != 0xFF { // junk between segments
			out.Write([]byte{b})
			continue
		}
		m := byte(0xFF)
		for m == 0xFF { // fill bytes
			if m, err = in.ReadByte(); err == io.EOF {
				out.Write([]byte{0xFF})
				return changed, nil
			} else if err != nil {
				return false, err
			}
		}
		if m == 0x01 || (m >= 0xD0 && m <= 0xD8) {
			out.Write([]byte{0xFF, m})
			continue
		}
		if m == 0xD9 { // EOI before any scan: copy the tail
			out.Write([]byte{0xFF, m})
			_, err := io.Copy(out, in)
			return changed, err
		}
		var lenBuf [2]byte
		if n, err := io.ReadFull(in, lenBuf[:]); err != nil {
			if !errors.Is(err, io.ErrUnexpectedEOF) && err != io.EOF {
				return false, err
			}
			out.Write(append([]byte{0xFF, m}, lenBuf[:n]...))
			return changed, nil
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			return false, badFile("bad JPEG segment length")
		}
		payload := make([]byte, segLen-2)
		if n, err := io.ReadFull(in, payload); err != nil {
			if !errors.Is(err, io.ErrUnexpectedEOF) && err != io.EOF {
				return false, err
			}
			if m == 0xE1 { // cut-short APP1: do not store what we cannot check
				return true, nil
			}
			out.Write([]byte{0xFF, m})
			out.Write(lenBuf[:])
			out.Write(payload[:n])
			return changed, nil
		}
		drop := false
		if m == 0xE1 {
			var c bool
			c, drop = jpegAPP1(payload)
			changed = changed || c || drop
		}
		if !drop {
			out.Write([]byte{0xFF, m})
			out.Write(lenBuf[:])
			out.Write(payload)
		}
		if m == 0xDA { // scan data: verbatim to the end
			_, err := io.Copy(out, in)
			return changed, err
		}
	}
}

// jpegAPP1 edits an APP1 payload in place. drop reports that the segment must
// not be written.
func jpegAPP1(p []byte) (changed, drop bool) {
	switch {
	case bytes.HasPrefix(p, []byte(jpegExifPrefix)):
		c, err := scrubGPS(p[len(jpegExifPrefix):])
		return c, err != nil
	case bytes.HasPrefix(p, []byte(jpegXMPPrefix)):
		return blankXMPLocation(p[len(jpegXMPPrefix):]), false
	case bytes.HasPrefix(p, []byte(jpegXMPExtPrefix)):
		// Extended XMP carries a digest of its data: edited, it would no longer
		// match, so a segment that carries location is dropped.
		cp := bytes.Clone(p[len(jpegXMPExtPrefix):])
		return false, blankXMPLocation(cp)
	}
	return false, false
}

func stripPNG(out *outWriter, in *bufio.Reader) (bool, error) {
	sig := make([]byte, 8)
	if _, err := io.ReadFull(in, sig); err != nil {
		return false, short(err)
	}
	if !bytes.Equal(sig, []byte("\x89PNG\r\n\x1a\n")) {
		return false, badFile("not a PNG")
	}
	out.Write(sig)
	changed := false
	hdr := make([]byte, 8)
	for {
		n, err := io.ReadFull(in, hdr)
		if err == io.EOF && n == 0 {
			return changed, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) { // trailing bytes, too short for a chunk
			out.Write(hdr[:n])
			return changed, nil
		}
		if err != nil {
			return false, err
		}
		length := binary.BigEndian.Uint32(hdr[:4])
		typ := string(hdr[4:8])
		if typ != "eXIf" && typ != "iTXt" {
			if length > 0x7fffffff {
				return false, badFile("bad PNG chunk length")
			}
			out.Write(hdr)
			if _, err := io.CopyN(out, in, int64(length)+4); err != nil {
				if err == io.EOF { // cut-short chunk that holds no metadata
					return changed, nil
				}
				return false, err
			}
			if typ == "IEND" {
				_, err := io.Copy(out, in)
				return changed, err
			}
			continue
		}
		if length > maxMetaChunk {
			return false, badFile("PNG metadata chunk too large")
		}
		body, err := readN(in, int64(length)+4) // data + crc
		if errors.Is(err, ErrInvalidFile) {     // cut-short metadata chunk: drop it
			return true, nil
		}
		if err != nil {
			return false, err
		}
		data := body[:length]
		newData, c, drop := pngMetaChunk(typ, data)
		changed = changed || c || drop
		if drop {
			continue
		}
		if !c {
			out.Write(hdr)
			out.Write(body)
			continue
		}
		var h [4]byte
		binary.BigEndian.PutUint32(h[:], uint32(len(newData)))
		out.Write(h[:])
		out.Write([]byte(typ))
		out.Write(newData)
		binary.BigEndian.PutUint32(h[:], crc32.Update(crc32.ChecksumIEEE([]byte(typ)), crc32.IEEETable, newData))
		out.Write(h[:])
	}
}

// pngMetaChunk edits an eXIf or iTXt chunk's data. It returns the new data
// when changed, or drop when the chunk must be omitted.
func pngMetaChunk(typ string, data []byte) (out []byte, changed, drop bool) {
	if typ == "eXIf" {
		c, err := scrubGPS(data)
		return data, c, err != nil
	}
	kw, rest, ok := bytes.Cut(data, []byte{0})
	if !ok || string(kw) != pngXMPKeyword || len(rest) < 2 {
		return data, false, false
	}
	compressed := rest[0] == 1
	// rest[2:] = language\0 translated keyword\0 text
	_, after, ok := bytes.Cut(rest[2:], []byte{0})
	if !ok {
		return data, false, false
	}
	_, text, ok := bytes.Cut(after, []byte{0})
	if !ok {
		return data, false, false
	}
	textOff := len(data) - len(text)
	if !compressed {
		return data, blankXMPLocation(data[textOff:]), false
	}
	zr, err := zlib.NewReader(bytes.NewReader(text))
	if err != nil {
		return data, false, true // unreadable XMP: do not store it
	}
	plain, err := io.ReadAll(io.LimitReader(zr, maxInflatedXMP+1))
	if err != nil || len(plain) > maxInflatedXMP {
		return data, false, true
	}
	if !blankXMPLocation(plain) {
		return data, false, false
	}
	var buf bytes.Buffer
	buf.Write(data[:textOff])
	zw := zlib.NewWriter(&buf)
	zw.Write(plain)
	zw.Close()
	return buf.Bytes(), true, false
}

func stripWebP(out *outWriter, in *bufio.Reader, dst io.WriteSeeker) (bool, error) {
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(in, hdr); err != nil {
		return false, short(err)
	}
	if string(hdr[:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return false, badFile("not a WebP")
	}
	out.Write(hdr)
	// Chunks are walked up to the declared RIFF size; whatever follows is
	// copied unchanged and left out of the rewritten size. An unusable
	// declared size walks to the end of the input.
	riffEnd := int64(8) + int64(binary.LittleEndian.Uint32(hdr[4:8]))
	if riffEnd < 12 {
		riffEnd = math.MaxInt64
	}
	pos, riffOut := int64(12), int64(-1)
	changed := false
	vp8xFlagsAt := int64(-1)
	var vp8xFlags byte
	exifDropped := false
	ch := make([]byte, 8)
	// Every iteration consumes at least 8 input bytes, so the loop is bounded
	// by the (already size-capped) input; a chunk-count cap would end the walk
	// early and either skip stripping or truncate the file.
walk:
	for {
		if pos >= riffEnd {
			riffOut = out.n
			if _, err := io.Copy(out, in); err != nil {
				return false, err
			}
			break
		}
		n, err := io.ReadFull(in, ch)
		if err == io.EOF && n == 0 {
			break
		}
		if errors.Is(err, io.ErrUnexpectedEOF) { // trailing bytes, too short for a chunk
			out.Write(ch[:n])
			break
		}
		if err != nil {
			return false, err
		}
		fourcc := string(ch[:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		pad := size & 1
		pos += 8 + size + pad
		switch fourcc {
		case "VP8X", "EXIF", "XMP ":
			if size > maxMetaChunk {
				return false, badFile("WebP metadata chunk too large")
			}
			data, err := readN(in, size)
			if errors.Is(err, ErrInvalidFile) { // cut-short metadata chunk: drop it
				changed = true
				exifDropped = exifDropped || fourcc == "EXIF"
				break walk
			}
			if err != nil {
				return false, err
			}
			var padByte byte
			if pad == 1 {
				if padByte, err = in.ReadByte(); err == io.EOF { // missing final pad
					pad = 0
				} else if err != nil {
					return false, err
				}
			}
			switch fourcc {
			case "VP8X":
				if size >= 1 {
					vp8xFlagsAt, vp8xFlags = out.n+8, data[0]
				}
			case "EXIF":
				tiff := bytes.TrimPrefix(data, []byte(jpegExifPrefix))
				c, err := scrubGPS(tiff)
				if err != nil {
					changed, exifDropped = true, true
					continue
				}
				changed = changed || c
			case "XMP ":
				changed = blankXMPLocation(data) || changed
			}
			out.Write(ch)
			out.Write(data)
			if pad == 1 {
				out.Write([]byte{padByte})
			}
		default:
			out.Write(ch)
			if _, err := io.CopyN(out, in, size); err != nil {
				if err == io.EOF { // cut-short chunk that holds no metadata
					break walk
				}
				return false, err
			}
			if pad == 1 { // tolerate a missing final pad byte
				if b, err := in.ReadByte(); err == nil {
					out.Write([]byte{b})
				}
			}
		}
	}
	if riffOut < 0 {
		riffOut = out.n
	}
	if err := out.bw.Flush(); err != nil {
		return false, err
	}
	if exifDropped && vp8xFlagsAt >= 0 {
		if _, err := dst.Seek(vp8xFlagsAt, io.SeekStart); err != nil {
			return false, err
		}
		if _, err := dst.Write([]byte{vp8xFlags &^ 0x08}); err != nil {
			return false, err
		}
	}
	if _, err := dst.Seek(4, io.SeekStart); err != nil {
		return false, err
	}
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(riffOut-8))
	if _, err := dst.Write(size[:]); err != nil {
		return false, err
	}
	return changed, nil
}

// stripLocationBody spools r (at most max+1 bytes) and strips it; the returned
// file is positioned at 0 and done removes the temp files. When the input is
// longer than max, or has nothing to strip, the raw spool is returned (the
// caller's size/quota check rejects an oversized one as before).
func stripLocationBody(r io.Reader, mime string, max int64) (body *os.File, done func(), err error) {
	spool, n, err := spoolTemp(io.LimitReader(r, max+1))
	if err != nil {
		os.Remove(spool)
		return nil, nil, err
	}
	var open []*os.File
	cleanup := func() {
		for _, f := range open {
			f.Close()
			os.Remove(f.Name())
		}
		os.Remove(spool)
	}
	in, err := os.Open(spool)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	open = append(open, in)
	if n > max {
		return in, cleanup, nil
	}
	dst, err := os.CreateTemp("", "hatamoto-media-strip-*")
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	open = append(open, dst)
	changed, err := stripLocation(dst, in, mime)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if !changed {
		if _, err := in.Seek(0, io.SeekStart); err != nil {
			cleanup()
			return nil, nil, err
		}
		return in, cleanup, nil
	}
	if _, err := dst.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, nil, err
	}
	return dst, cleanup, nil
}
