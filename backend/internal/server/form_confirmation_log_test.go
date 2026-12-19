package server

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/email/smtptest"
	"hatamoto.dev/core/internal/form"
)

// A rejected confirmation must not put the visitor's address in the process log.
func TestSendFormConfirmationEmail_FailureLogsNoAddress(t *testing.T) {
	t.Setenv("EMAIL_DISABLED", "")
	srv := smtptest.Start(t, smtptest.Options{Mode: smtptest.Plain, RejectRcpt: true})
	svc, err := email.NewService(email.Config{
		SMTPHost: srv.Host(), SMTPPort: srv.Port(), FromAddress: "from@example.com",
		Security: email.SecurityNone, RootCAs: srv.RootCAs(),
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuf{}
	s := &Server{
		cfg:                    &config.Config{},
		logger:                 slog.New(slog.NewTextHandler(logs, nil)),
		formConfirmationSender: svc,
	}
	s.sendFormConfirmationEmail(testForm(true, nil), &form.FormSubmission{ID: uuid.New()},
		map[string]interface{}{"name": "Ada", "work_email": "visitor@example.org"})

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "failed to send form confirmation email") {
		if time.Now().After(deadline) {
			t.Fatalf("failure not logged: %s", logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(logs.String(), "visitor@example.org") {
		t.Errorf("process log holds the address: %s", logs.String())
	}
}

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
