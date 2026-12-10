package server

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
)

// memBundles is an in-memory bundleSource.
type memBundles struct {
	mu sync.Mutex
	b  *media.Bundle
}

func (m *memBundles) Get(_ context.Context, id uuid.UUID) (*media.Bundle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.b == nil || m.b.ID != id {
		return nil, media.ErrBundleNotFound
	}
	c := *m.b
	c.Parts = make([]media.BundlePart, len(m.b.Parts))
	for i, p := range m.b.Parts {
		c.Parts[i] = media.BundlePart{Bytes: p.Bytes, Entries: append([]media.BundleEntry(nil), p.Entries...)}
	}
	return &c, nil
}

func (m *memBundles) SaveCRCs(_ context.Context, _ uuid.UUID, part int, crcs map[int]uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range crcs {
		c := c
		if m.b.Parts[part].Entries[i].CRC == nil {
			m.b.Parts[part].Entries[i].CRC = &c
		}
	}
	return nil
}

func (m *memBundles) cached() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.b.Parts {
		for _, e := range p.Entries {
			if e.CRC != nil {
				n++
			}
		}
	}
	return n
}

// noisePNG is an image whose bytes depend on seed, so entries differ in size.
func noisePNG(t *testing.T, seed int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24+seed*7, 20+seed*3))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.Set(x, y, color.RGBA{uint8(x*seed + y), uint8(x ^ y*seed), uint8(x*y + seed), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newBundleWorld(t *testing.T, files int) (*pmWorld, *memBundles, map[string][]byte) {
	t.Helper()
	w := newPMWorld(t, nil)
	var items []*media.Media
	content := map[string][]byte{}
	for i := 1; i <= files; i++ {
		b := noisePNG(t, i)
		m, err := w.s.mediaService.UploadInFolder(context.Background(), nil, bytes.NewReader(b), "p"+string(rune('a'+i))+".png", "Secret", int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, m)
		content[m.OriginalFilename] = b
	}
	entries, err := w.s.mediaService.BundleEntries(context.Background(), items, "original")
	if err != nil {
		t.Fatal(err)
	}
	old := media.MaxPartBytes
	media.MaxPartBytes = entries[0].Size + entries[1].Size + 900
	t.Cleanup(func() { media.MaxPartBytes = old })
	parts, err := media.PlanParts(entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) < 2 {
		t.Fatalf("want at least 2 parts, got %d", len(parts))
	}
	bs := &memBundles{b: &media.Bundle{ID: uuid.New(), Name: "photos", Parts: parts, ExpiresAt: time.Now().Add(time.Hour)}}
	w.s.bundles = bs
	w.s.bundleSlots = make(chan struct{}, 2)
	return w, bs, content
}

func (w *pmWorld) bundleURL(t *testing.T, id uuid.UUID, part int) string {
	t.Helper()
	return "/-/pm/" + w.token(t, pmlink.Claims{Kind: pmlink.KindBundle, ID: id, Part: uint16(part), Size: "original"})
}

// ISC-5: every part has an exact Content-Length, reads back through
// archive/zip with CRCs checked, and a resumed Range equals the full slice,
// with a cold and with a warm CRC cache.
func TestPrivateMediaBundleParts(t *testing.T) {
	w, bs, content := newBundleWorld(t, 4)
	seen := 0
	for part, p := range bs.b.Parts {
		url := w.bundleURL(t, bs.b.ID, part)
		rec := w.get("GET", url, nil)
		if rec.Code != 200 {
			t.Fatalf("part %d: %d", part, rec.Code)
		}
		full := rec.Body.Bytes()
		h := rec.Header()
		if int64(len(full)) != p.Bytes || h.Get("Content-Length") != itoa(p.Bytes) {
			t.Errorf("part %d: body %d, Content-Length %s, planned %d", part, len(full), h.Get("Content-Length"), p.Bytes)
		}
		for k, v := range map[string]string{"Cache-Control": "private, no-store", "Content-Type": "application/zip", "Accept-Ranges": "bytes",
			"Content-Disposition": "attachment; filename*=UTF-8''photos-" + itoa(int64(part+1)) + ".zip", "X-Robots-Tag": "noindex", "X-Content-Type-Options": "nosniff"} {
			if h.Get(k) != v {
				t.Errorf("part %d %s = %q, want %q", part, k, h.Get(k), v)
			}
		}
		zr, err := zip.NewReader(bytes.NewReader(full), int64(len(full)))
		if err != nil {
			t.Fatalf("part %d: %v", part, err)
		}
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(rc) // checks the CRC
			if err != nil {
				t.Errorf("%s: %v", f.Name, err)
			}
			if !bytes.Equal(got, content[f.Name]) {
				t.Errorf("%s: content differs", f.Name)
			}
			seen++
		}
		for _, from := range []int{1, 30, len(full) / 2, len(full) - 1} {
			rr := w.get("GET", url, map[string]string{"Range": "bytes=" + itoa(int64(from)) + "-"})
			if rr.Code != 206 || !bytes.Equal(rr.Body.Bytes(), full[from:]) ||
				rr.Header().Get("Cache-Control") != "private, no-store" {
				t.Errorf("part %d from %d: %d, equal=%v", part, from, rr.Code, bytes.Equal(rr.Body.Bytes(), full[from:]))
			}
		}
		if rr := w.get("GET", url, map[string]string{"Range": "bytes=-20"}); !bytes.Equal(rr.Body.Bytes(), full[len(full)-20:]) {
			t.Errorf("part %d: suffix range differs", part)
		}
	}
	if seen != len(content) {
		t.Errorf("archives held %d files, want %d", seen, len(content))
	}
	if bs.cached() != len(content) {
		t.Errorf("CRCs cached for %d entries, want %d", bs.cached(), len(content))
	}
}

// A cold resume computes the CRCs it needs; the warm one reads the cache.
func TestPrivateMediaBundleResumeColdCache(t *testing.T) {
	w, bs, _ := newBundleWorld(t, 4)
	url := w.bundleURL(t, bs.b.ID, 0)
	warm := w.get("GET", url, nil).Body.Bytes()
	// Reset the cache: the next request starts cold.
	for i := range bs.b.Parts {
		for j := range bs.b.Parts[i].Entries {
			bs.b.Parts[i].Entries[j].CRC = nil
		}
	}
	from := len(warm) - 200 // inside the central directory: the CRCs of its records are needed
	rr := w.get("GET", url, map[string]string{"Range": "bytes=" + itoa(int64(from)) + "-"})
	if rr.Code != 206 || !bytes.Equal(rr.Body.Bytes(), warm[from:]) {
		t.Errorf("cold resume = %d, equal=%v", rr.Code, bytes.Equal(rr.Body.Bytes(), warm[from:]))
	}
	if bs.cached() == 0 {
		t.Error("the CRCs computed by the cold resume were not saved")
	}
}

func TestPrivateMediaBundleHeadAndRefusals(t *testing.T) {
	w, bs, _ := newBundleWorld(t, 4)
	url := w.bundleURL(t, bs.b.ID, 0)
	head := w.get("HEAD", url, nil)
	if head.Code != 200 || head.Header().Get("Content-Length") != itoa(bs.b.Parts[0].Bytes) || head.Body.Len() != 0 {
		t.Errorf("HEAD = %d %v", head.Code, head.Header())
	}
	if rr := w.get("GET", url, map[string]string{"Range": "bytes=999999999-"}); rr.Code != 416 ||
		rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("unsatisfiable = %d %v", rr.Code, rr.Header())
	}
	// If-Range that does not match sends the whole part.
	if rr := w.get("GET", url, map[string]string{"Range": "bytes=5-", "If-Range": `"other"`}); rr.Code != 200 {
		t.Errorf("If-Range mismatch = %d", rr.Code)
	}
	for name, u := range map[string]string{
		"part out of range": w.bundleURL(t, bs.b.ID, len(bs.b.Parts)),
		"unknown bundle":    w.bundleURL(t, uuid.New(), 0),
	} {
		if rr := w.get("GET", u, nil); rr.Code != 404 || rr.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s = %d %v", name, rr.Code, rr.Header())
		}
	}
	// An expired layout is not returned by the store.
	bs.mu.Lock()
	bs.b = nil
	bs.mu.Unlock()
	if rr := w.get("GET", url, nil); rr.Code != 404 {
		t.Errorf("expired = %d", rr.Code)
	}
}

