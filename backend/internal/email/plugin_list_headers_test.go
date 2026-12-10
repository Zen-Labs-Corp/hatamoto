package email

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/email/smtptest"
)

const (
	listHTTPS  = "<https://example.test/u?t=1>"
	listMailto = "<mailto:u@example.test?subject=stop>"
)

func sendWithList(t *testing.T, opts SendOptions) (*smtptest.Server, error) {
	t.Helper()
	srv := smtptest.Start(t, smtptest.Options{})
	svc := newSink(t, sinkConfig(srv, SecurityNone))
	_, err := svc.SendTrackedWith(context.Background(), opts,
		[]string{"v@example.test"}, "Subject", "<p>h</p>", "t")
	return srv, err
}

func listHead(t *testing.T, srv *smtptest.Server) string {
	t.Helper()
	msgs := srv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	head, _, _ := strings.Cut(msgs[0].Data, "\r\n\r\n")
	return head
}

func TestPluginListHeaders_Both(t *testing.T) {
	srv, err := sendWithList(t, SendOptions{Kind: KindPlugin, Plugin: "acme", List: ListHeaders{
		Unsubscribe:     listHTTPS + ",  " + listMailto,
		UnsubscribePost: ListUnsubscribeOneClick,
	}})
	if err != nil {
		t.Fatal(err)
	}
	head := listHead(t, srv)
	if n := strings.Count(head, "List-Unsubscribe: "+listHTTPS+", "+listMailto+"\r\n"); n != 1 {
		t.Errorf("List-Unsubscribe count = %d:\n%s", n, head)
	}
	if n := strings.Count(head, "List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n"); n != 1 {
		t.Errorf("List-Unsubscribe-Post count = %d:\n%s", n, head)
	}
}

func TestPluginListHeaders_MailtoOnlyHasNoPost(t *testing.T) {
	srv, err := sendWithList(t, SendOptions{List: ListHeaders{Unsubscribe: listMailto}})
	if err != nil {
		t.Fatal(err)
	}
	head := listHead(t, srv)
	if !strings.Contains(head, "List-Unsubscribe: "+listMailto+"\r\n") || strings.Contains(head, "List-Unsubscribe-Post") {
		t.Errorf("unexpected head:\n%s", head)
	}
}

func TestPluginListHeaders_ZeroAddsNothing(t *testing.T) {
	srv, err := sendWithList(t, SendOptions{Kind: KindPlugin, Plugin: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if head := listHead(t, srv); strings.Contains(head, "List-") {
		t.Errorf("unexpected list header:\n%s", head)
	}
}

var badListHeaders = []ListHeaders{
	{Unsubscribe: "<http://example.test/u>"},
	{Unsubscribe: "https://example.test/u"},
	{Unsubscribe: "<https://example.test/x>\r\nBcc: x@example.test"},
	{Unsubscribe: "<https://example.test/x>\x00"},
	{Unsubscribe: "<https://example.test/x>\t"},
	{Unsubscribe: strings.Repeat(listHTTPS+",", 4) + listHTTPS},
	{Unsubscribe: "<https://example.test/" + strings.Repeat("a", 900) + ">"},
	{Unsubscribe: "<>"},
	{Unsubscribe: "<https://example.test/a b>"},
	{Unsubscribe: "<javascript:alert(1)>"},
	{Unsubscribe: "<https://user@example.test/u>"},
	{Unsubscribe: "<https:///u>"},
	{Unsubscribe: "<mailto:Someone <u@example.test>>"},
	{Unsubscribe: "<mailto:Name u@example.test>"},
	{Unsubscribe: listHTTPS + ",,"},
	{Unsubscribe: listHTTPS, UnsubscribePost: "yes"},
	{Unsubscribe: listMailto, UnsubscribePost: ListUnsubscribeOneClick},
	{UnsubscribePost: ListUnsubscribeOneClick},
}

func TestPluginListHeaders_Validate(t *testing.T) {
	if err := (ListHeaders{}).Validate(); err != nil {
		t.Errorf("zero value: %v", err)
	}
	for _, ok := range []ListHeaders{
		{Unsubscribe: listHTTPS},
		{Unsubscribe: listMailto},
		{Unsubscribe: strings.Repeat(listHTTPS+",", 3) + listMailto, UnsubscribePost: ListUnsubscribeOneClick},
	} {
		if err := ok.Validate(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	for _, bad := range badListHeaders {
		if err := bad.Validate(); !errors.Is(err, ErrBadHeader) {
			t.Errorf("%+v: err = %v, want ErrBadHeader", bad, err)
		}
	}
}

func TestPluginListHeaders_RejectedSendsNothing(t *testing.T) {
	cases := make([]SendOptions, 0, len(badListHeaders)+1)
	for _, bad := range badListHeaders {
		cases = append(cases, SendOptions{List: bad})
	}
	cases = append(cases, SendOptions{
		ListUnsubscribe: "https://example.test/x",
		List:            ListHeaders{Unsubscribe: listHTTPS},
	})
	for _, opts := range cases {
		srv, err := sendWithList(t, opts)
		if !errors.Is(err, ErrBadHeader) {
			t.Errorf("%+v: err = %v, want ErrBadHeader", opts.List, err)
		}
		if len(srv.Messages()) != 0 {
			t.Errorf("%+v: message was delivered", opts.List)
		}
	}
}
