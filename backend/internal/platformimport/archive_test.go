package platformimport

import (
	"archive/zip"
	"bytes"
	"errors"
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
