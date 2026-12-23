package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
)

// mediaLimitsPath is not /settings/media: that prefix is a legacy redirect to /media.
const mediaLimitsPath = "/settings/media-limits"

// MediaLimits is the upload size limits page: the owner's saved values (nil =
// the default), the defaults they fall back to and the host maximums, in MB.
type MediaLimits struct {
	DocMB, AVMB               *int
	DocDefaultMB, AVDefaultMB int
	DocMaxMB, AVMaxMB         int
}

// MediaLimitsService reads and stores the owner's upload size limits. The
// server implements it on the site config and the media service.
type MediaLimitsService interface {
	MediaLimits(ctx context.Context) (MediaLimits, error)
	SetMediaLimits(ctx context.Context, docMB, avMB *int) error
}

// mediaLimitsData is the Settings > Media page: the saved (or, after a failed
// save, submitted) values.
type mediaLimitsData struct {
	Summary           []ui.FieldError
	DocValue, AVValue string
	DocError, AVError string
	DocDefault        string
	AVDefault         string
	DocMax, AVMax     string
}

func (a *Admin) mountMediaLimitsSettings(owner *httpx.Group) {
	owner.HandleFunc("GET "+mediaLimitsPath, a.handleMediaLimits)
	owner.HandleFunc("POST "+mediaLimitsPath, a.handleMediaLimitsSave)
}

func (a *Admin) handleMediaLimits(w http.ResponseWriter, r *http.Request) {
	if a.deps.MediaLimits == nil {
		a.unavailable(w, r, "Media")
		return
	}
	cur, err := a.deps.MediaLimits.MediaLimits(r.Context())
	if err != nil {
		a.logger().Error("media limits settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The upload size limits could not be loaded.")
		return
	}
	a.renderMediaLimits(w, r, http.StatusOK, cur, mbText(cur.DocMB), mbText(cur.AVMB), "", "")
}

func (a *Admin) handleMediaLimitsSave(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.MediaLimits
	if svc == nil {
		a.unavailable(w, r, "Media")
		return
	}
	ctx := r.Context()
	cur, err := svc.MediaLimits(ctx)
	if err != nil {
		a.logger().Error("media limits settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The upload size limits could not be loaded.")
		return
	}
	_ = r.ParseForm() // a malformed body leaves the form empty and fails validation
	docRaw := strings.TrimSpace(r.PostFormValue("documents_mb"))
	avRaw := strings.TrimSpace(r.PostFormValue("av_mb"))
	doc, docErr := parseMediaLimit(docRaw, cur.DocMaxMB, cur.DocDefaultMB)
	av, avErr := parseMediaLimit(avRaw, cur.AVMaxMB, cur.AVDefaultMB)
	docEffective := cur.DocDefaultMB
	if doc != nil {
		docEffective = *doc
	}
	if docErr == "" && avErr == "" && av != nil && *av < docEffective {
		avErr = "Audio and video cannot be lower than documents and images."
	}
	if docErr != "" || avErr != "" {
		a.renderMediaLimits(w, r, http.StatusUnprocessableEntity, cur, docRaw, avRaw, docErr, avErr)
		return
	}
	if !sameMB(doc, cur.DocMB) || !sameMB(av, cur.AVMB) {
		if err := svc.SetMediaLimits(ctx, doc, av); err != nil {
			a.logger().Error("media limits save", "err", err)
			a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The upload size limits could not be saved.")
			return
		}
		a.audit(r, "media.limits", "media", map[string]any{
			"old": map[string]any{"documents_mb": mbAudit(cur.DocMB), "av_mb": mbAudit(cur.AVMB)},
			"new": map[string]any{"documents_mb": mbAudit(doc), "av_mb": mbAudit(av)},
		})
	}
	a.SetFlash(w, r, "success", "Upload size limits saved.")
	http.Redirect(w, r, a.adminPath+mediaLimitsPath, http.StatusSeeOther)
}

// parseMediaLimit reads one field: empty is the default (nil), otherwise a
// whole number from 1 to max. The second result is the field error.
func parseMediaLimit(raw string, max, def int) (*int, string) {
	if raw == "" {
		return nil, ""
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > max {
		return nil, "Enter a whole number from 1 to " + strconv.Itoa(max) + ", or leave it empty for the default (" + strconv.Itoa(def) + " MB)."
	}
	return &n, ""
}

func sameMB(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func mbText(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

// mbAudit is the audit value of a limit: the number, or "default" when unset.
func mbAudit(p *int) any {
	if p == nil {
		return "default"
	}
	return *p
}

func (a *Admin) renderMediaLimits(w http.ResponseWriter, r *http.Request, status int, cur MediaLimits, doc, av, docErr, avErr string) {
	d := mediaLimitsData{
		DocValue: doc, AVValue: av, DocError: docErr, AVError: avErr,
		DocDefault: strconv.Itoa(cur.DocDefaultMB), AVDefault: strconv.Itoa(cur.AVDefaultMB),
		DocMax: strconv.Itoa(cur.DocMaxMB), AVMax: strconv.Itoa(cur.AVMaxMB),
	}
	if docErr != "" {
		d.Summary = append(d.Summary, ui.FieldError{ID: "documents_mb", Label: "Documents and images (MB)", Message: docErr})
	}
	if avErr != "" {
		d.Summary = append(d.Summary, ui.FieldError{ID: "av_mb", Label: "Audio and video (MB)", Message: avErr})
	}
	v := a.NewView(w, r, "Media")
	v.Section, v.Tab = "media", "media-limits"
	v.Width = "compact"
	v.Data = d
	a.Render(w, r, status, "settings/media-limits", v)
}
