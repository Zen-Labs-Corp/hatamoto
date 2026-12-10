package media

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// MoveResult is the outcome of SetFolderPrivate: files moved, files that
// failed (they keep their old location and can be retried) and files not
// attempted because the time budget ran out.
type MoveResult struct{ Moved, Failed, Remaining int }

// movedKeys maps the original and each variant of m to new random keys in the
// same directory. A new key on every move means a leftover old copy can never
// be taken for a referenced one and protected from the sweep.
func (s *Service) movedKeys(m *Media) (path string, filename string, variants []ImageVariant) {
	ext := filepath.Ext(m.StoragePath)
	filename = s.generateFilename(ext)
	dir := filepath.Dir(m.StoragePath)
	path = filepath.Join(dir, filename)
	oldBase := strings.TrimSuffix(filepath.Base(m.StoragePath), ext)
	newBase := strings.TrimSuffix(filename, filepath.Ext(filename))
	variants = make([]ImageVariant, len(m.Variants))
	for i, v := range m.Variants {
		name := filepath.Base(v.Path)
		var moved string
		if strings.HasPrefix(name, oldBase) {
			moved = newBase + strings.TrimPrefix(name, oldBase)
		} else {
			moved = fmt.Sprintf("%s_%s_%d%s", newBase, v.Size, i, filepath.Ext(name))
		}
		v.Path = filepath.Join(filepath.Dir(v.Path), moved)
		variants[i] = v
	}
	return path, filename, variants
}

// copyBlob copies key from src to dst under newKey and returns the bytes written.
func copyBlob(ctx context.Context, src BlobStore, key string, dst BlobStore, newKey string) (int64, error) {
	body, err := src.Get(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("read %q: %w", key, err)
	}
	defer body.Close()
	n, err := dst.Put(ctx, newKey, body)
	if err != nil {
		return 0, fmt.Errorf("write %q: %w", newKey, err)
	}
	return n, nil
}

// moveFile moves the original and the variants of m into the private or the
// public store, under new random keys. The order is copy, row, delete: the
// row never points at a copy that is not there, and the old copy is removed
// only once the row names the new one. m is updated in place. It does not
// notify the change observer.
func (s *Service) moveFile(ctx context.Context, m *Media, private bool) error {
	if m.Private == private {
		return nil
	}
	dst, dstLocal, err := s.storeFor(private)
	if err != nil {
		return err
	}
	src, _, err := s.storeFor(m.Private)
	if err != nil {
		return err
	}
	pr, ok := s.repo.(PrivateRepository)
	if !ok {
		return ErrPrivateUnavailable
	}

	newPath, newName, newVariants := s.movedKeys(m)
	var copied []string
	cleanup := func() {
		for _, k := range copied {
			s.removeBlobDetachedFrom(ctx, dst, k)
		}
	}
	n, err := copyBlob(ctx, src, m.StoragePath, dst, newPath)
	if err != nil {
		s.removeBlobDetachedFrom(ctx, dst, newPath)
		return err
	}
	copied = append(copied, newPath)
	if m.FileSize > 0 && n != m.FileSize {
		cleanup()
		return fmt.Errorf("copy of %q is %d bytes, want %d", m.StoragePath, n, m.FileSize)
	}
	kept := newVariants[:0:0]
	for i, v := range m.Variants {
		if _, err := copyBlob(ctx, src, v.Path, dst, newVariants[i].Path); err != nil {
			s.removeBlobDetachedFrom(ctx, dst, newVariants[i].Path)
			if errors.Is(err, fs.ErrNotExist) {
				// A copy that is already gone can be rebuilt; it must not
				// keep the file from moving.
				s.logger.Warn("a variant is missing and is dropped by the move",
					slog.String("path", v.Path), slog.String("size", v.Size))
				continue
			}
			cleanup()
			return err
		}
		copied = append(copied, newVariants[i].Path)
		kept = append(kept, newVariants[i])
	}
	newVariants = kept

	old := *m
	m.Private, m.StoragePath, m.Filename, m.Variants = private, newPath, newName, newVariants
	m.StorageProvider = storageProviderOf(dstLocal)
	m.PublicURL = nil
	if !private {
		u := dst.URL(newPath)
		m.PublicURL = &u
	}
	for i := range m.Variants {
		m.Variants[i].URL = ""
		if !private {
			m.Variants[i].URL = dst.URL(m.Variants[i].Path)
		}
	}
	if err := pr.SetLocation(ctx, m); err != nil {
		*m = old
		cleanup()
		return err
	}

	// The row names the new copies; the old ones are now unreferenced.
	for _, k := range allKeys([]*Media{&old}) {
		if err := src.Delete(context.WithoutCancel(ctx), k); err != nil && !errors.Is(err, fs.ErrNotExist) {
			// The row no longer names this copy, so a second move would not
			// find the file: keep the key to retry it.
			s.logger.Warn("failed to remove the old copy after a move; it is retried by the next move or a sweep",
				slog.String("path", k), slog.String("error", err.Error()))
			s.staleMu.Lock()
			s.leftover = append(s.leftover, staleBlob{key: k, private: old.Private})
			s.staleMu.Unlock()
		}
	}
	return nil
}

