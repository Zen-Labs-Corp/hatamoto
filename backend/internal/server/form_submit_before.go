package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/sdk"
)

// maxSubmitRejectBytes bounds the reason a plugin gives for refusing a
// submission; the visitor sees it.
const maxSubmitRejectBytes = 200

// applyFormSubmitBefore runs the form.submit.before filter over a validated
// submission. It does nothing, and builds no payload, unless a plugin
// registered the filter. Only a deliberate sdk.Reject refuses the submission
// (HTTP 422 with its reason); any other filter error, including an unavailable plugin, leaves it alone, like
// every filter. The payload carries no address or user agent.
func (s *Server) applyFormSubmitBefore(ctx context.Context, formObj *form.Form, data map[string]interface{}, meta submitMeta) *submitError {
	if s.hooks == nil || s.hooks.FilterCount(sdk.FormSubmitBefore.Name) == 0 {
		return nil
	}
	_, err := s.hooks.ApplyRejects(ctx, sdk.FormSubmitBefore.Name, sdk.FormSubmitBeforeEvent{
		FormID:     formObj.ID.String(),
		FormSlug:   formObj.Slug,
		Fields:     data,
		SourcePath: meta.PageURL,
	})
	var rej *sdk.Reject
	if errors.As(err, &rej) {
		msg := cleanSubmitReject(rej.Reason)
		if msg == "" {
			msg = meta.Text.OrEnglish().T(idFormNotAccepted)
		}
		return &submitError{status: http.StatusUnprocessableEntity, msg: msg, code: "rejected"}
	}
	return nil
}

// cleanSubmitReject makes a plugin's reason fit to show: valid UTF-8, no
// control characters, trimmed, at most maxSubmitRejectBytes. It returns "" when
// nothing is left.
func cleanSubmitReject(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > maxSubmitRejectBytes {
		s = s[:maxSubmitRejectBytes]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
		s = strings.TrimSpace(s)
	}
	return s
}
