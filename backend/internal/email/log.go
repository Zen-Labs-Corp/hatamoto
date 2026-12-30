package email

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// Kind labels why a mail was sent. The string is stored in the email log.
type Kind string

// The kinds the log knows.
const (
	KindFormNotification    Kind = "form_notification"
	KindFormForward         Kind = "form_forward"
	KindFormConfirmation    Kind = "form_confirmation"
	KindPasswordReset       Kind = "password_reset"
	KindInvite              Kind = "invite"
	KindAdminAddressChanged Kind = "admin_address_changed"
	KindAdminAddressSetup   Kind = "admin_address_setup"
	KindTest                Kind = "test"
	KindRunDigest           Kind = "run_digest"
	KindAccessEnding        Kind = "access_ending"
	KindCommentConfirmation Kind = "comment_confirmation"
	KindCommentModeration   Kind = "comment_moderation"   // one held comment, to a moderator
	KindCommentDigest       Kind = "comment_digest"       // several held comments, to a moderator
	KindCommentReply        Kind = "comment_reply"        // a reply, to an opted-in commenter
	KindCommentReplyDigest  Kind = "comment_reply_digest" // several replies, to an opted-in commenter
	KindCommentSurge        Kind = "comment_surge"        // surge mode started, to the owners
	KindStaticExportFailed  Kind = "static_export_failed" // a static export failed, to the owners
	KindReviewDecision      Kind = "review_decision"      // a reviewer approved or sent back a change, to its requester
	KindPreviewPins         Kind = "preview_pins"         // visitors pinned comments on a preview site, to its creator
	KindPlugin              Kind = "plugin"
	KindModule              Kind = "module" // a mail a compiled-in module sent; Plugin holds the module name
	KindOther               Kind = "other"
)

// Log statuses.
const (
	StatusSent       = "sent"
	StatusFailed     = "failed"
	StatusSuppressed = "suppressed"
)

// LogEntry is one row of the email log.
type LogEntry struct {
	Recipients []string
	Subject    string
	Kind       Kind
	Plugin     string
	Status     string
	Error      string
	MessageID  string
	BodyText   string
	BodyHTML   string
	ResentFrom int64
}

// Recorder stores log entries. The email package stays free of a database;
// the server plugs in the store.
type Recorder interface {
	Record(ctx context.Context, e LogEntry) (int64, error)
}

// noBodyKinds never keep a body: a one-time link, the secret admin address,
// what a visitor typed (form mails), commenter text (an unsubscribe bearer
// link and commenter-written names), an engine error text, a reviewer's
// comment, or a module mail (it may carry links or tokens). A plugin mail
// keeps its body unless sent private, with the part of each link after the host hidden (redactLinks).
var noBodyKinds = []Kind{
	KindPasswordReset, KindInvite, KindAdminAddressChanged, KindAdminAddressSetup,
	KindFormNotification, KindFormForward, KindFormConfirmation,
	KindCommentConfirmation, KindCommentModeration, KindCommentDigest, KindCommentReply,
	KindCommentReplyDigest, KindCommentSurge, KindStaticExportFailed, KindReviewDecision, KindPreviewPins, KindModule,
}

// maskedKinds go to an address a visitor typed, which may not be theirs, or to
// the owner's own address (a form notification, a run digest), so only a masked
// form is kept. Moderator mails and form forwards go to addresses an admin
// chose and keep them.
var maskedKinds = []Kind{KindCommentConfirmation, KindCommentReply, KindCommentReplyDigest, KindFormConfirmation, KindFormNotification, KindRunDigest}

// StoresBody reports whether the log may keep the bodies of a mail of this
// kind. See noBodyKinds.
func (k Kind) StoresBody() bool { return !slices.Contains(noBodyKinds, k) }

// StoresRecipients reports whether the log may keep the recipient addresses of
// a mail of this kind. See maskedKinds.
func (k Kind) StoresRecipients() bool { return !slices.Contains(maskedKinds, k) }

