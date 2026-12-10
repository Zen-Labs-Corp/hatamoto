package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/media"
)

// privateMediaRepo is an in-memory repository with one private folder.
type privateMediaRepo struct {
	media.Repository
	items map[uuid.UUID]*media.Media
}

func (r *privateMediaRepo) Create(_ context.Context, m *media.Media) error {
	c := *m
	r.items[m.ID] = &c
	return nil
}
func (r *privateMediaRepo) Folders(context.Context) ([]media.FolderCount, error) { return nil, nil }
func (r *privateMediaRepo) FolderPrivate(_ context.Context, folder string) (bool, error) {
	return strings.EqualFold(strings.TrimPrefix(folder, "/"), "secret"), nil
}
func (r *privateMediaRepo) SetFolderPrivate(context.Context, string, bool, *uuid.UUID) error {
	return nil
}
func (r *privateMediaRepo) FolderIDs(context.Context, string, bool) ([]uuid.UUID, error) {
	return nil, nil
}
func (r *privateMediaRepo) SetLocation(context.Context, *media.Media) error { return nil }
func (r *privateMediaRepo) ReferencedPrivateKeys(context.Context) (map[string]struct{}, error) {
	return nil, nil
}

// An upload into a private folder goes straight to private storage: no public
// address, no bytes in the public upload dir.
func TestMediaUploadIntoPrivateFolderStaysPrivate(t *testing.T) {
	base := t.TempDir()
	uploads, privRoot := filepath.Join(base, "uploads"), filepath.Join(base, "private", "media")
	repo := &privateMediaRepo{items: map[uuid.UUID]*media.Media{}}
	svc := media.NewService(repo, media.Config{UploadDir: uploads, BaseURL: "/media", MaxSizeMB: 5, PrivateDir: privRoot},
		slog.New(slog.NewTextHandler(io.Discard, nil)))

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"filename": "a.png", "data_base64": base64.StdEncoding.EncodeToString(buf.Bytes()), "folder": "Secret"}
	text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeWriteMedia}, Deps{Media: svc}, "media_upload", args)
	if isErr {
		t.Fatalf("media_upload: %s", text)
	}
	if len(repo.items) != 1 {
		t.Fatalf("%d rows", len(repo.items))
	}
	for _, m := range repo.items {
		if !m.Private || m.PublicURL != nil {
			t.Errorf("private = %v, public_url = %v", m.Private, m.PublicURL)
		}
		if strings.Contains(text, `"/media/`) {
			t.Errorf("the answer names a public address: %s", text)
		}
		if _, err := os.Stat(filepath.Join(privRoot, filepath.FromSlash(m.StoragePath))); err != nil {
			t.Errorf("bytes are not in the private root: %v", err)
		}
		if _, err := os.Stat(filepath.Join(uploads, filepath.FromSlash(m.StoragePath))); err == nil {
			t.Error("bytes were written to the public upload dir")
		}
	}

	// A public folder still gets its address.
	args["folder"] = "Open"
	if text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeWriteMedia}, Deps{Media: svc}, "media_upload", args); isErr {
		t.Fatalf("public upload: %s", text)
	}
	public := 0
	for _, m := range repo.items {
		if !m.Private && m.PublicURL != nil {
			public++
		}
	}
	if public != 1 {
		t.Errorf("%d public rows, want 1", public)
	}
}
