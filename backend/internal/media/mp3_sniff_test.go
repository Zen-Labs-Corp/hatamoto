package media

import (
	"bytes"
	"testing"
)

// mp3Frames is n silent layer III frames with the given header, each size bytes long.
func mp3Frames(header [4]byte, size, n int) []byte {
	return bytes.Repeat(append(header[:], make([]byte, size-4)...), n)
}

// An MP3 without an ID3 tag starts with an audio frame.
func TestSniffMP3WithoutTag(t *testing.T) {
	for name, head := range map[string][]byte{
		"MPEG 1, 128 kbit/s, 44.1 kHz":  mp3Frames([4]byte{0xff, 0xfb, 0x90, 0x00}, 417, 3),
		"MPEG 1, 320 kbit/s, 48 kHz":    mp3Frames([4]byte{0xff, 0xfb, 0xe4, 0x00}, 960, 3),
		"MPEG 1, 192 kbit/s, 32 kHz":    mp3Frames([4]byte{0xff, 0xfb, 0xb8, 0x00}, 864, 3),
		"MPEG 2, 64 kbit/s, 22.05 kHz":  mp3Frames([4]byte{0xff, 0xf3, 0x80, 0x00}, 208, 6),
		"MPEG 2.5, 32 kbit/s, 11.025 k": mp3Frames([4]byte{0xff, 0xe3, 0x40, 0x00}, 208, 6),
		"with an ID3 tag":               append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), mp3Frames([4]byte{0xff, 0xfb, 0x90, 0x00}, 417, 2)...),
	} {
		if got := SniffUpload(head[:min(len(head), SniffLen)]); got != "audio/mpeg" {
			t.Errorf("%s: %q, want audio/mpeg", name, got)
		}
	}
	for name, head := range map[string][]byte{
		"one frame header, then other bytes": append(mp3Frames([4]byte{0xff, 0xfb, 0x90, 0x00}, 417, 1), bytes.Repeat([]byte{7}, 500)...),
		"only 0xff":                          bytes.Repeat([]byte{0xff}, SniffLen),
		"MPEG layer II":                      mp3Frames([4]byte{0xff, 0xfd, 0x90, 0x00}, 417, 3),
		"a cut header":                       {0xff, 0xfb, 0x90},
	} {
		if got := SniffUpload(head); got == "audio/mpeg" {
			t.Errorf("%s was taken for an MP3", name)
		}
	}
}
