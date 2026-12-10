package zipstream

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	entries []Entry
	data    [][]byte
}

func newFixture(rng *rand.Rand, known bool) fixture {
	names := []string{"a.txt", "Été photo (2).jpg", "日本語.bin", "empty", "big.dat", "z"}
	var f fixture
	for i, n := range names {
		size := rng.IntN(3000)
		if n == "empty" {
			size = 0
		}
		b := make([]byte, size)
		for j := range b {
			b[j] = byte(rng.Uint32())
		}
		e := Entry{Name: n, Size: int64(size), Modified: time.Date(2024, 3, 1+i, 13, 14, 15, 0, time.UTC)}
		if known {
			e.CRC32, e.HasCRC = crc32.ChecksumIEEE(b), true
		}
		f.entries = append(f.entries, e)
		f.data = append(f.data, b)
	}
	return f
}

func (f fixture) open(_ context.Context, i int, off int64) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(f.data[i][off:])), nil
}

func (f fixture) crc(_ context.Context, i int) (uint32, error) {
	return crc32.ChecksumIEEE(f.data[i]), nil
}

func (f fixture) full(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	es := append([]Entry(nil), f.entries...)
	if err := WriteRange(context.Background(), &buf, es, 0, Size(es)-1, f.open, f.crc); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFullArchiveReadsBack(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, known := range []bool{true, false} {
		f := newFixture(rng, known)
		full := f.full(t)
		if int64(len(full)) != Size(f.entries) {
			t.Fatalf("len = %d, Size = %d", len(full), Size(f.entries))
		}
		zr, err := zip.NewReader(bytes.NewReader(full), int64(len(full)))
		if err != nil {
			t.Fatal(err)
		}
		if len(zr.File) != len(f.entries) {
			t.Fatalf("%d files", len(zr.File))
		}
		for i, zf := range zr.File {
			if zf.Name != f.entries[i].Name || zf.Method != zip.Store || zf.Flags&0x800 == 0 {
				t.Errorf("entry %d: name %q method %d flags %#x", i, zf.Name, zf.Method, zf.Flags)
			}
			if !zf.Modified.Equal(f.entries[i].Modified) && zf.Modified.Unix()/2 != f.entries[i].Modified.Unix()/2 {
				t.Errorf("entry %d: modified %v", i, zf.Modified)
			}
			rc, err := zf.Open()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(rc) // verifies the CRC
			if err != nil {
				t.Fatalf("entry %d: %v", i, err)
			}
			if !bytes.Equal(got, f.data[i]) {
				t.Errorf("entry %d: data differs", i)
			}
		}
	}
}

func TestDeterministic(t *testing.T) {
	f := newFixture(rand.New(rand.NewPCG(3, 4)), false)
	if !bytes.Equal(f.full(t), f.full(t)) {
		t.Error("two runs differ")
	}
}

func TestRangesEqualSlices(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	f := newFixture(rng, true)
	full := f.full(t)
	for _, known := range []bool{true, false} {
		for n := 0; n < 300; n++ {
			a := rng.Int64N(int64(len(full)))
			b := a + rng.Int64N(int64(len(full))-a)
			if n < 4 { // edges
				a, b = []int64{0, 0, int64(len(full)) - 1, 0}[n], []int64{0, 5, int64(len(full)) - 1, int64(len(full)) - 1}[n]
			}
			es := append([]Entry(nil), f.entries...)
			if !known {
				for i := range es {
					es[i].CRC32, es[i].HasCRC = 0, false
				}
			}
			var buf bytes.Buffer
			if err := WriteRange(context.Background(), &buf, es, a, b, f.open, f.crc); err != nil {
				t.Fatalf("[%d,%d]: %v", a, b, err)
			}
			if !bytes.Equal(buf.Bytes(), full[a:b+1]) {
				t.Fatalf("[%d,%d] known=%v differs from the full archive", a, b, known)
			}
		}
	}
}

func TestComputedCRCIsWrittenBack(t *testing.T) {
	f := newFixture(rand.New(rand.NewPCG(7, 8)), false)
	es := append([]Entry(nil), f.entries...)
	var buf bytes.Buffer
	if err := WriteRange(context.Background(), &buf, es, 0, Size(es)-1, f.open, nil); err != nil {
		t.Fatal(err) // everything streams whole: no crc callback needed
	}
	for i, e := range es {
		if !e.HasCRC || e.CRC32 != crc32.ChecksumIEEE(f.data[i]) {
			t.Errorf("entry %d: CRC %v %#x", i, e.HasCRC, e.CRC32)
		}
	}
	// a range that streams no entry whole needs the callback
	es = append([]Entry(nil), f.entries...)
	if err := WriteRange(context.Background(), io.Discard, es, Size(es)-100, Size(es)-1, f.open, nil); err == nil {
		t.Error("unknown CRC without a callback accepted")
	}
}

func TestSizeChanged(t *testing.T) {
	f := newFixture(rand.New(rand.NewPCG(9, 10)), true)
	for name, mod := range map[string]func([]byte) []byte{
		"short": func(b []byte) []byte { return b[:len(b)-1] },
		"long":  func(b []byte) []byte { return append(append([]byte(nil), b...), 'x') },
	} {
		g := f
		g.data = append([][]byte(nil), f.data...)
		g.data[0] = mod(f.data[0])
		es := append([]Entry(nil), f.entries...)
		err := WriteRange(context.Background(), io.Discard, es, 0, Size(es)-1, g.open, g.crc)
		if !errors.Is(err, ErrSizeChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRangeErrors(t *testing.T) {
	f := newFixture(rand.New(rand.NewPCG(11, 12)), true)
	n := Size(f.entries)
	for _, r := range [][2]int64{{-1, 3}, {5, 4}, {0, n}} {
		if err := WriteRange(context.Background(), io.Discard, f.entries, r[0], r[1], f.open, f.crc); err == nil {
			t.Errorf("range %v accepted", r)
		}
	}
}

func TestEmptyArchive(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteRange(context.Background(), &buf, nil, 0, Size(nil)-1, nil, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(zr.File) != 0 {
		t.Fatalf("empty archive: %v, %d files", err, len(zr.File))
	}
}

type zeros struct{ n int64 }

func (z *zeros) Read(p []byte) (int, error) {
	if z.n <= 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), z.n))
	clear(p[:n])
	z.n -= int64(n)
	return n, nil
}

// sliceWriter fills p and fails when it would overflow it.
type sliceWriter struct {
	p []byte
	n int
}

func (w *sliceWriter) Write(b []byte) (int, error) {
	if len(b) > len(w.p)-w.n {
		return 0, io.ErrShortBuffer
	}
	w.n += copy(w.p[w.n:], b)
	return len(b), nil
}

// rangeReaderAt serves an archive through WriteRange, so it never exists whole.
type rangeReaderAt struct {
	entries []Entry
	open    func(ctx context.Context, i int, off int64) (io.ReadCloser, error)
}

func (r rangeReaderAt) ReadAt(p []byte, off int64) (int, error) {
	total := Size(r.entries)
	if off >= total {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), total) - 1
	if err := WriteRange(context.Background(), &sliceWriter{p: p}, r.entries, off, end, r.open, nil); err != nil {
		return 0, err
	}
	if end-off+1 < int64(len(p)) {
		return int(end - off + 1), io.EOF
	}
	return len(p), nil
}

func TestZip64Over4GiB(t *testing.T) {
	if testing.Short() {
		t.Skip("streams more than 4 GiB")
	}
	const big = 5 << 30
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, &zeros{n: big}); err != nil {
		t.Fatal(err)
	}
	small := []byte("after the big one")
	es := []Entry{
		{Name: "big.bin", Size: big, CRC32: h.Sum32(), HasCRC: true},
		{Name: "small.txt", Size: int64(len(small)), CRC32: crc32.ChecksumIEEE(small), HasCRC: true},
	}
	open := func(_ context.Context, i int, off int64) (io.ReadCloser, error) {
		if i == 0 {
			return io.NopCloser(&zeros{n: big - off}), nil
		}
		return io.NopCloser(bytes.NewReader(small[off:])), nil
	}
	total := Size(es)
	if total <= big {
		t.Fatalf("Size = %d", total)
	}
	zr, err := zip.NewReader(rangeReaderAt{es, open}, total)
	if err != nil {
		t.Fatal(err)
	}
	if zr.File[0].UncompressedSize64 != big || zr.File[1].Name != "small.txt" {
		t.Fatalf("directory: %d, %q", zr.File[0].UncompressedSize64, zr.File[1].Name)
	}
	rc, err := zr.File[1].Open()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	if err != nil || !bytes.Equal(got, small) {
		t.Fatalf("small entry behind 5 GiB: %q, %v", got, err)
	}
}

func TestExternalTools(t *testing.T) {
	f := newFixture(rand.New(rand.NewPCG(13, 14)), true)
	path := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(path, f.full(t), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][]string{{"unzip", "-t", path}, {"bsdtar", "-tf", path}} {
		bin, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		out, err := exec.Command(bin, c[1:]...).CombinedOutput()
		t.Logf("%s: err=%v\n%s", c[0], err, out)
	}
}
