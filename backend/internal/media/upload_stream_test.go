package media

import (
	"context"
	"runtime"
	"testing"
)

// A large audio upload is streamed to disk, not held in memory. No
// t.Parallel: the heap counters are process wide.
func TestUploadAVStreamsToDisk(t *testing.T) {
	svc := newTestService(t, Config{MaxSizeMB: 10, MaxAVSizeMB: 300})
	const size = 64 << 20
	body := genBody(id3Head, size)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	m, err := svc.Upload(context.Background(), nil, body, "long.mp3", "", size)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if m.FileSize != size {
		t.Errorf("stored %d bytes, want %d", m.FileSize, size)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
		t.Errorf("allocated %d bytes streaming %d", got, size)
	}
}
