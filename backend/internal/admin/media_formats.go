package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
)

// MediaFormatsService is the switches for WebP and AVIF copies and the job
// that rebuilds the copies of existing images.
type MediaFormatsService interface {
	Settings(ctx context.Context) (media.Settings, error)
	SaveSettings(ctx context.Context, set media.Settings) error
	Status(ctx context.Context) (media.State, error)
	// StartRebuild returns media.ErrRebuildRunning while a run is active.
	StartRebuild(ctx context.Context, actor string) error
}

// mediaFormatsView is the Image formats card.
type mediaFormatsView struct {
	WebP, AVIF  bool
	Running     bool
	Progress    *ui.Progress
	Line        string // last run, or what a run does
	Skipped     []media.Skipped
	SkippedMore int
}

// Admin text of the Image formats card on the media library.
var (
	msgMediaFormatsRebuilding  = i18n.AM("admin.media.formats_rebuilding", "Rebuilding copies")
	msgMediaFormatsProgress    = i18n.AM("admin.media.formats_progress", "{done} of {total} images")
	msgMediaFormatsKeepsGoing  = i18n.AM("admin.media.formats_keeps_going", "The rebuild keeps going if you leave this page, and continues after a restart.")
	msgMediaFormatsLast        = i18n.AP("admin.media.formats_last", "Last rebuild: {when}, {n} images.", "one", "Last rebuild: {when}, {n} image.")
	msgMediaFormatsLastSkipped = i18n.AP("admin.media.formats_last_skipped", "Last rebuild: {when}, {n} images, {skipped} skipped.", "one", "Last rebuild: {when}, {n} image, {skipped} skipped.")
	msgMediaFormatsUnavailable = i18n.AM("admin.media.formats_unavailable", "Image formats is not available on this server.")
	msgMediaFormatsLoadFail    = i18n.AM("admin.media.formats_load_fail", "The image format settings could not be loaded.")
	msgMediaFormatsSaveFail    = i18n.AM("admin.media.formats_save_fail", "The image format settings could not be saved.")
	msgMediaFormatsSaved       = i18n.AM("admin.media.formats_saved", "Image format settings saved. New uploads follow them; rebuild to apply them to existing images.")
	msgMediaRebuildStarted     = i18n.AM("admin.media.rebuild_started", "Rebuild started.")
	msgMediaRebuildRunning     = i18n.AM("admin.media.rebuild_running", "A rebuild is already running.")
	msgMediaRebuildFail        = i18n.AM("admin.media.rebuild_fail", "The rebuild did not start.")
)

func (a *Admin) mediaFormatsView(ctx context.Context, l i18n.Localizer) *mediaFormatsView {
	svc := a.deps.MediaFormats
	if svc == nil {
		return nil
	}
	set, err := svc.Settings(ctx)
	if err != nil {
		return nil
	}
	st, err := svc.Status(ctx)
	if err != nil {
		return nil
	}
	v := &mediaFormatsView{WebP: set.WebP, AVIF: set.AVIF, Running: st.Running}
	loc := a.siteLocation(ctx)
	switch {
	case st.Running:
		v.Progress = &ui.Progress{Label: l.T(msgMediaFormatsRebuilding), Value: l.T(msgMediaFormatsProgress, i18n.A("done", strconv.Itoa(st.Done)), i18n.A("total", strconv.Itoa(st.Total))), Pct: float64(st.Pct()), Kind: "info", Thin: true}
		v.Line = l.T(msgMediaFormatsKeepsGoing)
	case st.Last != nil:
		when := fmtDateTime(st.Last.FinishedAt.In(loc))
		if st.Last.Skipped > 0 {
			v.Line = l.Plural(msgMediaFormatsLastSkipped, st.Last.Images, i18n.A("n", thousands(st.Last.Images)), i18n.A("when", when), i18n.A("skipped", strconv.Itoa(st.Last.Skipped)))
		} else {
			v.Line = l.Plural(msgMediaFormatsLast, st.Last.Images, i18n.A("n", thousands(st.Last.Images)), i18n.A("when", when))
		}
	}
	if !st.Running || len(st.Skipped) > 0 {
		v.Skipped = st.Skipped
		v.SkippedMore = max(st.SkippedCount-len(st.Skipped), 0)
	}
	return v
}

func (a *Admin) handleMediaFormatsSave(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.MediaFormats
	if svc == nil {
		a.unavailableT(w, r, msgMediaFormatsUnavailable)
		return
	}
	_ = r.ParseForm()
	old, err := svc.Settings(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgMediaFormatsLoadFail, err)
		return
	}
	next := media.Settings{WebP: r.PostFormValue("webp") == "on", AVIF: r.PostFormValue("avif") == "on"}
	if err := svc.SaveSettings(r.Context(), next); err != nil {
		a.serverErrorT(w, r, msgMediaFormatsSaveFail, err)
		return
	}
	a.audit(r, "media.formats.settings", "media", map[string]any{
		"old": map[string]any{"webp": old.WebP, "avif": old.AVIF}, "new": map[string]any{"webp": next.WebP, "avif": next.AVIF},
	})
	a.SetFlash(w, r, "success", a.T(r, msgMediaFormatsSaved))
	http.Redirect(w, r, a.adminPath+"/media", http.StatusSeeOther)
}

func (a *Admin) handleMediaRebuild(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.MediaFormats
	if svc == nil {
		a.unavailableT(w, r, msgMediaFormatsUnavailable)
		return
	}
	actor := ""
	if u := userFrom(r.Context()); u != nil {
		actor = u.Email
	}
	switch err := svc.StartRebuild(r.Context(), actor); {
	case err == nil:
		a.SetFlash(w, r, "success", a.T(r, msgMediaRebuildStarted))
	case errors.Is(err, media.ErrRebuildRunning):
		a.SetFlash(w, r, "info", a.T(r, msgMediaRebuildRunning))
	default:
		a.logger().Error("image rebuild", "err", err)
		a.SetFlash(w, r, "error", a.T(r, msgMediaRebuildFail))
	}
	http.Redirect(w, r, a.adminPath+"/media", http.StatusSeeOther)
}
