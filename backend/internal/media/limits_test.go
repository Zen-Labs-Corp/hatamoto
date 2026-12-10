package media

import (
	"errors"
	"testing"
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
