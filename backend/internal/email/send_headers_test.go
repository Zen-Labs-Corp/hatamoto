package email

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/email/smtptest"
)

func TestSendTrackedWithRejectsLineBreaksInHeaders(t *testing.T) {
	const bad = "x\r\nBcc: other@example.test"
	cases := []struct {
		name    string
		opts    SendOptions
		to      []string
		subject string
	}{
		{"subject", SendOptions{}, []string{"v@example.test"}, bad},
		{"reply-to", SendOptions{ReplyTo: bad}, []string{"v@example.test"}, "S"},
		{"from-name", SendOptions{FromName: bad}, []string{"v@example.test"}, "S"},
		{"from-address", SendOptions{FromAddress: "a@example.test\nX: y"}, []string{"v@example.test"}, "S"},
		{"recipient", SendOptions{}, []string{"v@example.test", "w@example.test\r\nBcc: o@example.test"}, "S"},
		{"lf-only subject", SendOptions{}, []string{"v@example.test"}, "a\nb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := smtptest.Start(t, smtptest.Options{})
			svc := newSink(t, sinkConfig(srv, SecurityNone))
			_, err := svc.SendTrackedWith(context.Background(), tc.opts, tc.to, tc.subject, "<p>h</p>", "t")
			if !errors.Is(err, ErrBadHeader) {
				t.Fatalf("err = %v, want ErrBadHeader", err)
			}
			if n := len(srv.Messages()); n != 0 {
				t.Fatalf("%d messages delivered", n)
			}
		})
	}
}

func TestSendTrackedWithDeliversCleanHeaders(t *testing.T) {
	srv := smtptest.Start(t, smtptest.Options{})
	svc := newSink(t, sinkConfig(srv, SecurityNone))
	opts := SendOptions{ReplyTo: "r@example.test", FromName: "Site", FromAddress: "a@example.test"}
	if _, err := svc.SendTrackedWith(context.Background(), opts, []string{"v@example.test"}, "S", "<p>h</p>", "t"); err != nil {
		t.Fatal(err)
	}
	if n := len(srv.Messages()); n != 1 {
		t.Fatalf("messages = %d, want 1", n)
	}
}
