package sdk

import (
	"fmt"
	"slices"
)

// PermFormsFilesLink (SDK 0.32.0) lets a plugin mint a time-limited link to a
// file uploaded with a form submission (forms.file_link). A warning
// permission; a manifest asking for it must also ask for forms.read and
// declare ^0.32.
const PermFormsFilesLink Permission = "forms.files.link"

// Host functions of the SDK 0.32 contract (forms).
const (
	// FnFormsFileLink is forms.file_link: FormsFileLinkArgs -> FormsFileLink.
	FnFormsFileLink = "forms.file_link"
)

// Limits of forms.file_link.
const (
	MinFormFileLinkTTL = 60     // seconds
	MaxFormFileLinkTTL = 604800 // 7 days
)

// FormsFileLinkArgs is the argument of forms.file_link.
type FormsFileLinkArgs struct {
	SubmissionID string `json:"submission_id"`
	Field        string `json:"field"`
	TTLSeconds   int    `json:"ttl_s"`
}

// FormsFileLink is the result of forms.file_link.
type FormsFileLink struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"` // RFC 3339 UTC
}

// validateFormFilesLink checks that forms.files.link comes with forms.read and
// that the manifest does not admit SDK 0.31.0, which has no such permission.
func (m Manifest) validateFormFilesLink() error {
	if !slices.Contains(m.Permissions, PermFormsFilesLink) {
		return nil
	}
	if !slices.Contains(m.Permissions, PermFormsRead) {
		return fmt.Errorf("sdk: plugin %q: permission %q needs %q as well", m.Name, PermFormsFilesLink, PermFormsRead)
	}
	if ok, _ := Satisfies("0.31.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: permission %q needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name, PermFormsFilesLink)
	}
	return nil
}
