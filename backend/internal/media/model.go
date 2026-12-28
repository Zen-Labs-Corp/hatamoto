// Package media provides media file management functionality.
package media

import (
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

// Media represents a media file stored in the system.
type Media struct {
	ID               uuid.UUID      `json:"id"`
	Filename         string         `json:"filename"`
	OriginalFilename string         `json:"original_filename"`
	MimeType         string         `json:"mime_type"`
	FileSize         int64          `json:"file_size"`
	StorageProvider  string         `json:"storage_provider"`
	StoragePath      string         `json:"storage_path"`
	PublicURL        *string        `json:"public_url,omitempty"`
	Width            *int           `json:"width,omitempty"`
	Height           *int           `json:"height,omitempty"`
	Variants         []ImageVariant `json:"variants,omitempty"`
	AltText          *string        `json:"alt_text,omitempty"`
	Caption          *string        `json:"caption,omitempty"`
	Credit           *string        `json:"credit,omitempty"`
	Folder           string         `json:"folder"`
	UploadedBy       *uuid.UUID     `json:"uploaded_by,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	// Private marks a file whose bytes live in private storage: it has no
	// public address and no /media/ URL.
	Private bool `json:"private"`
	// Cleaned lists what SanitizeSVG removed from an uploaded svg; it is set by
	// Upload and never stored.
	Cleaned []string `json:"-"`
}

// ImageVariant represents a resized version of an image.
type ImageVariant struct {
	Size   string `json:"size"`
	Path   string `json:"path"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Format is the MIME type of the copy; empty means the original's format.
	Format string `json:"format,omitempty"`
}

// MIME is the MIME type of the copy; orig is the original's.
func (v ImageVariant) MIME(orig string) string {
	if v.Format == "" {
		return orig
	}
	return v.Format
}

// VariantSizes defines the standard image variant sizes. xlarge and xxlarge
// exist for srcset on wide and high-density screens; older rows lack them.
var VariantSizes = map[string]struct {
	MaxWidth  int
	MaxHeight int
	Crop      bool
}{
	"thumbnail": {MaxWidth: 150, MaxHeight: 150, Crop: true},
	"medium":    {MaxWidth: 300, MaxHeight: 300, Crop: false},
	"large":     {MaxWidth: 1024, MaxHeight: 1024, Crop: false},
	"xlarge":    {MaxWidth: 1600, MaxHeight: 1600, Crop: false},
	"xxlarge":   {MaxWidth: 2400, MaxHeight: 2400, Crop: false},
}

// ListMediaFilter contains filter options for listing media.
type ListMediaFilter struct {
	Folder   string
	MimeType string
	Search   string
	// Audio limits the list to the library's audio files: the types the
	// upload sniffer gives an MP3, WAV, OGG or M4A.
	Audio bool
	// ExcludeMimes drops files of these exact types from the list.
	ExcludeMimes []string
	// IncludePrivate also lists files of private folders. The zero value
	// leaves them out, so a caller that does not opt in never sees them.
	IncludePrivate bool
}

// CreateMediaInput contains the input for creating media.
type CreateMediaInput struct {
	Filename         string
	OriginalFilename string
	MimeType         string
	FileSize         int64
	StoragePath      string
	Width            *int
	Height           *int
	Folder           string
}

// UpdateMediaInput contains the input for updating media metadata.
type UpdateMediaInput struct {
	AltText *string `json:"alt_text,omitempty"`
	Caption *string `json:"caption,omitempty"`
	Credit  *string `json:"credit,omitempty"`
	Folder  *string `json:"folder,omitempty"`
	// MakePublic confirms that a private file may move to a public folder
	// and so get a public address. Without it such a move is refused.
	MakePublic bool `json:"-"`
}

// PagedResult represents a paginated result set.
type PagedResult struct {
	Items []*Media `json:"items"`
	Total int      `json:"total"`
}

// MarshalVariants converts variants slice to JSON for database storage.
func (m *Media) MarshalVariants() ([]byte, error) {
	return jsonx.Marshal(m.Variants)
}

// UnmarshalVariants converts JSON from database to variants slice.
func (m *Media) UnmarshalVariants(data []byte) error {
	if len(data) == 0 {
		m.Variants = []ImageVariant{}
		return nil
	}
	return jsonx.Unmarshal(data, &m.Variants, jsonx.StoredLoose)
}

// NotEmbeddableImageMIMEs are stored image types most browsers cannot render
// and IsImage refuses: an image picker must not offer them.
var NotEmbeddableImageMIMEs = []string{"image/heic", "image/heif"}

// IsImage returns true if the media is an image based on mime type.
func (m *Media) IsImage() bool {
	switch m.MimeType {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/avif", "image/svg+xml":
		return true
	default:
		return false
	}
}

// SupportsVariants returns true if the image format supports creating variants.
func (m *Media) SupportsVariants() bool {
	switch m.MimeType {
	case "image/jpeg", "image/png", "image/webp", "image/avif":
		return true
	default:
		return false
	}
}