// blockingWriter holds the response open until released.
type gateWriter struct {
	*httptest.ResponseRecorder
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gateWriter) Write(p []byte) (int, error) {
	g.once.Do(func() { close(g.started) })
	<-g.release
	return g.ResponseRecorder.Write(p)
}

// ISC-6: a third concurrent stream is refused while two are running, and a
// finished stream frees its slot.
func TestPrivateMediaBundleStreamLimit(t *testing.T) {
	w, bs, _ := newBundleWorld(t, 4)
	url := w.bundleURL(t, bs.b.ID, 0)
	release := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		g := &gateWriter{ResponseRecorder: httptest.NewRecorder(), started: make(chan struct{}), release: release}
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.h.ServeHTTP(g, httptest.NewRequest("GET", url, nil))
		}()
		<-g.started
	}
	rr := w.get("GET", url, nil)
	if rr.Code != http.StatusServiceUnavailable || rr.Header().Get("Retry-After") != "30" ||
		rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("third stream = %d %v", rr.Code, rr.Header())
	}
	// A HEAD does not take a slot.
	if hr := w.get("HEAD", url, nil); hr.Code != 200 {
		t.Errorf("HEAD while busy = %d", hr.Code)
	}
	close(release)
	wg.Wait()
	if rr := w.get("GET", url, nil); rr.Code != 200 {
		t.Errorf("after release = %d", rr.Code)
	}
	if len(w.s.bundleSlots) != 0 {
		t.Errorf("%d slots still held", len(w.s.bundleSlots))
	}
}

