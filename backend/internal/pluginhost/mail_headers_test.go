package pluginhost

import (
	"fmt"
	"testing"

	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/sdk"
)

func TestMailSendListHeaders(t *testing.T) {
	r := newCapaRig(t)
	mailer := &fakeMailer{}
	svc := r.rt.caps.api.svc
	svc.Mail = mailer
	r.rt.Configure(Config{Services: svc, Scheduler: r.sched})
	r.load(t, func(m *sdk.Manifest) { m.Permissions = append(m.Permissions, sdk.PermMailSend) })
	r.grant(t, sdk.PermMailSend)

	send := func(headers map[string]string) outcome {
		args := map[string]any{"to": []string{"a@example.test"}, "subject": "s", "text": "hi"}
		if headers != nil {
			args["headers"] = headers
		}
		return r.do(t, sdk.FnMailSend, args)
	}

	const unsub = "<https://example.test/u?t=1>, <mailto:u@example.test?subject=stop>"
	if o := send(map[string]string{"List-Unsubscribe": unsub, "list-unsubscribe-post": "List-Unsubscribe=One-Click"}); o.Code != "" {
		t.Fatalf("both list headers: %+v", o)
	}
	want := email.ListHeaders{Unsubscribe: unsub, UnsubscribePost: email.ListUnsubscribeOneClick}
	if len(mailer.lists) != 1 || mailer.lists[0] != want {
		t.Fatalf("lists = %+v, want [%+v]", mailer.lists, want)
	}
	if o := send(nil); o.Code != "" {
		t.Fatalf("no headers: %+v", o)
	}
	if len(mailer.lists) != 2 || !mailer.lists[1].IsZero() {
		t.Fatalf("a mail without headers carried list headers: %+v", mailer.lists)
	}

	sentBefore := len(mailer.sent)
	for name, h := range map[string]map[string]string{
		"Bcc":                  {"Bcc": "x@example.test"},
		"Reply-To":             {"Reply-To": "x@example.test"},
		"custom header":        {"X-Custom": "1"},
		"http uri":             {"List-Unsubscribe": "<http://example.test/u>"},
		"CRLF value":           {"List-Unsubscribe": "<https://example.test/u>\r\nBcc: x@example.test"},
		"post value":           {"List-Unsubscribe": "<https://example.test/u>", "List-Unsubscribe-Post": "1"},
		"post without unsub":   {"List-Unsubscribe-Post": "List-Unsubscribe=One-Click"},
		"post with mailto":     {"List-Unsubscribe": "<mailto:u@example.test>", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"},
		"duplicate name":       {"List-Unsubscribe": "<https://example.test/u>", "list-unsubscribe": "<https://example.test/v>"},
		"empty value":          {"List-Unsubscribe": ""},
		"missing brackets":     {"List-Unsubscribe": "https://example.test/u"},
		"mixed allowed+denied": {"List-Unsubscribe": "<https://example.test/u>", "Bcc": "x@example.test"},
	} {
		if o := send(h); o.Code != sdk.ErrInvalidArgument {
			t.Errorf("%s: %+v", name, o)
		}
	}
	if len(mailer.sent) != sentBefore {
		t.Fatalf("a refused mail was sent: %v", mailer.sent[sentBefore:])
	}

	// Refused calls took no quota: 10 recipients still fit, but 2 recipients
	// already went out above, so the burst has 8 left.
	eight := make([]string, 8)
	for i := range eight {
		eight[i] = fmt.Sprintf("u%d@example.test", i)
	}
	if o := r.do(t, sdk.FnMailSend, map[string]any{"to": eight, "subject": "s", "text": "hi"}); o.Code != "" {
		t.Fatalf("burst left after refused calls: %+v", o)
	}
}
