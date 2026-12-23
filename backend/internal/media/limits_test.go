package media

import (
	"errors"
	"testing"

	"hatamoto.dev/core/internal/config"
)

func TestIsAudioVideoMIME(t *testing.T) {
	for m, want := range map[string]bool{
		"audio/mpeg": true, "audio/wave": true, "video/mp4": true, "video/webm": true, "application/ogg": true,
		"image/jpeg": false, "application/pdf": false, "image/svg+xml": false,
	} {
		if got := IsAudioVideoMIME(m); got != want {
			t.Errorf("IsAudioVideoMIME(%q) = %v, want %v", m, got, want)
		}
	}
}

func TestLimitFallsBackToGeneral(t *testing.T) {
	c := Config{MaxSizeMB: 1}
	if got := c.LimitMBFor("audio/mpeg"); got != 1 {
		t.Errorf("AV limit = %d, want 1", got)
	}
	c.MaxAVSizeMB = 300
	if c.LimitMBFor("audio/mpeg") != 300 || c.LimitMBFor("image/jpeg") != 1 || c.LargestMB() != 300 {
		t.Errorf("limits = %d/%d/%d", c.LimitMBFor("audio/mpeg"), c.LimitMBFor("image/jpeg"), c.LargestMB())
	}
	if got := c.LimitBytesFor("video/mp4"); got != 300<<20 {
		t.Errorf("bytes = %d", got)
	}
}

func TestGeneratedHeadsSniffAsAV(t *testing.T) {
	heads := map[string][]byte{
		"mp3": append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 64)...),
		"mp4": append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), make([]byte, 64)...),
		"ogg": append([]byte("OggS\x00\x02"), make([]byte, 64)...),
	}
	for name, h := range heads {
		if got := SniffUpload(h); !IsAudioVideoMIME(got) {
			t.Errorf("%s head sniffs as %q, not audio/video", name, got)
		}
	}
}

func TestFileTooLargeErrorIs(t *testing.T) {
	var err error = &FileTooLargeError{LimitMB: 10}
	var fe *FileTooLargeError
	if !errors.Is(err, ErrFileTooLarge) || !errors.As(err, &fe) || fe.LimitMB != 10 {
		t.Errorf("err = %v", err)
	}
}

func TestAVLimitNeverBelowGeneral(t *testing.T) {
	c := Config{MaxSizeMB: 1000, MaxAVSizeMB: 300}
	if c.LimitMBFor("video/mp4") != 1000 || c.LargestMB() != 1000 || c.LimitBytesFor("audio/mpeg") != 1000<<20 {
		t.Errorf("limits = %d/%d", c.LimitMBFor("video/mp4"), c.LargestMB())
	}
}

func host(size, av int) Config {
	c := DefaultConfig()
	c.SetHostLimits(size, av)
	return c
}

func TestEffectiveLimits(t *testing.T) {
	ptr := func(n int) *int { return &n }
	for _, tc := range []struct {
		name         string
		c            Config
		o            Overrides
		doc, av, max int
	}{
		{"unset", host(0, 0), Overrides{}, 50, 300, 100},
		{"env 10", host(10, 0), Overrides{}, 10, 300, 10},
		{"env 80", host(80, 0), Overrides{}, 80, 300, 80},
		{"owner above ceiling", host(0, 0), Overrides{DocMB: ptr(200)}, 100, 300, 100},
		{"owner below default", host(0, 0), Overrides{DocMB: ptr(20), AVMB: ptr(120)}, 20, 120, 100},
		{"av kept at documents", host(0, 0), Overrides{AVMB: ptr(20)}, 50, 50, 100},
		{"explicit av below doc ceiling", host(0, 60), Overrides{}, 50, 60, 100},
		{"explicit av below doc ceiling, owner av", host(0, 60), Overrides{AVMB: ptr(80)}, 50, 60, 100},
		{"explicit av floored at owner doc", host(0, 60), Overrides{DocMB: ptr(70)}, 70, 70, 100},
		{"av above ceiling", host(0, 0), Overrides{AVMB: ptr(900)}, 50, 300, 100},
	} {
		e := tc.c.Effective(tc.o)
		if e.MaxSizeMB != tc.doc || e.LimitMBFor("video/mp4") != tc.av || tc.c.MaxSizeMB != tc.max {
			t.Errorf("%s: doc=%d av=%d ceiling=%d; want %d/%d/%d", tc.name, e.MaxSizeMB, e.LimitMBFor("video/mp4"), tc.c.MaxSizeMB, tc.doc, tc.av, tc.max)
		}
	}
	if got := ServerLimits(config.ServerConfig{MediaMaxSizeMB: 10}); got.MaxSizeMB != 10 || got.DefaultSizeMB != 10 {
		t.Errorf("ServerLimits(10) = %d/%d", got.MaxSizeMB, got.DefaultSizeMB)
	}
}

func TestCheapRejectNamesTheKindLimit(t *testing.T) {
	c := host(50, 300).Effective(Overrides{})
	for name, want := range map[string]int{"a.pdf": 50, "a.jpg": 50, "A.MP4": 300, "a.mp3": 300, "noext": 300} {
		if got := c.reportMBFor(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}
