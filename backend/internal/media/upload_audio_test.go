package media

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func audioBytes(head string) []byte {
	return append([]byte(head), make([]byte, SniffLen)...)
}

// Go's sniffer yields audio/mpeg only for an ID3-tagged MP3; a raw MP3 without
// ID3 is not recognised and stays refused.
func TestUploadAudio_Accepted(t *testing.T) {
	cases := []struct {
		name, filename, wantMIME string
		data                     []byte
	}{
		{"mp3", "x.mp3", "audio/mpeg", audioBytes("ID3\x03\x00\x00\x00\x00\x00\x00")},
		{"ogg", "x.ogg", "application/ogg", audioBytes("OggS\x00")},
		{"oga", "x.oga", "application/ogg", audioBytes("OggS\x00")},
		{"m4a", "x.m4a", "video/mp4", audioBytes("\x00\x00\x00\x1cftypM4A \x00\x00\x00\x00M4A mp42isom")},
		{"wav", "x.wav", "audio/wave", audioBytes("RIFF\x24\x00\x00\x00WAVEfmt ")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
			m, err := svc.Upload(context.Background(), nil, bytes.NewReader(c.data), c.filename, "application/octet-stream", int64(len(c.data)))
			if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if m.MimeType != c.wantMIME {
				t.Errorf("MimeType = %q, want %q", m.MimeType, c.wantMIME)
			}
			head := c.data[:SniffLen]
			ct := SniffContentType(head)
			if ct != c.wantMIME {
				t.Errorf("SniffContentType = %q, want %q", ct, c.wantMIME)
			}
			if _, ok := AllowedExtensionsForMIME(ct); !ok {
				t.Errorf("AllowedExtensionsForMIME(%q) not allowed", ct)
			}
		})
	}
	if got := MIMEForExtension(".m4a"); got != "video/mp4" {
		t.Errorf("MIMEForExtension(.m4a) = %q", got)
	}
}

func TestUploadAudio_Refused(t *testing.T) {
	mp3 := audioBytes("ID3\x03\x00\x00\x00\x00\x00\x00")
	cases := []struct {
		name, filename string
		data           []byte
	}{
		{"html named mp3", "x.mp3", audioBytes("<!doctype html><html>")},
		{"mp3 bytes named wav", "x.wav", mp3},
	}
	for _, c := range cases {
		svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
		if _, err := svc.Upload(context.Background(), nil, bytes.NewReader(c.data), c.filename, "audio/mpeg", int64(len(c.data))); !errors.Is(err, ErrInvalidMimeType) {
			t.Errorf("%s: err = %v, want ErrInvalidMimeType", c.name, err)
		}
	}
}
