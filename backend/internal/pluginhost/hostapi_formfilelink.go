package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/sdk"
)

// fnFormsFileLink mints a time-limited link to a file uploaded with a form
// submission. Order: strict arguments, the submission and its file, then the
// per-plugin limiter, so an invalid call spends no token.
func fnFormsFileLink(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	if a.grants == nil || !a.grants.Has(e.plugin, sdk.PermFormsRead) {
		he := herr(sdk.ErrCapabilityDenied, "forms.file_link needs %s", sdk.PermFormsRead)
		he.Capability = sdk.PermFormsRead
		return nil, he
	}
	args, err := decodeArgs[sdk.FormsFileLinkArgs](raw)
	if err != nil {
		return nil, err
	}
	if args.TTLSeconds < sdk.MinFormFileLinkTTL || args.TTLSeconds > sdk.MaxFormFileLinkTTL {
		return nil, invalid("forms.file_link: ttl_s must be %d to %d", sdk.MinFormFileLinkTTL, sdk.MaxFormFileLinkTTL)
	}
	if args.Field == "" || len(args.Field) > formlink.MaxFieldBytes || !utf8.ValidString(args.Field) {
		return nil, invalid("forms.file_link: field must be a field name of at most %d bytes", formlink.MaxFieldBytes)
	}
	sid, err := parseID(args.SubmissionID)
	if err != nil {
		return nil, err
	}
	if a.svc.Forms == nil || a.svc.FileLinks == nil {
		return nil, unavailable(sdk.FnFormsFileLink)
	}
	sub, err := a.svc.Forms.GetSubmission(ctx, sid)
	if errors.Is(err, form.ErrSubmissionNotFound) || errors.Is(err, form.ErrFormNotFound) {
		return nil, invalid("forms.file_link: no such submission")
	}
	if err != nil {
		return nil, err
	}
	if _, ok := form.StoredFileRef(sub.Data[args.Field]); !ok {
		return nil, invalid("forms.file_link: field %q holds no file", args.Field)
	}
	if !a.limits(e.plugin).links.Allow() {
		return nil, herr(sdk.ErrRateLimited, "forms.file_link: at most 60 links per minute")
	}
	exp := time.Now().Add(time.Duration(args.TTLSeconds) * time.Second).UTC().Truncate(time.Second)
	tok, err := a.svc.FileLinks.Sign(sid, args.Field, exp)
	if err != nil {
		return nil, invalid("forms.file_link: %v", err)
	}
	u := formlink.Prefix + tok
	if a.svc.Paths != nil {
		if base := a.svc.Paths.BaseURL(ctx); base != "" {
			u = strings.TrimRight(base, "/") + u
		}
	}
	if a.svc.FileLinkAudit != nil {
		a.svc.FileLinkAudit(ctx, e.plugin, sid, map[string]any{"field": args.Field, "form": sub.FormID.String(), "ttl_s": args.TTLSeconds})
	}
	return sdk.FormsFileLink{URL: u, ExpiresAt: exp.Format(time.RFC3339)}, nil
}

// mintWindow is a fixed-window counter: at most mintsPerMinute mints in each
// minute, so 61 calls inside one minute always end in rate_limited.
type mintWindow struct {
	mu    sync.Mutex
	now   func() time.Time
	start time.Time
	n     int
}

const mintsPerMinute = 60

func (w *mintWindow) Allow() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	t := now()
	if w.start.IsZero() || t.Sub(w.start) >= time.Minute {
		w.start, w.n = t, 0
	}
	if w.n >= mintsPerMinute {
		return false
	}
	w.n++
	return true
}
