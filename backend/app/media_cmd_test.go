package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/s3/s3test"
)

func TestParseMediaMigrate(t *testing.T) {
	for args, ok := range map[string]bool{
		"media migrate --to s3":              true,
		"media migrate --to local --dry-run": true,
		"media migrate":                      false,
		"media migrate --to gcs":             false,
		"media migrate --to s3 extra":        false,
		"media":                              false,
	} {
		cmd, _ := parseArgs(strings.Fields(args))
		if (cmd == cmdMedia) != ok {
			t.Errorf("%q: command %v, want media=%v", args, cmd, ok)
		}
	}
}

func mediaMigrateFixture(t *testing.T) (mediaMigratePlan, *s3test.Server) {
	t.Helper()
	dir := t.TempDir()
	local, err := media.NewLocalStore(dir, "/media")
	if err != nil {
		t.Fatal(err)
	}
	fake := s3test.NewServer(t)
	st, err := media.NewS3Store(media.S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
		Prefix: "sites/a/media/", AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := []*media.Media{{StoragePath: "2026/01/a.png"}, {StoragePath: "2026/01/b.png"}}
	for _, m := range rows {
		if _, err := local.Put(context.Background(), m.StoragePath, strings.NewReader("data-"+m.StoragePath)); err != nil {
			t.Fatal(err)
		}
	}
	return mediaMigratePlan{
		mediaMigrateFlags: mediaMigrateFlags{to: "s3"},
		from:              local, dest: st,
		bucket: s3test.Bucket + "/sites/a/media/", source: dir,
		list: func(context.Context) ([]*media.Media, error) { return rows, nil },
	}, fake
}

func TestMediaMigrateOutput(t *testing.T) {
	p, fake := mediaMigrateFixture(t)
	var out bytes.Buffer
	if err := mediaMigrate(context.Background(), p, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"media migrate: local -> s3\n",
		"  bucket  backups/sites/a/media/\n",
		"  [2/2] ", "  done\n",
		"copied           2   verified sha256\n",
		"skipped          0   already at the destination, same sha256\n",
		"failed           0\n",
		"source kept: " + p.source + "\n",
		"next: set MEDIA_STORAGE=s3 and restart\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if len(fake.Objects()) != 2 {
		t.Fatalf("objects: %d", len(fake.Objects()))
	}

	out.Reset()
	if err := mediaMigrate(context.Background(), p, &out); err != nil || !strings.Contains(out.String(), "skipped          2") {
		t.Fatalf("rerun: %v\n%s", err, out.String())
	}
}

func TestMediaMigrateDryRunAndFailure(t *testing.T) {
	p, fake := mediaMigrateFixture(t)
	p.dryRun = true
	var out bytes.Buffer
	if err := mediaMigrate(context.Background(), p, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "(dry run)") || !strings.Contains(out.String(), "would copy") || strings.Contains(out.String(), "next:") || len(fake.Objects()) != 0 {
		t.Fatalf("dry run:\n%s", out.String())
	}

	// A row whose file is missing fails the run with a non-zero exit.
	p.dryRun = false
	p.list = func(context.Context) ([]*media.Media, error) {
		return []*media.Media{{StoragePath: "missing.png"}}, nil
	}
	out.Reset()
	err := mediaMigrate(context.Background(), p, &out)
	var ee exitError
	if !errors.As(err, &ee) || ee.code != 1 || !strings.Contains(out.String(), "failed           1") || strings.Contains(out.String(), "next:") {
		t.Fatalf("failure: %v\n%s", err, out.String())
	}
}

// keysetRepo serves rows ordered by id only, as the real keyset query does.
type keysetRepo struct{ rows []*media.Media }

func (r keysetRepo) ListAllAfter(_ context.Context, after uuid.UUID, limit int) ([]*media.Media, error) {
	var out []*media.Media
	for _, m := range r.rows {
		if bytes.Compare(m.ID[:], after[:]) > 0 && len(out) < limit {
			out = append(out, m)
		}
	}
	return out, nil
}

func TestListAllMediaVisitsEveryRowOnce(t *testing.T) {
	var rows []*media.Media
	for i := 1; i <= 1203; i++ { // more than two pages
		rows = append(rows, &media.Media{ID: uuid.UUID{0, byte(i >> 8), byte(i)}})
	}
	got, err := listAllMedia(context.Background(), keysetRepo{rows})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]bool{}
	for _, m := range got {
		seen[m.ID] = true
	}
	if len(got) != len(rows) || len(seen) != len(rows) {
		t.Errorf("got %d rows (%d distinct), want %d", len(got), len(seen), len(rows))
	}
}