// retryLeftovers deletes the old copies earlier moves could not delete and
// returns how many are still there.
func (s *Service) retryLeftovers(ctx context.Context) int {
	s.staleMu.Lock()
	pending := s.leftover
	s.leftover = nil
	s.staleMu.Unlock()
	var still []staleBlob
	for _, b := range pending {
		st, _, err := s.storeFor(b.private)
		if err == nil {
			err = st.Delete(ctx, b.key)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			still = append(still, b)
		}
	}
	s.staleMu.Lock()
	s.leftover = append(s.leftover, still...)
	s.staleMu.Unlock()
	return len(still)
}

// moveLocked moves one file by id to the store its folder calls for now. The
// row and the folder flag are read under the id lock, so no rebuild, replace
// or metadata save works from a stale copy of the row, and a file whose folder
// changed since the caller listed it goes where its folder is today.
func (s *Service) moveLocked(ctx context.Context, id uuid.UUID) (*Media, error) {
	defer s.idLocks.lock(id)()
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	target, err := s.folderPrivate(ctx, m.Folder)
	if err != nil {
		return nil, err
	}
	return m, s.moveFile(ctx, m, target)
}

// moveTo moves one file between the public and the private store and notifies
// the change observer.
func (s *Service) moveTo(ctx context.Context, m *Media, private bool) error {
	if m.Private == private {
		return nil
	}
	if err := s.moveFile(ctx, m, private); err != nil {
		return err
	}
	s.notifyChanged(ctx)
	return nil
}

// SetFolderPrivate flags (or unflags) a folder and moves its files to match.
// The flag is set first, so new uploads already go to the right store. Files
// are moved one by one until budget is spent; the rest are counted in
// Remaining and a second call moves them. A file that fails to move keeps its
// old location and is counted in Failed, as is an old copy that could not be
// deleted (the next call retries it). The work runs on a context detached
// from ctx, so a client that goes away cannot leave the folder half moved
// without a record of it.
func (s *Service) SetFolderPrivate(ctx context.Context, folder string, private bool, by *uuid.UUID, budget time.Duration) (MoveResult, error) {
	var res MoveResult
	pr, ok := s.repo.(PrivateRepository)
	if !ok {
		return res, ErrPrivateUnavailable
	}
	folder, err := s.canonicalFolder(ctx, folder)
	if err != nil {
		return res, err
	}
	if folder == RootFolder {
		return res, ErrInvalidFolder
	}
	if private {
		if err := s.PrivateAvailable(); err != nil {
			return res, err
		}
	}
	work := context.WithoutCancel(ctx)
	if err := pr.SetFolderPrivate(work, folder, private, by); err != nil {
		return res, err
	}
	ids, err := pr.FolderIDs(work, folder, !private)
	if err != nil {
		return res, err
	}
	deadline := time.Now().Add(budget)
	for i, id := range ids {
		if !time.Now().Before(deadline) {
			res.Remaining = len(ids) - i
			break
		}
		// A later flip of the same folder supersedes this one: stop, it moves
		// the rest.
		if cur, err := pr.FolderPrivate(work, folder); err == nil && cur != private {
			break
		}
		if _, err := s.moveLocked(work, id); err != nil {
			s.logger.Warn("failed to move a media file", slog.String("id", id.String()), slog.String("error", err.Error()))
			res.Failed++
			continue
		}
		res.Moved++
	}
	// An old copy that could not be deleted stays readable where it was.
	res.Failed += s.retryLeftovers(work)
	if res.Moved > 0 {
		s.notifyChanged(work)
	}
	action := "media.folder.public"
	if private {
		action = "media.folder.private"
	}
	s.record(work, action, folder, map[string]any{"moved": res.Moved, "failed": res.Failed})
	return res, nil
}
