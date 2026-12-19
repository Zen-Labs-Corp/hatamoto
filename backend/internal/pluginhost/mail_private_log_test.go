package pluginhost

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/email/smtptest"
	"hatamoto.dev/sdk"
	"io"
	"log/slog"
)

// A rejected private mail must not put the plain recipient in the host log.
func TestMailSendPrivateFailureLogsNoAddress(t *testing.T) {
	t.Setenv("EMAIL_DISABLED", "")
	srv := smtptest.Start(t, smtptest.Options{Mode: smtptest.Plain, RejectRcpt: true})
	mailer, err := email.NewService(email.Config{
		SMTPHost: srv.Host(), SMTPPort: srv.Port(), FromAddress: "from@example.com",
		Security: email.SecurityNone, RootCAs: srv.RootCAs(),
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r := newCapaRig(t)
	svc := r.rt.caps.api.svc
	svc.Mail = mailer
	r.rt.Configure(Config{Services: svc, Scheduler: r.sched})
	r.load(t, func(m *sdk.Manifest) { m.Permissions = append(m.Permissions, sdk.PermMailSend) })
	r.grant(t, sdk.PermMailSend)

	o := r.do(t, sdk.FnMailSend, map[string]any{"to": []string{"visitor@example.org"}, "subject": "s", "text": "hi", "private": true})
	if o.Code != sdk.ErrInternal {
		t.Fatalf("outcome = %+v", o)
	}
	if got := r.logs.String(); !strings.Contains(got, "host function failed") || strings.Contains(got, "visitor@example.org") {
		t.Errorf("host log = %s", got)
	}
}