// deadlineWriter blocks every write until the write deadline set before it
// passes, like a socket whose peer stopped reading. With no deadline it blocks
// until stop is closed.
type deadlineWriter struct {
	*httptest.ResponseRecorder
	mu       sync.Mutex
	deadline time.Time
	stop     chan struct{}
}

func (d *deadlineWriter) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	d.deadline = t
	d.mu.Unlock()
	return nil
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	d.mu.Lock()
	dl := d.deadline
	d.mu.Unlock()
	if dl.IsZero() {
		<-d.stop
		return 0, io.ErrClosedPipe
	}
	select {
	case <-time.After(time.Until(dl)):
		return 0, os.ErrDeadlineExceeded
	case <-d.stop:
		return 0, io.ErrClosedPipe
	}
}

// A client that stops reading must not hold a bundle slot: the stalled write
// times out and the slot is released.
func TestPrivateMediaBundleStalledReaderReleasesSlot(t *testing.T) {
	w, bs, _ := newBundleWorld(t, 4)
	old := bundleWriteIdle
	bundleWriteIdle = 50 * time.Millisecond
	t.Cleanup(func() { bundleWriteIdle = old })

	url := w.bundleURL(t, bs.b.ID, 0)
	dw := &deadlineWriter{ResponseRecorder: httptest.NewRecorder(), stop: make(chan struct{})}
	t.Cleanup(func() { close(dw.stop) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }() // the handler aborts the connection
		w.h.ServeHTTP(dw, httptest.NewRequest("GET", url, nil))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled reader still holds the handler")
	}
	if n := len(w.s.bundleSlots); n != 0 {
		t.Errorf("%d slots still held", n)
	}
}

// A bundle link minted before a file was made public or deleted must not
// stream: the same refusal as a file link, and the slot is released.
func TestPrivateMediaBundleRechecksRows(t *testing.T) {
	for name, change := range map[string]func(*pmWorld, uuid.UUID){
		"turned public": func(w *pmWorld, id uuid.UUID) { w.repo.items[id].Private = false },
		"deleted":       func(w *pmWorld, id uuid.UUID) { delete(w.repo.items, id) },
	} {
		t.Run(name, func(t *testing.T) {
			w, bs, _ := newBundleWorld(t, 4)
			url := w.bundleURL(t, bs.b.ID, 0)
			if rr := w.get("GET", url, nil); rr.Code != 200 {
				t.Fatalf("before = %d", rr.Code)
			}
			change(w, bs.b.Parts[0].Entries[1].ID)
			rr := w.get("GET", url, nil)
			if rr.Code != http.StatusNotFound || rr.Header().Get("Content-Disposition") != "" ||
				rr.Header().Get("Cache-Control") != "private, no-store" {
				t.Errorf("after = %d %v", rr.Code, rr.Header())
			}
			if len(w.s.bundleSlots) != 0 {
				t.Errorf("%d slots still held", len(w.s.bundleSlots))
			}
		})
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
