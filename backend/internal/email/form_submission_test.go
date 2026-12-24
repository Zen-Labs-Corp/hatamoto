package email

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/email/smtptest"
)

func TestFormSubmissionAdminLinkOnlyWhenSet(t *testing.T) {
	svc := newTestService(t)
	render := func(d FormSubmissionData) (html, text string) {
		var b bytes.Buffer
		if err := svc.templates.ExecuteTemplate(&b, "form_submission.html", d); err != nil {
			t.Fatal(err)
		}
		return b.String(), svc.createPlainTextSubmission(d)
	}
	base := FormSubmissionData{FormName: "Contact", SubmissionID: "s1", SiteName: "Site"}

	html, text := render(base)
	for name, out := range map[string]string{"html": html, "text": text} {
		if strings.Contains(out, "View in Admin") || strings.Contains(out, "/forms/submissions") {
			t.Errorf("%s has an admin link without AdminURL", name)
		}
	}

	base.AdminURL = "/hq-x7k/forms/submissions/s1"
	html, text = render(base)
	for name, out := range map[string]string{"html": html, "text": text} {
		if !strings.Contains(out, "/hq-x7k/forms/submissions/s1") {
			t.Errorf("%s lacks the admin link when AdminURL is set", name)
		}
	}
}

func TestSendFormSubmissionSubjectAndReplyTo(t *testing.T) {
	svc, _, srv := newLoggedSink(t, smtptest.Options{}, nil)
	ctx := context.Background()
	fd := FormSubmissionData{FormName: "Contact", SubmissionID: "12345678-aaaa"}

	if err := svc.SendFormSubmission(ctx, []string{"a@x.test", "b@x.test"}, fd,
		FormNotifyOptions{Subject: "New enquiry from Ada", ReplyTo: "ada@visitor.test"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendFormSubmission(ctx, []string{"a@x.test"}, fd, FormNotifyOptions{}); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	custom, plain := msgs[0].Data, msgs[1].Data
	if !strings.Contains(custom, "Subject: New enquiry from Ada\r\n") || !strings.Contains(custom, "Reply-To: ada@visitor.test\r\n") {
		t.Errorf("custom headers missing:\n%s", custom)
	}
	if len(msgs[0].To) != 2 {
		t.Errorf("recipients = %v, want 2", msgs[0].To)
	}
	if !strings.Contains(plain, "Subject: New Form Submission: Contact\r\n") || strings.Contains(plain, "Reply-To:") {
		t.Errorf("defaults changed:\n%s", plain)
	}
}

// The submission time in a notification is the site's local time, in the
// HTML and text parts, for a new submission and for a forwarded one.
func TestFormSubmissionTimeInSiteZone(t *testing.T) {
	sydney, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Skip("no time zone data:", err)
	}
	svc, _, srv := newLoggedSink(t, smtptest.Options{}, nil)
	svc.SetSiteLocationSource(func(context.Context) *time.Location { return sydney })
	ctx := context.Background()
	fd := FormSubmissionData{FormName: "Contact", SubmissionID: "12345678-aaaa",
		SubmittedAt: time.Date(2026, 12, 18, 1, 10, 0, 0, time.UTC)}

	if err := svc.SendFormSubmission(ctx, []string{"a@x.test"}, fd, FormNotifyOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendFormSubmissionForward(ctx, []string{"b@x.test"}, fd, "owner@x.test"); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	const want = "December 18, 2026 at 12:10 PM AEDT"
	for i, m := range msgs {
		if n := strings.Count(m.Data, want); n != 2 {
			t.Errorf("message %d shows %q %d times, want 2 (HTML and text):\n%s", i, want, n, m.Data)
		}
		if strings.Contains(m.Data, "UTC") {
			t.Errorf("message %d still shows UTC:\n%s", i, m.Data)
		}
	}
}

// Without a time zone lookup the time stays as it was given.
func TestFormSubmissionTimeWithoutSiteZone(t *testing.T) {
	svc, _, srv := newLoggedSink(t, smtptest.Options{}, nil)
	fd := FormSubmissionData{FormName: "Contact", SubmissionID: "12345678-aaaa",
		SubmittedAt: time.Date(2026, 12, 18, 1, 10, 0, 0, time.UTC)}
	if err := svc.SendFormSubmission(context.Background(), []string{"a@x.test"}, fd, FormNotifyOptions{}); err != nil {
		t.Fatal(err)
	}
	if msgs := srv.Messages(); len(msgs) != 1 || !strings.Contains(msgs[0].Data, "December 18, 2026 at 1:10 AM UTC") {
		t.Fatalf("messages = %+v, want one in UTC", msgs)
	}
}
