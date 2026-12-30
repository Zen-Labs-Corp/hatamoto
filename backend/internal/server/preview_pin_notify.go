package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/previewpin"
)

// previewPinDigestJob is the WORKER_DISABLE_JOBS name of the hourly mail about pins that
// arrived while the hourly limit held the immediate mail back.
const previewPinDigestJob = "preview_pin_digest"

// previewPinMailTimeout bounds one immediate mail, which is sent off the request.
const previewPinMailTimeout = 30 * time.Second

// previewPinMailer is the part of *email.Service the notifier uses.
type previewPinMailer interface {
	IsConfigured() bool
	SendPreviewPins(ctx context.Context, to string, d email.PreviewPinsData) error
}

// previewPinClaims is the part of *previewpin.Store the notifier uses. The store decides
// when a mail is due; the notifier never stamps.
type previewPinClaims interface {
	ClaimDigest(ctx context.Context) ([]previewpin.Due, error)
	MarkPending(ctx context.Context, siteID uuid.UUID, since *time.Time) error
}

// previewPinNotifier mails the creator of a preview site about new pins.
type previewPinNotifier struct {
	store   previewPinClaims
	mail    previewPinMailer
	creator func(ctx context.Context, id uuid.UUID) (string, bool) // the creator's address
	lookup  func(ctx context.Context, siteID uuid.UUID) (name string, createdBy *uuid.UUID, ok bool)
	site    func(ctx context.Context) (name, base, adminPath string)
	log     *slog.Logger
}

func (n *previewPinNotifier) url(ctx context.Context, siteID uuid.UUID) (siteName, link string) {
	name, base, adminPath := n.site(ctx)
	return name, base + adminPath + "/preview-sites/" + siteID.String() + "/comments"
}

// run is the hourly job: one digest mail per claimed site. A failed send is logged and not
// re-queued; the next pin queues the site again.
func (n *previewPinNotifier) run(ctx context.Context) error {
	if !n.mail.IsConfigured() {
		return nil
	}
	due, err := n.store.ClaimDigest(ctx)
	if err != nil {
		return err
	}
	for _, d := range due {
		if d.NewPins == 0 || d.CreatedBy == nil {
			continue
		}
		to, ok := n.creator(ctx, *d.CreatedBy)
		if !ok {
			continue
		}
		siteName, link := n.url(ctx, d.SiteID)
		err := n.mail.SendPreviewPins(ctx, to, email.PreviewPinsData{
			SiteName: siteName, PreviewName: d.Name, Count: d.NewPins, Page: d.FirstPage, URL: link,
		})
		if err != nil {
			n.log.WarnContext(ctx, "preview pins: digest mail failed", "site", d.SiteID, "error", err)
		}
	}
	return nil
}

// sendNow mails the creator about the pins the store released for an immediate mail: the
// new pin and any pin an unsent digest was holding. When the send fails the site goes back
// to the digest, which counts them again.
func (n *previewPinNotifier) sendNow(ctx context.Context, pin *previewpin.Pin, m *previewpin.Mail) {
	name, createdBy, ok := n.lookup(ctx, pin.SiteID)
	if !ok || createdBy == nil {
		return
	}
	to, ok := n.creator(ctx, *createdBy)
	if !ok {
		return
	}
	siteName, link := n.url(ctx, pin.SiteID)
	data := email.PreviewPinsData{SiteName: siteName, PreviewName: name, Count: m.Count, Page: m.FirstPage, URL: link}
	if m.Count <= 1 {
		data.Count, data.Page, data.Excerpt = 1, pin.PagePath, pin.Body
	}
	err := n.mail.SendPreviewPins(ctx, to, data)
	if err == nil {
		return
	}
	n.log.WarnContext(ctx, "preview pins: mail failed", "site", pin.SiteID, "error", err)
	if err := n.store.MarkPending(ctx, pin.SiteID, m.Since); err != nil {
		n.log.WarnContext(ctx, "preview pins: mark pending", "site", pin.SiteID, "error", err)
	}
}

// previewPinMailReady reports whether the creator mail can be sent.
func (s *Server) previewPinMailReady() bool {
	return s.previewPinNotifier != nil && s.previewPinNotifier.mail.IsConfigured()
}

// previewPinNotifyNow mails the creator of the pin's site, off the request.
func (s *Server) previewPinNotifyNow(pin *previewpin.Pin, m *previewpin.Mail) {
	n := s.previewPinNotifier
	if n == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), previewPinMailTimeout)
		defer cancel()
		n.sendNow(ctx, pin, m)
	}()
}

// setupPreviewPinDigest builds the creator notifier and schedules the hourly digest. The
// notifier exists without the job, so a site that disables the job still gets the
// immediate mail. It reports whether the job was scheduled.
func (s *Server) setupPreviewPinDigest() bool {
	if s.previewPinStore == nil || s.previewSites == nil || s.emailService == nil || s.userRepo == nil {
		return false
	}
	s.previewPinNotifier = &previewPinNotifier{
		store: s.previewPinStore, mail: s.emailService, site: s.digestSite, log: s.logger,
		creator: func(ctx context.Context, id uuid.UUID) (string, bool) {
			u, err := s.userRepo.GetByID(database.WithSuperadmin(ctx), id)
			if err != nil || u == nil || u.Email == "" {
				return "", false
			}
			return u.Email, true
		},
		lookup: func(ctx context.Context, id uuid.UUID) (string, *uuid.UUID, bool) {
			site, _, err := s.previewSites.Get(ctx, id)
			if err != nil || site == nil {
				return "", nil, false
			}
			return site.Name, site.CreatedBy, true
		},
	}
	if s.scheduler == nil || !workerJobEnabled(previewPinDigestJob) {
		return false
	}
	err := s.scheduler.ScheduleJitter(previewPinDigestJob, time.Hour, 5*time.Minute, 3*time.Minute, s.previewPinNotifier.run)
	if err != nil {
		s.logger.Error("preview pins: digest job not scheduled", "error", err)
	}
	return err == nil
}