func TestParseMediaSweep(t *testing.T) {
	f, err := parseMediaSweepArgs(nil)
	if err != nil || f.apply || f.olderThan != 24*time.Hour {
		t.Fatalf("defaults = %+v, %v", f, err)
	}
	f, err = parseMediaSweepArgs([]string{"--apply", "--older-than", "72h"})
	if err != nil || !f.apply || f.olderThan != 72*time.Hour {
		t.Fatalf("flags = %+v, %v", f, err)
	}
	for _, bad := range []string{"--older-than soon", "--older-than 30m", "--older-than 23h", "--older-than 1h", "--older-than 0s", "extra"} {
		if _, err := parseMediaSweepArgs(strings.Fields(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for args, ok := range map[string]bool{
		"media sweep":                  true,
		"media sweep --apply":          true,
		"media sweep --older-than 10m": false,
		"media sweep --to s3":          false,
	} {
		cmd, _ := parseArgs(strings.Fields(args))
		if (cmd == cmdMedia) != ok {
			t.Errorf("%q: command %v, want media=%v", args, cmd, ok)
		}
	}
}

func TestMediaSweepDryRunAndApply(t *testing.T) {
	fake := s3test.NewServer(t)
	st, err := media.NewS3Store(media.S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
		Prefix: "sites/a/", AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
	if err != nil {
		t.Fatal(err)
	}
	const dir = "2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3/"
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	old := now.Add(-72 * time.Hour)
	fake.PutAt("sites/a/"+dir+"kept.png", []byte("12345"), nil, old)
	fake.PutAt("sites/a/"+dir+"orphan.png", []byte("123456"), nil, old)
	fake.PutAt("sites/a/"+dir+"new.png", []byte("123"), nil, now.Add(-time.Minute))
	fake.PutAt("sites/offsite/backup", []byte("1234"), nil, old)
	plan := mediaSweepPlan{
		mediaSweepFlags: mediaSweepFlags{olderThan: 24 * time.Hour},
		store:           st, bucket: s3test.Bucket + "/sites/a/", now: now,
		loadKeys: func(context.Context) (map[string]struct{}, error) {
			return map[string]struct{}{dir + "kept.png": {}}, nil
		},
	}

	var out bytes.Buffer
	if err := mediaSweep(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"dry run: 1 orphan objects under backups/sites/a/ older than 24h (6 B):\n",
		"  " + dir + "orphan.png  6 B  2026-02-26T12:00:00Z\n",
		"run with --apply to delete them\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output lacks %q:\n%s", want, out.String())
		}
	}
	if len(fake.Objects()) != 4 {
		t.Fatalf("a dry run deleted objects: %d left", len(fake.Objects()))
	}

	plan.apply = true
	out.Reset()
	if err := mediaSweep(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "deleted 1 orphan objects (6 B)\n") {
		t.Errorf("apply output:\n%s", out.String())
	}
	left := fake.Objects()
	if _, ok := left["sites/a/"+dir+"orphan.png"]; ok || len(left) != 3 {
		t.Errorf("objects after apply = %d, orphan still there = %v", len(left), ok)
	}
}

func TestParseMediaAdopt(t *testing.T) {
	f, err := parseMediaAdoptArgs(nil)
	if err != nil || f.apply || f.dir != "" || f.olderThan != 24*time.Hour {
		t.Fatalf("defaults = %+v, %v", f, err)
	}
	f, err = parseMediaAdoptArgs([]string{"wp/2020", "--apply", "--older-than", "2h"})
	if err != nil || !f.apply || f.dir != "wp/2020" || f.olderThan != 2*time.Hour {
		t.Fatalf("flags = %+v, %v", f, err)
	}
	for args, ok := range map[string]bool{
		"media adopt":            true,
		"media adopt /":          true,
		"media adopt wp --apply": true,
		"media adopt ../x":       false,
		"media adopt a/../../b":  false,
		"media adopt a b":        false,
		"media adopt --to s3":    false,
	} {
		cmd, _ := parseArgs(strings.Fields(args))
		if (cmd == cmdMedia) != ok {
			t.Errorf("%q: command %v, want media=%v", args, cmd, ok)
		}
	}
}

type adoptRepoStub struct {
	keys    map[string]struct{}
	created []*media.Media
}

func (r *adoptRepoStub) ReferencedKeys(context.Context) (map[string]struct{}, error) {
	return r.keys, nil
}

func (r *adoptRepoStub) Create(_ context.Context, m *media.Media) error {
	r.created = append(r.created, m)
	r.keys[m.StoragePath] = struct{}{}
	return nil
}

func TestMediaAdoptDryRunAndApply(t *testing.T) {
	store, err := media.NewLocalStore(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	for key, body := range map[string]string{"logo.png": "123", "wp/2020/01/hero.png": "12345", "docs/a.xyz": "1", "seen.png": "1"} {
		if _, err := store.Put(context.Background(), key, strings.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	repo := &adoptRepoStub{keys: map[string]struct{}{"seen.png": {}}}
	plan := mediaAdoptPlan{repo: repo, lister: store.(media.Lister), provider: "local"}

	var out bytes.Buffer
	if err := mediaAdopt(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"would adopt 3 files (dry run; --apply to create the rows):\n",
		"  docs/a.xyz  application/octet-stream  1 B  folder /docs\n",
		"  logo.png  image/png  3 B  folder /\n",
		"  wp/2020/01/hero.png  image/png  5 B  folder /wp/2020/01\n",
		"skipped: 1 already have a row\n", "application/octet-stream",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output lacks %q:\n%s", want, out.String())
		}
	}
	if len(repo.created) != 0 {
		t.Fatalf("a dry run created %d rows", len(repo.created))
	}

	plan.apply = true
	out.Reset()
	if err := mediaAdopt(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "adopted 3 files (rows created, no variants)\n") || len(repo.created) != 3 {
		t.Errorf("apply output (%d rows):\n%s", len(repo.created), out.String())
	}

	out.Reset()
	if err := mediaAdopt(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "adopted 0 files") || !strings.Contains(out.String(), "skipped: 4 already have a row\n") || len(repo.created) != 3 {
		t.Errorf("second run output:\n%s", out.String())
	}
}

func TestMediaAdoptReportsTooNewFiles(t *testing.T) {
	store, err := media.NewLocalStore(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(context.Background(), "fresh.png", strings.NewReader("1")); err != nil {
		t.Fatal(err)
	}
	repo := &adoptRepoStub{keys: map[string]struct{}{}}
	plan := mediaAdoptPlan{mediaAdoptFlags: mediaAdoptFlags{apply: true, olderThan: 24 * time.Hour}, repo: repo, lister: store.(media.Lister), provider: "local"}
	var out bytes.Buffer
	if err := mediaAdopt(context.Background(), plan, &out); err != nil {
		t.Fatal(err)
	}
	if len(repo.created) != 0 || !strings.Contains(out.String(), "skipped: 1 files younger than 24h (too new") || !strings.Contains(out.String(), "--older-than 0") {
		t.Errorf("created %d rows, output:\n%s", len(repo.created), out.String())
	}
}

func TestOpenAdoptStoreUsesConfiguredBaseURL(t *testing.T) {
	store, provider, err := openAdoptStore(func(string) string { return "" }, t.TempDir(), "https://cdn.example/m")
	if err != nil {
		t.Fatal(err)
	}
	if got := store.URL("a/b.png"); got != "https://cdn.example/m/a/b.png" || provider != "local" {
		t.Errorf("URL = %q, provider = %q; want the configured base", got, provider)
	}
}

func TestParseMediaStripLocation(t *testing.T) {
	for args, ok := range map[string]bool{
		"media strip-location":             true,
		"media strip-location --dry-run":   true,
		"media strip-location extra":       false,
		"media strip-location --apply":     false,
		"media strip-location --dry-run x": false,
	} {
		cmd, _ := parseArgs(strings.Fields(args))
		if (cmd == cmdMedia) != ok {
			t.Errorf("%q: command %v, want media=%v", args, cmd, ok)
		}
	}
}

// jpegWithGPS is a small JPEG with an XMP packet that holds a GPS position.
func jpegWithGPS(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	xmp := "http://ns.adobe.com/xap/1.0/\x00" + `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description rdf:about="" xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:GPSLatitude="52,31.2N"/></rdf:RDF></x:xmpmeta>`
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(xmp)+2))
	b := buf.Bytes()
	return append(append(append([]byte{}, b[:2]...), append(seg, xmp...)...), b[2:]...)
}

type stripRepoStub struct {
	rows  []*media.Media
	sizes int
}

func (r *stripRepoStub) ListAllAfter(_ context.Context, after uuid.UUID, _ int) ([]*media.Media, error) {
	if after != uuid.Nil {
		return nil, nil
	}
	return r.rows, nil
}

func (r *stripRepoStub) SetFileSize(_ context.Context, id uuid.UUID, old, size int64) (bool, error) {
	r.sizes++
	for _, m := range r.rows {
		if m.ID == id {
			m.FileSize = size
		}
	}
	return true, nil
}

func stripFixture(t *testing.T) (*stripRepoStub, media.BlobStore, []byte) {
	t.Helper()
	store, err := media.NewLocalStore(t.TempDir(), "/media")
	if err != nil {
		t.Fatal(err)
	}
	in := jpegWithGPS(t)
	repo := &stripRepoStub{}
	for key, mime := range map[string]string{"a.jpg": "image/jpeg", "b.gif": "image/gif"} {
		data := in
		if mime == "image/gif" {
			data = []byte("GIF89a")
		}
		if _, err := store.Put(context.Background(), key, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		repo.rows = append(repo.rows, &media.Media{ID: uuid.New(), StoragePath: key, MimeType: mime, FileSize: int64(len(data))})
	}
	return repo, store, in
}

func TestMediaStripLocationDryRunAndApply(t *testing.T) {
	ctx := context.Background()
	repo, store, in := stripFixture(t)
	audits := 0
	plan := mediaStripPlan{mediaStripFlags: mediaStripFlags{dryRun: true}, repo: repo, store: store,
		audit: func(context.Context, string, string, map[string]any) { audits++ }}

	var out bytes.Buffer
	if err := mediaStripLocation(ctx, plan, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 public images checked, 1 carry location tags (would be rewritten)\n", "skipped (not rewritten: format has no location rewrite): 1\n", "  b.gif  image/gif\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output lacks %q:\n%s", want, out.String())
		}
	}
	if got := readBlob(t, store, "a.jpg"); !bytes.Equal(got, in) || repo.sizes != 0 || audits != 0 {
		t.Fatal("a dry run wrote something")
	}

	plan.dryRun = false
	out.Reset()
	if err := mediaStripLocation(ctx, plan, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "1 rewritten, 0 failed.\n") || audits != 1 || repo.sizes != 1 {
		t.Errorf("apply output (audits %d):\n%s", audits, out.String())
	}
	if got := readBlob(t, store, "a.jpg"); bytes.Contains(got, []byte("GPSLatitude")) || len(got) != len(in) {
		t.Error("location tags survived")
	}

	out.Reset()
	if err := mediaStripLocation(ctx, plan, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "0 rewritten, 0 failed.\n") || audits != 1 {
		t.Errorf("second run output:\n%s", out.String())
	}
}

func TestMediaStripLocationFailureExitsNonZero(t *testing.T) {
	repo, store, _ := stripFixture(t)
	if err := store.Delete(context.Background(), "a.jpg"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := mediaStripLocation(context.Background(), mediaStripPlan{repo: repo, store: store}, &out)
	if err != (exitError{1}) {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(out.String(), "0 rewritten, 1 failed.") || !strings.Contains(out.String(), "failed: a.jpg") {
		t.Errorf("output:\n%s", out.String())
	}
}

func readBlob(t *testing.T, store media.BlobStore, key string) []byte {
	t.Helper()
	rc, err := store.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var b bytes.Buffer
	b.ReadFrom(rc)
	return b.Bytes()
}
