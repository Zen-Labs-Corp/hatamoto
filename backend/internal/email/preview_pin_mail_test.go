package email

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/email/smtptest"
)

func pinData(count int) PreviewPinsData {
	return PreviewPinsData{SiteName: "Site S", PreviewName: "Spring\r\nBcc: x@example.test", Count: count, Page: "/services",
		Excerpt: "Move <script>alert(1)</script>\r\nthis button", URL: "https://example.test/admin/preview-sites/7/comments"}
}

func TestSendPreviewPins(t *testing.T) {
	for _, c := range []struct {
		count   int
		subject string
	}{
		{1, "New comment on Spring  Bcc: x@example.test"},
		{3, "3 new comments on Spring  Bcc: x@example.test"},
	} {
		svc, rec, srv := newLoggedSink(t, smtptest.Options{}, nil)
		if err := svc.SendPreviewPins(context.Background(), "creator@example.test", pinData(c.count)); err != nil {
			t.Fatal(err)
		}
		head, body := oneMessage(t, srv)
		if !strings.Contains(head, "Subject: "+c.subject+"\r\n") || strings.Contains(head, "\r\nBcc:") {
			t.Errorf("count %d: subject/header:\n%s", c.count, head)
		}
		for _, want := range []string{"https://example.test/admin/preview-sites/7/comments", "/services", "this button"} {
			if !strings.Contains(body, want) {
				t.Errorf("body lacks %q:\n%s", want, body)
			}
		}
		text, html, _ := strings.Cut(body, "text/html")
		if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
			t.Errorf("the comment is not escaped in the HTML part:\n%s", html)
		}
		if strings.Contains(text, "\r\nBcc:") {
			t.Errorf("control characters survive in the text part:\n%s", text)
		}
		if len(rec.entries) != 1 {
			t.Fatalf("log = %+v", rec.entries)
		}
		if e := rec.entries[0]; e.Kind != KindPreviewPins || e.BodyText != "" || e.BodyHTML != "" {
			t.Errorf("entry = %+v", e)
		}
	}
}

func TestSendPreviewPinsCapsTheExcerpt(t *testing.T) {
	svc, _, srv := newLoggedSink(t, smtptest.Options{}, nil)
	d := pinData(1)
	d.Excerpt = strings.Repeat("é", 500)
	if err := svc.SendPreviewPins(context.Background(), "creator@example.test", d); err != nil {
		t.Fatal(err)
	}
	_, body := oneMessage(t, srv)
	if strings.Contains(body, strings.Repeat("é", 201)) {
		t.Error("the excerpt is not capped at 200 runes")
	}
}

func TestSendPreviewPinsIsANoOpWhenUnconfigured(t *testing.T) {
	if err := newTestService(t).SendPreviewPins(context.Background(), "a@example.test", pinData(1)); err != nil {
		t.Error(err)
	}
}

func TestPreviewPinsKindStorage(t *testing.T) {
	if KindPreviewPins.StoresBody() {
		t.Error("a pin mail carries visitor text: its body is not stored")
	}
}
