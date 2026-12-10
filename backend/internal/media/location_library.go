package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/google/uuid"
)

// LocationRepo is what the library pass needs; *PostgresRepository has it.
type LocationRepo interface {
	ListAllAfter(ctx context.Context, after uuid.UUID, limit int) ([]*Media, error)
	// SetFileSize sets file_size to size where it is still old; false means
	// the row changed meanwhile.
	SetFileSize(ctx context.Context, id uuid.UUID, old, size int64) (bool, error)
}

// StripLocationOptions configures StripLocationLibrary.
type StripLocationOptions struct {
	// DryRun counts the files that carry location tags and writes nothing.
	DryRun bool
}

// SkippedMedia is an image row whose format has no location rewrite.
type SkippedMedia struct{ Key, Mime string }

// StripLocationResult is the outcome of StripLocationLibrary. Checked counts
// the public JPEG, PNG and WebP originals read; Carrying those that had
// location tags; Rewritten those written back; Private the files left alone
// because they are not public.
type StripLocationResult struct {
	Checked, Carrying, Rewritten, Private int
	Failed                                []error
	Skipped                               []SkippedMedia
}

const stripLocationPage = 500

// unsupportedImageExt are image formats stored under other MIME types that
// have no location rewrite.
var unsupportedImageExt = map[string]bool{
	".heic": true, ".heif": true, ".avif": true, ".dng": true, ".cr2": true, ".cr3": true,
	".nef": true, ".arw": true, ".orf": true, ".rw2": true, ".raf": true, ".tif": true, ".tiff": true,
}

// StripLocationLibrary removes location tags from the stored originals of the
// public JPEG, PNG and WebP images. A file without tags is not written, so a
// second run rewrites nothing. A failure on one file is recorded and the walk
// goes on; a cancelled ctx stops it.
func StripLocationLibrary(ctx context.Context, repo LocationRepo, store BlobStore, opts StripLocationOptions) (StripLocationResult, error) {
	var res StripLocationResult
	after := uuid.Nil
	for {
		page, err := repo.ListAllAfter(ctx, after, stripLocationPage)
		if err != nil {
			return res, fmt.Errorf("media strip-location: list media: %w", err)
		}
		for _, m := range page {
			after = m.ID
			if err := ctx.Err(); err != nil {
				return res, err
			}
			switch {
			case !isPublic(m):
				res.Private++
			case canStripLocation(m.MimeType):
				res.Checked++
				stripLocationOne(ctx, repo, store, m, opts, &res)
			case notRewritable(m):
				res.Skipped = append(res.Skipped, SkippedMedia{Key: m.StoragePath, Mime: m.MimeType})
			}
		}
		if len(page) < stripLocationPage {
			return res, nil
		}
	}
}

func notRewritable(m *Media) bool {
	if strings.HasPrefix(m.MimeType, "image/") && m.MimeType != svgMIME {
		return true
	}
	for _, name := range []string{m.OriginalFilename, m.StoragePath} {
		if unsupportedImageExt[strings.ToLower(path.Ext(name))] {
			return true
		}
	}
	return false
}

func stripLocationOne(ctx context.Context, repo LocationRepo, store BlobStore, m *Media, opts StripLocationOptions, res *StripLocationResult) {
	fail := func(err error) {
		res.Failed = append(res.Failed, fmt.Errorf("%s: %w", DisplayKey(m.StoragePath), err))
	}
	rc, err := store.Get(ctx, m.StoragePath)
	if err != nil {
		fail(err)
		return
	}
	defer rc.Close()
	dst, err := os.CreateTemp("", "hatamoto-media-strip-*")
	if err != nil {
		fail(err)
		return
	}
	defer os.Remove(dst.Name())
	defer dst.Close()
	sum := sha256.New()
	tee := io.TeeReader(rc, sum)
	changed, err := stripLocation(dst, tee, m.MimeType)
	if err == nil {
		_, err = io.Copy(io.Discard, tee) // the hash covers the whole blob
	}
	if err != nil {
		fail(err)
		return
	}
	if !changed {
		return
	}
	res.Carrying++
	if opts.DryRun {
		return
	}
	st, err := dst.Stat()
	if err != nil {
		fail(err)
		return
	}
	size := st.Size()
	// The row is claimed before the blob is touched: if a Replace updated it
	// since it was read, nothing is written and its picture stays.
	ok, err := repo.SetFileSize(ctx, m.ID, m.FileSize, size)
	if err != nil {
		fail(err)
		return
	}
	if !ok {
		fail(errChangedDuringRun)
		return
	}
	// A Replace that moved its file in but has not updated the row yet is
	// caught here: the blob is no longer the one that was stripped.
	if same, err := blobUnchanged(ctx, store, m.StoragePath, sum.Sum(nil)); err != nil || !same {
		_, _ = repo.SetFileSize(ctx, m.ID, size, m.FileSize) // a no-op if the row moved on
		if err == nil {
			err = errChangedDuringRun
		}
		fail(err)
		return
	}
	if _, err := writeBack(ctx, store, m.StoragePath, dst); err != nil {
		_, _ = repo.SetFileSize(ctx, m.ID, size, m.FileSize)
		fail(err)
		return
	}
	res.Rewritten++
}

var errChangedDuringRun = errors.New("changed during the run; the file was left as it is")

// blobUnchanged reports whether the blob at key still has the given sha256.
func blobUnchanged(ctx context.Context, store BlobStore, key string, want []byte) (bool, error) {
	rc, err := store.Get(ctx, key)
	if err != nil {
		return false, err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return false, err
	}
	return bytes.Equal(h.Sum(nil), want), nil
}

// writeBack replaces key with the contents of f. The local store is written
// to a temporary key and renamed over the original, so an interruption never
// leaves a partial original; an object store replaces an object atomically.
func writeBack(ctx context.Context, store BlobStore, key string, f *os.File) (int64, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	ls, ok := store.(*localStore)
	if !ok {
		return store.Put(ctx, key, f)
	}
	tmp := key + "." + uuid.NewString() + ".strip"
	n, err := ls.Put(ctx, tmp, f)
	if err != nil {
		_ = ls.Delete(ctx, tmp)
		return 0, err
	}
	if err := ls.rename(tmp, key); err != nil {
		_ = ls.Delete(ctx, tmp)
		return 0, err
	}
	return n, nil
}
