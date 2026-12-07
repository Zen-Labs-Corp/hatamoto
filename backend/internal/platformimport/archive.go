package platformimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// Errors of reading an upload.
var (
	ErrMemberFile    = errors.New("member file")
	ErrUnknownFormat = errors.New("unknown export format")
	ErrUnsafeArchive = errors.New("unsafe archive")
	ErrTooLarge      = errors.New("file is over the size limit")
)

// ratioFloor is the size under which the compression ratio is not checked.
const ratioFloor = 64 << 10

func unsafeArchive(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnsafeArchive, fmt.Sprintf(format, args...))
}

// Archive is a validated zip whose entries are read lazily and never reach
// the file system. OpenArchive checks names, entry types and counts; Read
// checks sizes and the compression ratio on the bytes actually read.
type Archive struct {
	names []string
	files map[string]*zip.File
	lim   Limits
	read  int64
}

// OpenArchive validates the zip in r. It refuses unsafe names (absolute,
// traversal, backslash, control characters), links and special files,
// encrypted entries, case-insensitive duplicates and more than lim.Entries
// entries. Directories, hidden files and macOS resource forks are skipped.
// One wrapper directory shared by every file is stripped.
func OpenArchive(r io.ReaderAt, size int64, lim Limits) (*Archive, error) {
	if size > MaxFileBytes {
		return nil, ErrTooLarge
	}
	if n, ok := declaredEntries(r, size); ok && n > uint64(lim.Entries) {
		return nil, unsafeArchive("the archive declares %d entries, more than %d", n, lim.Entries)
	}
	if err := checkDirectoryRecords(r, size, lim.Entries); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, unsafeArchive("not a valid zip archive: %v", err)
	}
	if len(zr.File) > lim.Entries {
		return nil, unsafeArchive("more than %d entries", lim.Entries)
	}
	var (
		files    = map[string]*zip.File{}
		seen     = map[string]bool{}
		declared uint64
	)
	for _, f := range zr.File {
		clean := strings.TrimSuffix(f.Name, "/")
		if err := checkEntryName(clean, lim); err != nil {
			return nil, err
		}
		if f.Flags&0x1 != 0 {
			return nil, unsafeArchive("%s: encrypted entry", f.Name)
		}
		if f.Mode()&(os.ModeSymlink|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeIrregular) != 0 {
			return nil, unsafeArchive("%s: not a regular file (links and special files are refused)", f.Name)
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return nil, unsafeArchive("%s: duplicate entry", f.Name)
		}
		seen[key] = true
		if strings.HasSuffix(f.Name, "/") || hiddenEntry(clean) {
			continue
		}
		if f.UncompressedSize64 > uint64(lim.File) {
			return nil, unsafeArchive("%s: larger than %d bytes", f.Name, lim.File)
		}
		declared += f.UncompressedSize64
		if declared > uint64(lim.Total) {
			return nil, unsafeArchive("archive expands to more than %d bytes", lim.Total)
		}
		files[clean] = f
	}
	a := &Archive{lim: lim}
	a.files = stripWrapper(files)
	for n := range a.files {
		a.names = append(a.names, n)
	}
	sort.Strings(a.names)
	return a, nil
}

// declaredEntries reads the entry count from the end-of-central-directory
// record (the zip64 one when the count does not fit), so a hostile count is
// refused before zip.NewReader allocates a record for every entry. ok is false
// when no record is found: zip.NewReader then reports the damage.
func declaredEntries(r io.ReaderAt, size int64) (n uint64, ok bool) {
	const eocdLen, maxComment = 22, 1 << 16
	tail := min(size, eocdLen+maxComment)
	buf := make([]byte, tail)
	if _, err := r.ReadAt(buf, size-tail); err != nil && err != io.EOF {
		return 0, false
	}
	i := bytes.LastIndex(buf, []byte("PK\x05\x06"))
	if i < 0 || len(buf)-i < eocdLen {
		return 0, false
	}
	n = uint64(binary.LittleEndian.Uint16(buf[i+10:]))
	if n != 0xFFFF {
		return n, true
	}
	// zip64: a locator right before the record points at the zip64 record.
	const locLen = 20
	loc := make([]byte, locLen)
	locAt := size - tail + int64(i) - locLen
	if locAt < 0 {
		return n, true
	}
	if _, err := r.ReadAt(loc, locAt); err != nil || string(loc[:4]) != "PK\x06\x07" {
		return n, true
	}
	rec := make([]byte, 56)
	if _, err := r.ReadAt(rec, int64(binary.LittleEndian.Uint64(loc[8:]))); err != nil || string(rec[:4]) != "PK\x06\x06" {
		return n, true
	}
	return binary.LittleEndian.Uint64(rec[32:]), true
}

