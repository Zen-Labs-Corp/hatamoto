package platformimport

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

type zipEntry struct {
	name  string
	body  string
	mode  uint32 // unix mode bits, 0 = regular
	store bool
}

func memZip(t *testing.T, entries ...zipEntry) (*bytes.Reader, int64) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.store {
			h.Method = zip.Store
		}
		if e.mode != 0 {
			h.SetMode(fsMode(e.mode))
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, e.body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buf.Bytes()), int64(buf.Len())
}

func TestArchiveRefusesUnsafeNames(t *testing.T) {
	for _, name := range []string{"../x", "/abs", `a\..\b`, "a/../../b", "a//b", "a:b"} {
		r, n := memZip(t, zipEntry{name: name, body: "x"})
		if _, err := OpenArchive(r, n, DefaultLimits()); !errors.Is(err, ErrUnsafeArchive) {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}

func TestArchiveRefusesSymlinkAndDuplicates(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "link", body: "target", mode: 0o120777})
	if _, err := OpenArchive(r, n, DefaultLimits()); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("symlink: %v", err)
	}
	r, n = memZip(t, zipEntry{name: "a.txt", body: "1"}, zipEntry{name: "A.txt", body: "2"})
	if _, err := OpenArchive(r, n, DefaultLimits()); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("duplicate: %v", err)
	}
}

func TestArchiveCaps(t *testing.T) {
	lim := DefaultLimits()
	lim.Entries = 2
	r, n := memZip(t, zipEntry{name: "a", body: "1"}, zipEntry{name: "b", body: "1"}, zipEntry{name: "c", body: "1"})
	if _, err := OpenArchive(r, n, lim); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("entries: %v", err)
	}

	lim = DefaultLimits()
	lim.File = 10
	r, n = memZip(t, zipEntry{name: "a", body: strings.Repeat("x", 11)})
	if _, err := OpenArchive(r, n, lim); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("file: %v", err)
	}

	lim = DefaultLimits()
	lim.Total = 15
	r, n = memZip(t, zipEntry{name: "a", body: strings.Repeat("x", 10)}, zipEntry{name: "b", body: strings.Repeat("y", 10)})
	if _, err := OpenArchive(r, n, lim); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("total: %v", err)
	}
}

func TestArchiveRatioBomb(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "zeros.txt", body: strings.Repeat("\x00", 1<<20)})
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Read("zeros.txt"); !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "ratio") {
		t.Fatalf("err = %v", err)
	}
}

func TestArchiveReadAndWrapper(t *testing.T) {
	r, n := memZip(t,
		zipEntry{name: "export/", body: ""},
		zipEntry{name: "export/posts.csv", body: "a,b\n1,2\n"},
		zipEntry{name: "export/posts/1.html", body: "<p>hi</p>", store: true},
		zipEntry{name: "export/.DS_Store", body: "junk"},
		zipEntry{name: "__MACOSX/export/._posts.csv", body: "junk"})
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.Names(), ","); got != "posts.csv,posts/1.html" {
		t.Fatalf("names = %s", got)
	}
	b, err := a.Read("posts/1.html")
	if err != nil || string(b) != "<p>hi</p>" {
		t.Fatalf("read = %q, %v", b, err)
	}
	if line, err := a.FirstLine("posts.csv"); err != nil || line != "a,b" {
		t.Fatalf("first line = %q, %v", line, err)
	}
}

func TestArchiveTotalCapOnRead(t *testing.T) {
	lim := DefaultLimits()
	lim.Total = 25
	r, n := memZip(t, zipEntry{name: "a", body: strings.Repeat("x", 10)}, zipEntry{name: "b", body: strings.Repeat("y", 10)}, zipEntry{name: "c", body: strings.Repeat("z", 10)})
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	a.lim = lim
	a.Read("a")
	a.Read("b")
	if _, err := a.Read("c"); !errors.Is(err, ErrUnsafeArchive) {
		t.Fatalf("third read: %v", err)
	}
}

func TestArchiveRefusesDeclaredEntryCountBeforeParsing(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "a.txt", body: "x"})
	b := make([]byte, n)
	if _, err := r.ReadAt(b, 0); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	i := bytes.LastIndex(b, []byte("PK\x05\x06"))
	b[i+8], b[i+9], b[i+10], b[i+11] = 0x60, 0xEA, 0x60, 0xEA // 60000 entries, no records behind them
	_, err := OpenArchive(bytes.NewReader(b), n, DefaultLimits())
	if !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "declares 60000 entries") {
		t.Fatalf("err = %v", err)
	}
}

type noRead struct{ t *testing.T }

func (n noRead) ReadAt([]byte, int64) (int, error) { n.t.Error("file was read"); return 0, io.EOF }

func TestReadPlainCapsFileSize(t *testing.T) {
	lim := DefaultLimits()
	if _, err := readPlain(noRead{t}, lim.File+1, lim); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if b, err := readPlain(strings.NewReader("abc"), 3, lim); err != nil || string(b) != "abc" {
		t.Fatalf("small file: %q %v", b, err)
	}
}

