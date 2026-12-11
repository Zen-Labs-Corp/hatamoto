package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hatamoto.dev/core/internal/safefetch"
)

func TestDownloadRefusesPrivateHostByDefault(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()
	client := safefetch.NewClient(safefetch.ClientOptions{})
	if _, _, _, err := download(context.Background(), client, srv.URL+"/x.png", t.TempDir(), 1<<20); err == nil {
		t.Fatal("a loopback address was fetched")
	}
	if hit {
		t.Fatal("the loopback server was reached")
	}
	if _, _, _, err := download(context.Background(), client, "http://127.0.0.1:1/x.png", t.TempDir(), 1<<20); err == nil {
		t.Fatal("a loopback address was fetched")
	}
}

func TestFileNameFitsTheSniffedType(t *testing.T) {
	for _, c := range []struct{ url, mime, want string }{
		{"https://cdn.example.test/img/1.png", "image/png", "1.png"},
		{"https://cdn.example.test/img/photo", "image/jpeg", "photo.jpg"},
		{"https://cdn.example.test/img/pic.jpg?w=300", "image/png", "pic.png"},
		{"https://cdn.example.test/", "image/gif", "image.gif"},
	} {
		if got := fileName(c.url, c.mime); got != c.want {
			t.Errorf("fileName(%q, %q) = %q, want %q", c.url, c.mime, got, c.want)
		}
	}
}

func TestFileNameForAudio(t *testing.T) {
	for _, c := range []struct{ url, mime, want string }{
		{"https://x.example.test/a/ep", "audio/mpeg", "ep.mp3"},
		{"https://x.example.test/", "audio/mpeg", "audio.mp3"},
		{"https://x.example.test/a/ep.bin", "video/mp4", "ep.m4a"},
		{"https://x.example.test/a/ep.mp3", "audio/mpeg", "ep.mp3"},
	} {
		if got := fileNameFor(c.url, c.mime, "audio"); got != c.want {
			t.Errorf("fileNameFor(%q, %q) = %q, want %q", c.url, c.mime, got, c.want)
		}
	}
}

func TestAudioSources(t *testing.T) {
	exp := readFixtureFeed(t, "audio.xml")
	exp.Posts = append(exp.Posts, exp.Posts[0]) // the same address twice
	r := &Runner{exp: exp, opts: Options{CopyAudio: true}, fieldMap: map[string]string{FieldAudioURL: "audio_url"}}
	srcs, declared := r.audioSources()
	if len(srcs) != 2 || srcs[0] != "https://cdn.example.test/a/one.mp3" || declared[srcs[0]] != 1234567 || declared[srcs[1]] != 0 {
		t.Errorf("sources = %v, declared = %v", srcs, declared)
	}
	r.opts.CopyAudio = false
	if srcs, _ := r.audioSources(); len(srcs) != 0 {
		t.Errorf("audio listed while keeping: %v", srcs)
	}
	r.opts.CopyAudio, r.fieldMap = true, map[string]string{}
	if srcs, _ := r.audioSources(); len(srcs) != 0 {
		t.Errorf("audio listed while unmapped: %v", srcs)
	}
}

func TestNewAudioClientOutlastsTheImageTimeout(t *testing.T) {
	if got := newAudioClient(false, 50<<20).Timeout; got <= 30*time.Second {
		t.Errorf("audio timeout = %v, want more than the 30s default", got)
	}
	small, large := newAudioClient(false, 1<<20).Timeout, newAudioClient(false, 2<<30).Timeout
	if large <= small {
		t.Errorf("timeout does not scale with the limit: %v vs %v", small, large)
	}
	if huge := newAudioClient(false, 1<<40).Timeout; huge != time.Hour {
		t.Errorf("timeout = %v, want it capped at 1h", huge)
	}
	c := newAudioClient(false, 50<<20)
	if got := c.Transport.(*http.Transport).ResponseHeaderTimeout; got != 30*time.Second {
		t.Errorf("response header timeout = %v, want 30s", got)
	}
}
