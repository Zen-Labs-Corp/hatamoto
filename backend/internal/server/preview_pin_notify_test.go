package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/previewpin"
)

type fakePinClaims struct {
	due     []previewpin.Due
	claimed int
	pending []uuid.UUID
	since   []*time.Time
}

func (f *fakePinClaims) ClaimDigest(context.Context) ([]previewpin.Due, error) {
	f.claimed++
	return f.due, nil
}

func (f *fakePinClaims) MarkPending(_ context.Context, id uuid.UUID, since *time.Time) error {
	f.pending, f.since = append(f.pending, id), append(f.since, since)
	return nil
}

type fakePinMailer struct {
	configured bool
	err        error
	to         []string
	sent       []email.PreviewPinsData
}

func (f *fakePinMailer) IsConfigured() bool { return f.configured }

func (f *fakePinMailer) SendPreviewPins(_ context.Context, to string, d email.PreviewPinsData) error {
	if f.err != nil {
		return f.err
	}
	f.to, f.sent = append(f.to, to), append(f.sent, d)
	return nil
}

func newPinNotifier(store *fakePinClaims, mail *fakePinMailer, creator uuid.UUID) *previewPinNotifier {
	return &previewPinNotifier{
		store: store, mail: mail,
		creator: func(_ context.Context, id uuid.UUID) (string, bool) {
			if id != creator {
				return "", false
			}
			return "creator@example.test", true
		},
		lookup: func(context.Context, uuid.UUID) (string, *uuid.UUID, bool) { return "Spring", &creator, true },
		site:   func(context.Context) (string, string, string) { return "Acme", "https://example.test", "/admin" },
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestPreviewPinNotifyDigest(t *testing.T) {
	creator, a, b := uuid.New(), uuid.New(), uuid.New()
	other := uuid.New()
	store := &fakePinClaims{due: []previewpin.Due{
		{SiteID: a, Name: "A", CreatedBy: &creator, NewPins: 3, FirstPage: "/x"},
		{SiteID: b, Name: "B", CreatedBy: &creator, NewPins: 0},
		{SiteID: uuid.New(), Name: "C", CreatedBy: &other, NewPins: 1},
		{SiteID: uuid.New(), Name: "D", NewPins: 1},
	}}
	mail := &fakePinMailer{}
	n := newPinNotifier(store, mail, creator)

	if err := n.run(context.Background()); err != nil || store.claimed != 0 {
		t.Fatalf("unconfigured mail claimed %d (err %v)", store.claimed, err)
	}
	mail.configured = true
	if err := n.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 1 {
		t.Fatalf("sent %d mails, want 1 (no pins, unknown creator and no creator send none)", len(mail.sent))
	}
	got := mail.sent[0]
	if got.Count != 3 || got.Page != "/x" || got.PreviewName != "A" || got.URL != "https://example.test/admin/preview-sites/"+a.String()+"/comments" {
		t.Errorf("digest = %+v", got)
	}
}

func TestPreviewPinNotifyFirstPinThenDigest(t *testing.T) {
	creator, site := uuid.New(), uuid.New()
	store := &fakePinClaims{}
	mail := &fakePinMailer{configured: true}
	n := newPinNotifier(store, mail, creator)

	// First pin of the hour: the store says sendNow, one mail goes out. The second pin
	// (sendNow false) never reaches the notifier.
	n.sendNow(context.Background(), &previewpin.Pin{SiteID: site, PagePath: "/a", Body: "first"}, &previewpin.Mail{Count: 1})
	if len(mail.sent) != 1 || mail.sent[0].Count != 1 || mail.sent[0].Excerpt != "first" || mail.sent[0].PreviewName != "Spring" {
		t.Fatalf("immediate mail = %+v", mail.sent)
	}
	store.due = []previewpin.Due{{SiteID: site, Name: "Spring", CreatedBy: &creator, NewPins: 1, FirstPage: "/b"}}
	if err := n.run(context.Background()); err != nil || len(mail.sent) != 2 || mail.sent[1].Count != 1 {
		t.Fatalf("digest = %+v (err %v)", mail.sent, err)
	}
}

func TestPreviewPinNotifySendFailureRequeues(t *testing.T) {
	creator, site := uuid.New(), uuid.New()
	store := &fakePinClaims{}
	mail := &fakePinMailer{configured: true, err: errors.New("smtp down")}
	since := time.Now().Add(-2 * time.Hour)
	newPinNotifier(store, mail, creator).sendNow(context.Background(), &previewpin.Pin{SiteID: site}, &previewpin.Mail{Count: 1, Since: &since})
	if len(store.pending) != 1 || store.pending[0] != site || store.since[0] != &since {
		t.Errorf("pending = %v since = %v", store.pending, store.since)
	}
}

func TestPreviewPinNotifyNowCountsHeldPins(t *testing.T) {
	creator, site := uuid.New(), uuid.New()
	mail := &fakePinMailer{configured: true}
	newPinNotifier(&fakePinClaims{}, mail, creator).sendNow(context.Background(),
		&previewpin.Pin{SiteID: site, PagePath: "/c", Body: "third"}, &previewpin.Mail{Count: 2, FirstPage: "/b"})
	if len(mail.sent) != 1 || mail.sent[0].Count != 2 || mail.sent[0].Page != "/b" || mail.sent[0].Excerpt != "" {
		t.Errorf("mail = %+v", mail.sent)
	}
}
