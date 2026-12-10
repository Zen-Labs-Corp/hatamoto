package media

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/s3/s3test"
)

func TestPrivatePrefix(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"media/", "media-private/", true},
		{"site-a/media/", "site-a/media-private/", true},
		{"media", "media-private/", true},
		{"", "", false},
		{"/", "", false},
	} {
		got, ok := PrivatePrefix(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("PrivatePrefix(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
		if ok {
			if err := validatePrefix(got); err != nil {
				t.Errorf("PrivatePrefix(%q) = %q is not a valid prefix: %v", tc.in, got, err)
			}
		}
	}
}

func TestS3TargetCoversPrivateSibling(t *testing.T) {
	tg := S3Target{Endpoint: "https://o.example.com", Bucket: "b", Prefix: "media/"}
	for _, prefix := range []string{"media-private/", "media-private/backups/"} {
		if !tg.SharesWith(tg.Endpoint, "b", prefix) {
			t.Errorf("SharesWith(%q) = false", prefix)
		}
		if !tg.Overlaps(tg.Endpoint, "b", prefix) {
			t.Errorf("Overlaps(%q) = false", prefix)
		}
	}
	if !tg.Overlaps(tg.Endpoint, "b", "") {
		t.Error("the whole bucket must overlap")
	}
	if tg.SharesWith(tg.Endpoint, "b", "media-other/") || tg.Overlaps(tg.Endpoint, "b", "media-other/") {
		t.Error("an unrelated sibling must not overlap")
	}
	if tg.SharesWith(tg.Endpoint, "other", "media-private/") {
		t.Error("another bucket must not share")
	}
}

func TestPrivateLocalRootAvailability(t *testing.T) {
	base := t.TempDir()
	uploads := filepath.Join(base, "uploads")
	cases := []struct {
		name, priv string
		wantErr    bool
	}{
		{"sibling", filepath.Join(base, "private", "media"), false},
		{"inside uploads", filepath.Join(uploads, "private"), true},
		{"contains uploads", base, true},
		{"same as uploads", uploads, true},
	}
	for _, tc := range cases {
		svc := NewService(nil, Config{UploadDir: uploads, BaseURL: "/media", PrivateDir: tc.priv}, quiet())
		err := svc.PrivateAvailable()
		if tc.wantErr != (err != nil) || (tc.wantErr && !errors.Is(err, ErrPrivateUnavailable)) {
			t.Errorf("%s: PrivateAvailable = %v", tc.name, err)
		}
	}
	// A symlink into the upload dir is resolved before comparing.
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(uploads, link); err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, Config{UploadDir: uploads, BaseURL: "/media", PrivateDir: filepath.Join(link, "p")}, quiet())
	if err := svc.PrivateAvailable(); !errors.Is(err, ErrPrivateUnavailable) {
		t.Errorf("symlinked nested dir: %v", err)
	}
}

func TestPrivateLocalStoreIsLazyAndMode0700(t *testing.T) {
	base := t.TempDir()
	priv := filepath.Join(base, "private", "media")
	svc := NewService(nil, Config{UploadDir: filepath.Join(base, "uploads"), BaseURL: "/media", PrivateDir: priv}, quiet())
	if _, err := os.Stat(priv); err == nil {
		t.Fatal("private dir created before the first private write")
	}
	st, loc, err := svc.storeFor(true)
	if err != nil || st == nil || loc == nil {
		t.Fatalf("storeFor(true) = %v %v %v", st, loc, err)
	}
	fi, err := os.Stat(priv)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("private dir = %v %v", fi, err)
	}
	if _, err := st.Put(context.Background(), "a/b.bin", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "uploads", "a", "b.bin")); err == nil {
		t.Fatal("private bytes landed in the upload dir")
	}
	pub, _, _ := svc.storeFor(false)
	if pub != svc.store {
		t.Fatal("storeFor(false) is not the public store")
	}
}

func TestPrivateNotConfiguredFailsClosed(t *testing.T) {
	svc := NewService(nil, Config{UploadDir: t.TempDir(), BaseURL: "/media"}, quiet())
	if _, _, err := svc.storeFor(true); !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("storeFor(true) = %v", err)
	}
}

func privS3Env(fake *s3test.Server, prefix string) map[string]string {
	return map[string]string{
		EnvStorage: "s3", EnvS3Endpoint: fake.URL, EnvS3Region: s3test.Region, EnvS3Bucket: s3test.Bucket,
		EnvS3Prefix: prefix, EnvS3AccessKey: s3test.AccessKey, EnvS3SecretKey: s3test.SecretKey,
	}
}

func TestConfigFromServerPrivateS3Prefix(t *testing.T) {
	fake := s3test.NewServer(t)
	cfg, err := ConfigFromServer(config.ServerConfig{}, envMap(privS3Env(fake, "media/")), nil)
	if err != nil || cfg.PrivateErr != nil {
		t.Fatalf("ConfigFromServer = %v, private %v", err, cfg.PrivateErr)
	}
	ps, ok := cfg.PrivateStore.(*S3Store)
	if !ok || ps.prefix != "media-private/" {
		t.Fatalf("private store = %#v", cfg.PrivateStore)
	}
	svc := NewService(nil, cfg, quiet())
	if err := svc.PrivateAvailable(); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Put(context.Background(), "k.bin", strings.NewReader("secret")); err != nil {
		t.Fatal(err)
	}
	// The public store, rooted at the media prefix, cannot see it.
	if body, err := cfg.Store.Get(context.Background(), "k.bin"); err == nil {
		body.Close()
		t.Fatal("public store served a private object")
	}
	body, err := ps.Get(context.Background(), "k.bin")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "secret" {
		t.Fatalf("got %q", b)
	}
}

func TestConfigFromServerEmptyPrefixFailsClosed(t *testing.T) {
	fake := s3test.NewServer(t)
	cfg, err := ConfigFromServer(config.ServerConfig{}, envMap(privS3Env(fake, "")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(cfg.PrivateErr, ErrPrivateUnavailable) || cfg.PrivateStore != nil {
		t.Fatalf("private = %v, %v", cfg.PrivateStore, cfg.PrivateErr)
	}
	svc := NewService(nil, cfg, quiet())
	if _, _, err := svc.storeFor(true); !errors.Is(err, ErrPrivateUnavailable) {
		t.Fatalf("storeFor(true) = %v", err)
	}
}

func TestConfigFromServerLocalPrivateDir(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HATAMOTO_DATA", data)
	cfg, err := ConfigFromServer(config.ServerConfig{MediaUploadDir: filepath.Join(data, "uploads")}, envMap(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(data, "private", "media"); cfg.PrivateDir != want {
		t.Fatalf("PrivateDir = %q, want %q", cfg.PrivateDir, want)
	}
	if err := NewService(nil, cfg, quiet()).PrivateAvailable(); err != nil {
		t.Fatal(err)
	}
}

// Two first private uses at once must not race on the lazily built store.
func TestStoreForPrivateLazyInitIsRaceFree(t *testing.T) {
	svc, _, _, _ := newPrivateService(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := svc.storeFor(true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
