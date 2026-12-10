package server

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
)

// formFileLinkPrefix is the reserved prefix of form file links.
const formFileLinkPrefix = formlink.Prefix

// handleFormFileLink serves one uploaded form file to the holder of a link a
// plugin minted. The token is the credential, so every answer is uncacheable
// and carries no referrer, and every refusal is the same plain 404: an
// expired, tampered or unknown token, a deleted submission and a missing file
// look alike. Nothing here logs or audits the token, the file name or the
// visitor.
func (s *Server) handleFormFileLink(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")

	var secret string
	if s.cfg != nil {
		secret = s.cfg.Secret
	}
	sid, field, ok := formlink.New(secret).Verify(r.PathValue("token"), time.Now())
	if !ok || s.formService == nil {
		http.NotFound(w, r)
		return
	}
	sub, err := s.formService.GetSubmission(r.Context(), sid)
	if errors.Is(err, form.ErrSubmissionNotFound) || errors.Is(err, form.ErrFormNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.Error("form file link: load submission", "err", err, "submission", sid)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	// The key is the one the answer is stored under: the link dies when the
	// field no longer holds a file.
	ref, found := form.StoredFileRef(sub.Data[field])
	store := s.formService.FileStore()
	if !found || store == nil {
		http.NotFound(w, r)
		return
	}
	file, err := store.Open(sub.FormID, ref.ID)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.Error("form file link: open file", "err", err, "submission", sid)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	defer file.Close()

	if countsAsDownload(r) {
		s.adminAudit(r.Context(), admin.AuditEvent{
			Actor: "form file link", ActorKind: audit.KindSystem,
			Action: formlink.ActionDownload, Target: sid.String(),
			Detail: map[string]any{"field": field, "form": sub.FormID.String()},
		})
	}
	ctype := ref.Type
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": ref.Name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	// An upload can take longer to send than the server's write timeout.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.logger.Warn("form file link: clear write deadline", "err", err)
	}
	http.ServeContent(w, r, ref.Name, sub.CreatedAt, file)
}

// countsAsDownload reports whether a request counts as one download: a GET
// (not a HEAD) with no Range, or a Range that starts at byte 0, so a resumed
// transfer is not counted again.
func countsAsDownload(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	rng := r.Header.Get("Range")
	return rng == "" || strings.HasPrefix(rng, "bytes=0-")
}