// directoryStarts returns where archive/zip will start reading central
// directory records, found the way it finds them (end record, zip64 override,
// base offset), and the offset without the base shift: both are walked, so a
// misleading base cannot hide records. ok is false when no end record is found.
func directoryStarts(r io.ReaderAt, size int64) (starts []int64, ok bool) {
	const eocdLen = 22
	var buf []byte
	var endAt int64
	for _, window := range []int64{1024, 65 * 1024} {
		window = min(window, size)
		buf = make([]byte, window)
		if _, err := r.ReadAt(buf, size-window); err != nil && err != io.EOF {
			return nil, false
		}
		p := -1
		for i := len(buf) - eocdLen; i >= 0; i-- {
			if string(buf[i:i+4]) == "PK\x05\x06" {
				if int(binary.LittleEndian.Uint16(buf[i+20:]))+eocdLen+i <= len(buf) {
					p = i
				}
				break
			}
		}
		if p >= 0 {
			buf, endAt = buf[p:], size-window+int64(p)
			break
		}
		if window == size || window == 65*1024 {
			return nil, false
		}
	}
	records := uint64(binary.LittleEndian.Uint16(buf[10:]))
	dirSize := uint64(binary.LittleEndian.Uint32(buf[12:]))
	offset := uint64(binary.LittleEndian.Uint32(buf[16:]))
	// The same condition as archive/zip's readDirectoryEnd (Go 1.27).
	if records == 0xffff || dirSize == 0xffffffff || offset == 0xffffffff {
		// zip64: the locator right before the end record points at the zip64 record.
		if locAt := endAt - 20; locAt >= 0 {
			loc := make([]byte, 20)
			if _, err := r.ReadAt(loc, locAt); err == nil && string(loc[:4]) == "PK\x06\x07" &&
				binary.LittleEndian.Uint32(loc[4:]) == 0 && binary.LittleEndian.Uint32(loc[16:]) == 1 {
				// archive/zip converts the offset with int64(), so a value
				// above MaxInt64 goes negative and it keeps the end record's
				// values instead of reading a zip64 record.
				if at := binary.LittleEndian.Uint64(loc[8:]); at <= math.MaxInt64 {
					rec := make([]byte, 56)
					if _, err := r.ReadAt(rec, int64(at)); err != nil || string(rec[:4]) != "PK\x06\x06" {
						return nil, false
					}
					dirSize = binary.LittleEndian.Uint64(rec[40:])
					offset = binary.LittleEndian.Uint64(rec[48:])
					endAt = int64(at)
				}
			}
		}
	}
	if dirSize > math.MaxInt64 || offset > math.MaxInt64 {
		return nil, false
	}
	// Exactly archive/zip's readDirectoryEnd: it reads from base+offset, which
	// is endAt-dirSize, wherever the declared offset points, and falls back to
	// the declared offset only when base is positive.
	base := endAt - int64(dirSize) - int64(offset)
	o := base + int64(offset)
	if o < 0 || o >= size {
		return nil, false // zip.NewReader refuses
	}
	starts = []int64{o}
	if base > 0 && int64(offset) < size {
		starts = append(starts, int64(offset))
	}
	return starts, true
}

// checkDirectoryRecords counts the central directory records itself, from the
// start archive/zip would use, and refuses more than limit. archive/zip reads
// records until one is malformed, whatever the end record declares, so the
// declared count says nothing about the memory NewReader will take. The walk
// stops at limit+1 records and never reads past the archive.
func checkDirectoryRecords(r io.ReaderAt, size int64, limit int) error {
	starts, ok := directoryStarts(r, size)
	if !ok {
		return nil // zip.NewReader reports the damage
	}
	for _, start := range starts {
		br := bufio.NewReader(io.NewSectionReader(r, start, size-start))
		var hdr [46]byte
		for n := 0; ; n++ {
			if n > limit {
				return unsafeArchive("the central directory holds more than %d entries", limit)
			}
			if _, err := io.ReadFull(br, hdr[:]); err != nil || string(hdr[:4]) != "PK\x01\x02" {
				break
			}
			skip := int(binary.LittleEndian.Uint16(hdr[28:])) + int(binary.LittleEndian.Uint16(hdr[30:])) + int(binary.LittleEndian.Uint16(hdr[32:]))
			if _, err := br.Discard(skip); err != nil {
				break
			}
		}
	}
	return nil
}

