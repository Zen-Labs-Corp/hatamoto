package server

import (
	"io"
	"log/slog"
	"testing"

	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/email/smtptest"
	"hatamoto.dev/core/internal/user"

	"hatamoto.dev/core/internal/form"
)

func consentForm() *form.Form {
	return &form.Form{Fields: []form.FormField{
		{ID: "n", Type: form.FieldTypeText, Name: "name", Label: "Name"},
		{ID: "c", Type: form.FieldTypeConsent, Name: "agree", Label: "I accept the terms", Link: "/terms"},
		{ID: "x", Type: form.FieldTypeConsent, Name: "extra", Label: "Extra consent",
			Logic: &form.FieldLogic{FieldID: "n", Op: "is", Value: "Grace"}},
	}}
}

func TestFormSubmitStoresConsentWording(t *testing.T) {
	t.Parallel()
	f := consentForm()
	srv, repo := newTypesServer(t, f)
	if code, out := submitJSON(t, srv, `{"name":"Ada","agree":true,"extra":true}`); code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	want := []form.ConsentRecord{{Field: "agree", Label: "I accept the terms", Link: "/terms", Version: form.ConsentVersion("I accept the terms", "/terms")}}
	got := repo.subs[0].Metadata.Consent
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("consent = %+v, want %+v (the logic-hidden field gets no record)", got, want)
	}
	// Editing the label later does not touch what was stored.
	f.Fields[1].Label = "I accept the new terms"
	if repo.subs[0].Metadata.Consent[0] != want[0] {
		t.Errorf("stored wording changed: %+v", repo.subs[0].Metadata.Consent)
	}
	if code, _ := submitJSON(t, srv, `{"name":"Ada","agree":true}`); code != 201 {
		t.Fatalf("second submit %d", code)
	}
	if v := repo.subs[1].Metadata.Consent[0].Version; v == want[0].Version || v != form.ConsentVersion("I accept the new terms", "/terms") {
		t.Errorf("new wording version = %q", v)
	}
}

func TestFormSubmitConsentKeptUnderNoIP(t *testing.T) {
	t.Parallel()
	f := consentForm()
	f.Settings.NoIP = true
	srv, repo := newTypesServer(t, f)
	if code, out := submitJSON(t, srv, `{"agree":true}`); code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	if m := repo.subs[0].Metadata; len(m.Consent) != 1 || m.IPAddress != "" {
		t.Errorf("no_ip metadata = %+v", m)
	}
}

func TestFormSubmitConsentDroppedWhenStoreOff(t *testing.T) {
	t.Setenv("EMAIL_DISABLED", "")
	sink := smtptest.Start(t, smtptest.Options{Mode: smtptest.Plain})
	svc, err := email.NewService(email.Config{SMTPHost: sink.Host(), SMTPPort: sink.Port(), FromAddress: "site@example.test", Security: email.SecurityNone},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	notify := "admin@x.test"
	f := consentForm()
	f.Settings.NotifyEmail = &notify
	f.Settings.StoreOff = true
	srv, repo := newTypesServer(t, f)
	srv.emailService = svc
	srv.userRepo = notifyUsers{byEmail: map[string]user.Role{"admin@x.test": user.RoleOwner}}
	srv.adminBundle.Store(&adminBundle{prefix: "/hq-x7k"})
	if code, out := submitJSON(t, srv, `{"agree":true}`); code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	if len(repo.subs) != 1 || len(repo.subs[0].Data) != 0 || repo.subs[0].Metadata.Consent != nil {
		t.Errorf("store off kept data or consent: %+v", repo.subs)
	}
}
