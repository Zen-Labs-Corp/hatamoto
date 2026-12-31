package admin

import (
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the hold reasons of a comment.
var (
	msgCommentsReasonLink         = i18n.AM("admin.comments.reason_link", "contains a link")
	msgCommentsReasonFirst        = i18n.AM("admin.comments.reason_first", "first comment")
	msgCommentsReasonSurge        = i18n.AM("admin.comments.reason_surge", "surge mode")
	msgCommentsReasonScore        = i18n.AM("admin.comments.reason_score", "high spam score")
	msgCommentsReasonBlocked      = i18n.AM("admin.comments.reason_blocked", "blocked commenter")
	msgCommentsReasonCheckFailed  = i18n.AM("admin.comments.reason_check_failed", "plugin check failed")
	msgCommentsReasonCheckTimeout = i18n.AM("admin.comments.reason_check_timeout", "plugin check timed out")
	msgCommentsHeldReasons        = i18n.AM("admin.comments.held_reasons", "Held: {reasons}")
	msgCommentsHeldScore          = i18n.AM("admin.comments.held_score", "Held · score {score}")
	msgCommentsHeldReasonsScore   = i18n.AM("admin.comments.held_reasons_score", "Held: {reasons} · score {score}")
)

// commentReasonLabels maps the reason strings the comment model stores to the
// catalog id of the words the moderation screen shows. Plugin checker reasons
// arrive as free text and are shown verbatim.
var commentReasonLabels = map[string]string{
	"contains a link":   msgCommentsReasonLink,
	"new commenter":     msgCommentsReasonFirst,
	"surge mode":        msgCommentsReasonSurge,
	"spam score":        msgCommentsReasonScore,
	"blocked commenter": msgCommentsReasonBlocked,
	"check failed":      msgCommentsReasonCheckFailed,
	"check timed out":   msgCommentsReasonCheckTimeout,
}

// heldReasonLabelsIn maps stored hold reasons to the words moderators see in
// l's language ("new commenter" -> "first comment"); unknown reasons pass through.
func heldReasonLabelsIn(l i18n.Localizer, reasons []string) []string {
	labels := make([]string, 0, len(reasons))
	for _, r := range reasons {
		if id, ok := commentReasonLabels[r]; ok {
			r = l.T(id)
		}
		labels = append(labels, r)
	}
	return labels
}

// HeldReasonLabels is heldReasonLabelsIn in English: the moderator email reads
// it (#762).
func HeldReasonLabels(reasons []string) []string {
	return heldReasonLabelsIn(adminEnglish(), reasons)
}

// heldWhy says why a comment is waiting: "Held: contains a link, first
// comment · score 4". It is empty for an approved comment.
func heldWhy(l i18n.Localizer, c CommentRow) string {
	if c.Status == "approved" {
		return ""
	}
	labels := heldReasonLabelsIn(l, c.Reasons)
	if len(labels) == 0 && c.Score <= 0 {
		return ""
	}
	reasons, score := strings.Join(labels, ", "), strconv.Itoa(c.Score)
	switch {
	case len(labels) > 0 && c.Score > 0:
		return l.T(msgCommentsHeldReasonsScore, i18n.A("reasons", reasons), i18n.A("score", score))
	case len(labels) > 0:
		return l.T(msgCommentsHeldReasons, i18n.A("reasons", reasons))
	}
	return l.T(msgCommentsHeldScore, i18n.A("score", score))
}