func checkEntryName(name string, lim Limits) error {
	switch {
	case name == "":
		return unsafeArchive("empty entry name")
	case len(name) > lim.Path:
		return unsafeArchive("entry name longer than %d bytes", lim.Path)
	case !utf8.ValidString(name):
		return unsafeArchive("entry name is not valid UTF-8")
	case strings.ContainsAny(name, "\\\x00:") || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return unsafeArchive("%q: entry name has a backslash, colon or control character", name)
	case strings.HasPrefix(name, "/"):
		return unsafeArchive("%q: absolute path", name)
	case !fs.ValidPath(name) || path.Clean(name) != name:
		return unsafeArchive("%q: path traversal or unclean path", name)
	}
	return nil
}

func hiddenEntry(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") || seg == "__MACOSX" {
			return true
		}
	}
	return false
}

// stripWrapper removes the one directory every file lives in.
func stripWrapper(files map[string]*zip.File) map[string]*zip.File {
	var top string
	for name := range files {
		first, _, nested := strings.Cut(name, "/")
		if !nested || (top != "" && first != top) {
			return files
		}
		top = first
	}
	out := make(map[string]*zip.File, len(files))
	for name, f := range files {
		out[strings.TrimPrefix(name, top+"/")] = f
	}
	return out
}

// Names lists the file names, sorted.
func (a *Archive) Names() []string { return append([]string(nil), a.names...) }

// Has reports whether the archive holds name.
func (a *Archive) Has(name string) bool { _, ok := a.files[name]; return ok }

// Read returns the unpacked bytes of name, bounded by the file and total caps
// and the compression ratio, measured on the bytes actually read.
func (a *Archive) Read(name string) ([]byte, error) {
	f, ok := a.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	limit := min(a.lim.File, a.lim.Total-a.read)
	raw, err := f.OpenRaw()
	if err != nil {
		return nil, unsafeArchive("%s: %v", name, err)
	}
	cr := &countingReader{r: bufio.NewReader(raw)}
	var src io.Reader
	switch f.Method {
	case zip.Store:
		src = cr
	case zip.Deflate:
		fr := flate.NewReader(cr)
		defer fr.Close()
		src = fr
	default:
		return nil, unsafeArchive("%s: unsupported compression method %d", name, f.Method)
	}
	b, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil {
		return nil, unsafeArchive("%s: %v", name, err)
	}
	if int64(len(b)) > limit {
		if int64(len(b)) > a.lim.File {
			return nil, unsafeArchive("%s: larger than %d bytes", name, a.lim.File)
		}
		return nil, unsafeArchive("archive expands to more than %d bytes", a.lim.Total)
	}
	if uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
		return nil, unsafeArchive("%s: the contents do not match the archive header", name)
	}
	if int64(len(b)) > ratioFloor && cr.n > 0 && int64(len(b))/cr.n > a.lim.Ratio {
		return nil, unsafeArchive("%s: compression ratio above %d:1 (zip bomb)", name, a.lim.Ratio)
	}
	a.read += int64(len(b))
	return b, nil
}

// maxFirstLine bounds FirstLine.
const maxFirstLine = 4 << 10

// FirstLine returns the first line of name (at most 4 KiB) without reading
// the rest of the entry: member lists are never read past their header.
func (a *Archive) FirstLine(name string) (string, error) {
	f, ok := a.files[name]
	if !ok {
		return "", fs.ErrNotExist
	}
	rc, err := f.Open()
	if err != nil {
		return "", unsafeArchive("%s: %v", name, err)
	}
	defer rc.Close()
	return firstLine(io.LimitReader(rc, maxFirstLine)), nil
}

func firstLine(r io.Reader) string {
	line, _ := bufio.NewReaderSize(r, maxFirstLine).ReadString('\n')
	return strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
}

// countingReader counts the packed bytes consumed, for the ratio check. It is
// an io.ByteReader so flate reads exactly what it needs.
type countingReader struct {
	r *bufio.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *countingReader) ReadByte() (byte, error) {
	b, err := c.r.ReadByte()
	if err == nil {
		c.n++
	}
	return b, err
}