// archive/zip reads records until one is malformed and compares only the count
// modulo 65536, so an end record that says 1 hides 65537 real records. The walk
// must see them before NewReader allocates one File for each.
func TestArchiveCountsCentralDirectoryRecords(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 65537; i++ {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("f%d", i), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	loc := bytes.LastIndex(b, []byte("PK\x06\x07"))
	rec := int(binary.LittleEndian.Uint64(b[loc+8:]))
	if string(b[rec:rec+4]) != "PK\x06\x06" {
		t.Fatal("no zip64 end record")
	}
	binary.LittleEndian.PutUint64(b[rec+24:], 1) // entries on this disk
	binary.LittleEndian.PutUint64(b[rec+32:], 1) // entries in total
	if n, _ := declaredEntries(bytes.NewReader(b), int64(len(b))); n != 1 {
		t.Fatalf("declared %d", n)
	}
	lim := DefaultLimits()
	lim.Entries = 100
	_, err := OpenArchive(bytes.NewReader(b), int64(len(b)), lim)
	if !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "central directory holds more than 100") {
		t.Fatalf("got %v", err)
	}
	lim.Entries = 70000
	if _, err := OpenArchive(bytes.NewReader(b), int64(len(b)), lim); err != nil {
		t.Fatalf("under the limit: %v", err)
	}
}

func TestCheckDirectoryRecordsPlainEnd(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "a"}, zipEntry{name: "b"}, zipEntry{name: "c"}, zipEntry{name: "d"}, zipEntry{name: "e"})
	if err := checkDirectoryRecords(r, n, 4); !errors.Is(err, ErrUnsafeArchive) {
		t.Fatalf("5 records, limit 4: %v", err)
	}
	if err := checkDirectoryRecords(r, n, 5); err != nil {
		t.Fatalf("5 records, limit 5: %v", err)
	}
}

// archive/zip starts reading at endAt-directorySize whatever the declared
// offset says, so a lying offset must not hide records from the check.
func TestCheckDirectoryRecordsLyingOffset(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "a"}, zipEntry{name: "b"}, zipEntry{name: "c"}, zipEntry{name: "d"}, zipEntry{name: "e"})
	orig := make([]byte, n)
	if _, err := r.ReadAt(orig, 0); err != nil {
		t.Fatal(err)
	}
	eocd := len(orig) - 22
	realOffset := binary.LittleEndian.Uint32(orig[eocd+16:])
	for name, offset := range map[string]uint32{"past the file": 0x7FFFFFF0, "shifted by one": realOffset + 1} {
		b := bytes.Clone(orig)
		binary.LittleEndian.PutUint32(b[eocd+16:], offset)
		zr, err := zip.NewReader(bytes.NewReader(b), n)
		if err != nil || len(zr.File) != 5 {
			t.Fatalf("%s: archive/zip no longer reads it: %v", name, err)
		}
		err = checkDirectoryRecords(bytes.NewReader(b), n, 4)
		if !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "central directory holds more than 4") {
			t.Errorf("%s: got %v", name, err)
		}
		if err := checkDirectoryRecords(bytes.NewReader(b), n, 5); err != nil {
			t.Errorf("%s at the limit: %v", name, err)
		}
	}
}

// archive/zip (the toolchain in go.mod) looks for a zip64 record when the end
// record's size or offset is 0xffffffff, not only when the count is 0xffff.
// Each trigger must send the check to the zip64 record, which here holds more
// records than the limit.
func TestCheckDirectoryRecordsZip64Triggers(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 65537; i++ {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("f%d", i), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	orig := buf.Bytes()
	eocd := bytes.LastIndex(orig, []byte("PK\x05\x06"))
	for name, field := range map[string]int{"directory size": 12, "directory offset": 16} {
		b := bytes.Clone(orig)
		binary.LittleEndian.PutUint16(b[eocd+10:], 1) // a count that does not trigger
		binary.LittleEndian.PutUint32(b[eocd+field:], 0xffffffff)
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil || len(zr.File) != 65537 {
			t.Fatalf("%s: archive/zip no longer follows the zip64 record: %v", name, err)
		}
		err = checkDirectoryRecords(bytes.NewReader(b), int64(len(b)), 100)
		if !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "central directory holds more than 100") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// A zip64 locator whose offset is above MaxInt64 goes negative in archive/zip,
// which then keeps the end record's values; the check must do the same instead
// of skipping the archive.
func TestCheckDirectoryRecordsLocatorOffsetAboveMaxInt64(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "a"}, zipEntry{name: "b"}, zipEntry{name: "c"}, zipEntry{name: "d"}, zipEntry{name: "e"})
	orig := make([]byte, n)
	if _, err := r.ReadAt(orig, 0); err != nil {
		t.Fatal(err)
	}
	eocd := len(orig) - 22
	loc := make([]byte, 20)
	copy(loc, "PK\x06\x07")
	binary.LittleEndian.PutUint64(loc[8:], 1<<63)
	binary.LittleEndian.PutUint32(loc[16:], 1)
	b := append(append(bytes.Clone(orig[:eocd]), loc...), orig[eocd:]...)
	binary.LittleEndian.PutUint16(b[eocd+20+10:], 0xffff) // the count triggers the zip64 lookup
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err == nil {
		t.Logf("archive/zip reads %d records", len(zr.File))
	}
	err = checkDirectoryRecords(bytes.NewReader(b), int64(len(b)), 4)
	if !errors.Is(err, ErrUnsafeArchive) || !strings.Contains(err.Error(), "central directory holds more than 4") {
		t.Fatalf("got %v", err)
	}
}
