package backup

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/portability"
	"hatamoto.dev/core/internal/s3/s3test"
)

// On object storage the media manifest lists the private objects apart, read
// from the private store; a private key the store lacks is counted as missing.
func TestBackupManifestListsPrivateObjects(t *testing.T) {
	ctx := context.Background()
	fake := s3test.NewServer(t)
	r, got := s3Rig(t, fake)
	priv, err := media.NewS3Store(media.S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
		Prefix: "site-private/", AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.e.opts.PrivateMediaStore = priv
	if _, err := priv.Put(ctx, "2026/secret.pdf", strings.NewReader("pdf")); err != nil {
		t.Fatal(err)
	}
	inner := r.e.exportFn
	r.e.exportFn = func(ctx context.Context, w io.Writer, o portability.ExportOptions) (*portability.Manifest, error) {
		o.OnPrivateMedia("2026/secret.pdf")
		o.OnPrivateMedia("2026/gone.pdf")
		return inner(ctx, w, o)
	}

	info, err := r.e.Create(ctx, Request{Kind: KindManual})
	if err != nil {
		t.Fatal(err)
	}
	if got.PrivateStore != priv || got.OnPrivateMedia == nil {
		t.Errorf("export options = %+v", got)
	}
	arch := filepath.Join(r.data, "backups", info.ID+".tar")
	var mm mediaManifest
	if err := jsonx.Unmarshal(archiveEntry(t, arch, mediaManifestName), &mm, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	want := mediaManifestFile{Key: "2026/secret.pdf", Size: 3, SHA256: sumOf("pdf")}
	if len(mm.Files) != 0 || len(mm.Private) != 1 || mm.Private[0] != want {
		t.Fatalf("manifest = %+v, want one private file %+v", mm, want)
	}
	var mf manifest
	if err := jsonx.Unmarshal(archiveEntry(t, arch, manifestName), &mf, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if mf.MediaMissing != 1 {
		t.Errorf("missing = %d, want the one absent private object", mf.MediaMissing)
	}
}

// A local backup hands the export the private directory.
func TestLocalBackupPassesPrivateDir(t *testing.T) {
	r := newRig(t)
	r.e.opts.PrivateMediaDir = filepath.Join(r.data, "private", "media")
	var got portability.ExportOptions
	inner := r.e.exportFn
	r.e.exportFn = func(ctx context.Context, w io.Writer, o portability.ExportOptions) (*portability.Manifest, error) {
		got = o
		return inner(ctx, w, o)
	}
	if _, err := r.e.Create(context.Background(), Request{Kind: KindManual}); err != nil {
		t.Fatal(err)
	}
	if got.PrivateDir != r.e.opts.PrivateMediaDir || got.PrivateStore != nil {
		t.Errorf("export options = %+v", got)
	}
}