func kindStrings(kinds []Kind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = string(k)
	}
	return out
}

// NoBodyKinds returns the kinds whose bodies the log never keeps, for the
// store's purge of rows written before a kind joined the list.
func NoBodyKinds() []string { return kindStrings(noBodyKinds) }

// MaskedRecipientKinds returns the kinds whose recipients the log keeps only
// masked.
func MaskedRecipientKinds() []string { return kindStrings(maskedKinds) }

// MaskAddress keeps the first letter of the local part and of the domain and
// the last domain label: "a***@e***.com". A domain alone can identify a person.
// A masked value maps to itself.
func MaskAddress(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at < 1 || at == len(addr)-1 {
		return "***"
	}
	domain := addr[at+1:]
	tld := ""
	if dot := strings.LastIndex(domain, "."); dot > 0 {
		tld = domain[dot:]
	}
	return addr[:1] + "***@" + domain[:1] + "***" + tld
}

const (
	// maxLoggedBody caps each stored body, the same cap as plugin mail.
	maxLoggedBody = 256 << 10
	// maxLoggedError caps the stored error text.
	maxLoggedError = 300
	// recordTimeout bounds one log write, detached from the send's context.
	recordTimeout = 3 * time.Second
)

// cleanError turns a send error into the text the log keeps: the first line,
// whitespace collapsed, the configured SMTP credentials replaced and capped.
func cleanError(err error, c Config, mask map[string]string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	// Mask addresses before the cap, so a cut cannot leave a fragment.
	for addr, masked := range mask {
		msg = strings.NewReplacer(addr, masked, strings.ToLower(addr), masked).Replace(msg)
	}
	for _, secret := range []string{c.SMTPPassword, c.SMTPUsername} {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	if i := strings.IndexAny(msg, "\r\n"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > maxLoggedError {
		msg = string(r[:maxLoggedError])
	}
	return msg
}

func capBody(s string) string {
	if len(s) <= maxLoggedBody {
		return s
	}
	return strings.ToValidUTF8(s[:maxLoggedBody], "")
}

// scrub returns the recipients and error text the log may keep for a mail of
// this kind: masked where the kind keeps no plaintext address.
func scrub(mask bool, to []string, sendErr error, c Config) ([]string, string) {
	if !mask {
		return to, cleanError(sendErr, c, nil)
	}
	masked := make([]string, len(to))
	addrMask := make(map[string]string, len(to))
	for i, addr := range to {
		masked[i] = MaskAddress(addr)
		addrMask[addr] = masked[i]
	}
	return masked, cleanError(sendErr, c, addrMask)
}

// record writes one log entry. It is the only writer: SendTrackedWith calls
// it on every exit. A failure is logged and swallowed so a log problem never
// turns a delivered mail into an error.
func (s *Service) record(ctx context.Context, c Config, opts SendOptions, to []string, subject, htmlBody, textBody, messageID, status string, sendErr error) {
	rp := s.recorder.Load()
	if rp == nil {
		return
	}
	kind := opts.Kind
	if kind == "" {
		kind = KindOther
	}
	recipients, errText := scrub(opts.masksRecipients(), to, sendErr, c)
	e := LogEntry{
		Recipients: recipients, Subject: cmp.Or(opts.LogSubject, subject), Kind: kind, Plugin: opts.Plugin, Status: status,
		Error: errText, MessageID: messageID, ResentFrom: opts.ResentFrom,
	}
	if kind.StoresBody() && !opts.Private {
		text, html := textBody, htmlBody
		if kind == KindPlugin {
			// A plugin mail may carry bearer links; the log keeps a copy with
			// them hidden. Redact before the cap so it never cuts a token.
			text, _ = redactLinks(text)
			html, _ = redactLinks(html)
		}
		e.BodyText, e.BodyHTML = capBody(text), capBody(html)
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if _, err := (*rp).Record(rctx, e); err != nil {
		s.logger.Error("email log write failed", slog.String("error", err.Error()))
	}
}
