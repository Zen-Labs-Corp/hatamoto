package email

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/textproto"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/email/smtptest"
)

func TestPrivateSendKeepsNoBodyAndMasksRecipients(t *testing.T) {
	svc, rec, _ := newLoggedSink(t, smtptest.Options{}, nil)
	_, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, Private: true},
		[]string{"a@example.com"}, "Hi", "<p>secret</p>", "secret")
	if err != nil {
		t.Fatal(err)
	}
	e := rec.entries[0]
	if e.BodyText != "" || e.BodyHTML != "" {
		t.Errorf("private mail kept a body: %+v", e)
	}
	if !slices.Equal(e.Recipients, []string{"a***@e***.com"}) {
		t.Errorf("recipients = %v", e.Recipients)
	}
}

func TestPrivateFailedSendMasksErrorAndProcessLog(t *testing.T) {
	svc, rec, _ := newLoggedSink(t, smtptest.Options{RejectRcpt: true}, nil)
	var logs bytes.Buffer
	svc.logger = slog.New(slog.NewTextHandler(&logs, nil))
	_, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, Private: true},
		[]string{"nobody@example.com"}, "Hi", "<p>x</p>", "x")
	if err == nil {
		t.Fatal("send must fail")
	}
	if e := rec.entries[0]; strings.Contains(e.Error, "nobody@example.com") || e.Status != StatusFailed {
		t.Errorf("row = %+v", e)
	}
	if strings.Contains(logs.String(), "nobody@example.com") {
		t.Errorf("process log holds the address: %s", logs.String())
	}
}

func TestLogSubjectReplacesOnlyTheLoggedSubject(t *testing.T) {
	svc, rec, srv := newLoggedSink(t, smtptest.Options{}, nil)
	_, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, LogSubject: "Hi {{name}}"},
		[]string{"a@example.com"}, "Hi Ann", "<p>x</p>", "x")
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.entries[0].Subject; got != "Hi {{name}}" {
		t.Errorf("logged subject = %q", got)
	}
	msgs := srv.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Data, "Subject: Hi Ann") {
		t.Errorf("sent message lacks the sent subject: %+v", msgs)
	}
}

func TestFormKindsStorage(t *testing.T) {
	for _, k := range []Kind{KindFormNotification, KindFormForward, KindFormConfirmation} {
		if k.StoresBody() {
			t.Errorf("%s must not store bodies", k)
		}
	}
	if KindFormConfirmation.StoresRecipients() || KindFormNotification.StoresRecipients() {
		t.Error("form_confirmation and form_notification must mask recipients")
	}
	if !KindFormForward.StoresRecipients() {
		t.Error("form_forward keeps the address an admin typed")
	}
}

func TestMaskAddressIsIdempotent(t *testing.T) {
	for _, in := range []string{"a@example.com", "bad", "x@y"} {
		once := MaskAddress(in)
		if twice := MaskAddress(once); twice != once {
			t.Errorf("MaskAddress(%q) twice = %q, once = %q", in, twice, once)
		}
	}
}

func TestSendPluginPrivateLeavesAMaskedRowWithoutBody(t *testing.T) {
	svc, rec, _ := newLoggedSink(t, smtptest.Options{}, nil)
	err := svc.SendPlugin(context.Background(), "acme", []string{"a@example.com"}, "Hi", "<p>secret</p>", "secret", PluginSendOptions{Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 {
		t.Fatalf("rows = %d, want 1", len(rec.entries))
	}
	e := rec.entries[0]
	if e.Kind != KindPlugin || e.Plugin != "acme" || e.Subject != "Hi" || e.Status != StatusSent {
		t.Errorf("row = %+v", e)
	}
	if e.BodyText != "" || e.BodyHTML != "" || !slices.Equal(e.Recipients, []string{"a***@e***.com"}) {
		t.Errorf("private plugin mail leaked: %+v", e)
	}
}

func TestMaskedSendErrorHoldsNoAddressAndKeepsCause(t *testing.T) {
	svc, _, _ := newLoggedSink(t, smtptest.Options{RejectRcpt: true}, nil)
	for name, run := range map[string]func() error{
		"private": func() error {
			_, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, Private: true},
				[]string{"visitor@example.org"}, "Hi", "<p>x</p>", "x")
			return err
		},
		"form confirmation": func() error {
			return svc.SendFormConfirmation(context.Background(), "visitor@example.org",
				FormConfirmationData{FormName: "F", Message: "M", SiteName: "S"})
		},
	} {
		err := run()
		if err == nil {
			t.Fatalf("%s: send must fail", name)
		}
		if strings.Contains(err.Error(), "visitor@example.org") {
			t.Errorf("%s: error holds the address: %v", name, err)
		}
		var te *textproto.Error
		if !errors.As(err, &te) {
			t.Errorf("%s: cause lost: %v", name, err)
		}
	}
	if _, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, Private: true, ListUnsubscribe: "bad"},
		[]string{"a@example.com"}, "Hi", "x", "x"); !errors.Is(err, ErrBadHeader) {
		t.Errorf("err = %v", err)
	}
}

func TestProcessLogUsesLogSubject(t *testing.T) {
	svc, _, _ := newLoggedSink(t, smtptest.Options{}, nil)
	var logs bytes.Buffer
	svc.logger = slog.New(slog.NewTextHandler(&logs, nil))
	_, err := svc.SendTrackedWith(context.Background(), SendOptions{Kind: KindOther, LogSubject: "Hi {{name}}"},
		[]string{"a@example.com"}, "Hi Ann", "<p>x</p>", "x")
	if err != nil {
		t.Fatal(err)
	}
	if out := logs.String(); strings.Contains(out, "Ann") || !strings.Contains(out, "{{name}}") {
		t.Errorf("process log = %s", out)
	}
}
