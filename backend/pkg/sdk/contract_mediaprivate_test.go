package sdk

import (
	"slices"
	"testing"
)

// TestContractMediaPrivateNames pins the names, limits and JSON keys of the
// media.sign and media.bundle contract.
func TestContractMediaPrivateNames(t *testing.T) {
	if PermMediaPrivate != "media.private" || FnMediaSign != "media.sign" || FnMediaBundle != "media.bundle" {
		t.Errorf("names = %q, %q, %q", PermMediaPrivate, FnMediaSign, FnMediaBundle)
	}
	if MaxMediaSignIDs != 500 || MaxMediaBundleIDs != 10000 || MinMediaLinkTTL != 60 || MaxMediaLinkTTL != 86400 ||
		MaxMediaLinkFilename != 200 || MaxMediaBundlePartBytes != 4<<30 || MediaBundleStreams != 2 {
		t.Error("a limit changed")
	}
	if MediaSizeThumbnail != "thumbnail" || MediaSizeMedium != "medium" || MediaSizeLarge != "large" || MediaSizeOriginal != "original" {
		t.Error("a size name changed")
	}
	if !ValidPermission(PermMediaPrivate) {
		t.Error("media.private is not a valid permission")
	}
	for _, c := range []struct {
		name string
		got  []string
		want []string
	}{
		{"sign args", jsonKeys(t, MediaSignArgs{Download: true, Filename: "a"}), []string{"download", "filename", "ids", "size", "ttl_s"}},
		{"link", jsonKeys(t, MediaLink{}), []string{"expires_at", "id", "url"}},
		{"bundle args", jsonKeys(t, MediaBundleArgs{}), []string{"ids", "name", "size", "ttl_s"}},
		{"bundle", jsonKeys(t, MediaBundle{}), []string{"parts"}},
		{"part", jsonKeys(t, MediaBundlePart{}), []string{"bytes", "url"}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s keys = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// TestContractMediaAttachPrivate pins the private member of changeset.media.attach (SDK 0.38).
func TestContractMediaAttachPrivate(t *testing.T) {
	got := jsonKeys(t, MediaAttach{Private: true})
	if !slices.Contains(got, "private") {
		t.Errorf("attach keys = %v, want private", got)
	}
	if slices.Contains(jsonKeys(t, MediaAttach{}), "private") {
		t.Error("private must be omitted when false")
	}
}
