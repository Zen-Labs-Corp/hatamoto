package media

import (
	"errors"
)

// Errors of PrivateObject.
var (
	// ErrNotPrivate is returned for a public item: a signed link can never
	// serve a public file under the private headers, nor reach one by id.
	ErrNotPrivate = errors.New("media: not a private item")
	// ErrSizeNotAvailable is returned for a size the item cannot have: an
	// unknown size, or a size other than "original" for a file that is not an image.
	ErrSizeNotAvailable = errors.New("media: only the original exists for this file")
)

// PrivateObject returns the private store and the key of one size of a private
// item: "thumbnail", "medium", "large" or "original". A file that is not an
// image has only the original. An image without that copy (a gif, an svg, or
// one with no copies made) falls back to the original. Of the copies of a
// size, the one in the original's format is used. The caller opens the object
// from the returned store.
func (s *Service) PrivateObject(m *Media, size string) (store BlobStore, key string, err error) {
	if !m.Private {
		return nil, "", ErrNotPrivate
	}
	switch size {
	case "original", "thumbnail", "medium", "large":
	default:
		return nil, "", ErrSizeNotAvailable
	}
	if size != "original" && !m.IsImage() {
		return nil, "", ErrSizeNotAvailable
	}
	store, _, err = s.storeFor(true)
	if err != nil {
		return nil, "", err
	}
	key = m.StoragePath
	if size != "original" {
		for _, v := range m.Variants {
			if v.Size == size && v.Format == "" {
				key = v.Path
				break
			}
		}
	}
	return store, key, nil
}

// PrivateStore is the store of private files, or nil when private storage is
// unavailable.
func (s *Service) PrivateStore() BlobStore {
	st, _, err := s.storeFor(true)
	if err != nil {
		return nil
	}
	return st
}
