package sdk

import (
	"testing"

	jsonv2 "encoding/json/v2"
)

func TestMailSendArgsJSON(t *testing.T) {
	b, err := jsonv2.Marshal(MailSendArgs{To: []string{"a@example.test"}, Subject: "s", Text: "t"})
	if err != nil {
		t.Fatal(err)
	}
	// No headers member: a host older than 0.32 still accepts the call.
	if got, want := string(b), `{"to":["a@example.test"],"subject":"s","text":"t"}`; got != want {
		t.Errorf("without headers = %s, want %s", got, want)
	}
	b, err = jsonv2.Marshal(MailSendArgs{To: []string{"a@example.test"}, Subject: "s", HTML: "<p>t</p>",
		Headers: map[string]string{HeaderListUnsubscribePost: ListUnsubscribeOneClick}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"to":["a@example.test"],"subject":"s","html":"<p>t</p>","headers":{"List-Unsubscribe-Post":"List-Unsubscribe=One-Click"}}`; got != want {
		t.Errorf("with headers = %s, want %s", got, want)
	}
}

func TestMailSendArgsPrivate(t *testing.T) {
	b, err := jsonv2.Marshal(MailSendArgs{To: []string{"a@example.test"}, Subject: "s", Text: "t", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"to":["a@example.test"],"subject":"s","text":"t","private":true}`; got != want {
		t.Errorf("private = %s, want %s", got, want)
	}
	b, err = jsonv2.Marshal(MailSendArgs{To: []string{"a@example.test"}, Subject: "s", Text: "t"})
	if err != nil {
		t.Fatal(err)
	}
	// Without the flag the member is absent, so a host older than 0.36 accepts the call.
	if got, want := string(b), `{"to":["a@example.test"],"subject":"s","text":"t"}`; got != want {
		t.Errorf("not private = %s, want %s", got, want)
	}
}
