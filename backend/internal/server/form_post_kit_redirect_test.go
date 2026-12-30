package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// kitDemoForm is a kit-shaped form: the settings and field layout a kit's
// form carries (no_ip, a rate limit, retention, an optional checkbox, and a
// success page), decoded from JSON the way kit.json holds it.
const kitDemoForm = `{
  "slug": "demo",
  "fields": [
    {"id":"f1","type":"text","name":"name","label":"Name","required":true},
    {"id":"f2","type":"email","name":"email","label":"Email","required":true},
    {"id":"f3","type":"text","name":"company","label":"Company","required":true},
    {"id":"f5","type":"select","name":"team_size","label":"Team size","required":true,"options":[{"label":"11-50","value":"11-50"}]},
    {"id":"f4","type":"checkbox","name":"product_news","label":"Send me product news"}
  ],
  "settings": {"success_redirect_url":"/demo-schedule","no_ip":true,"rate_limit_per_hour":5,"retention_days":90,"store_submissions":true}
}`

func newKitFormServer(t *testing.T) (*Server, *fakeFormRepo) {
	t.Helper()
	var f struct {
		Slug     string            `json:"slug"`
		Fields   []form.FormField  `json:"fields"`
		Settings form.FormSettings `json:"settings"`
	}
	if err := jsonx.Unmarshal([]byte(kitDemoForm), &f); err != nil {
		t.Fatal(err)
	}
	repo := &fakeFormRepo{forms: map[string]*form.Form{
		"demo": {ID: uuid.New(), Slug: f.Slug, Status: form.StatusActive, Fields: f.Fields, Settings: f.Settings},
	}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Server{cfg: &config.Config{}, logger: logger, formService: form.NewService(repo, logger)}, repo
}

// A plain POST from a kit page ends on the form's success page, not back on
// the form with ?submitted=1: ticked or not, multipart or urlencoded, and a
// bot's honeypot post gets the same answer while nothing is stored.
func TestFormPostKitFormEndsOnSuccessPage(t *testing.T) {
	t.Parallel()
	base := url.Values{"_redirect": {"/demo"}, "page_url": {"/demo"}, "name": {"Ada"}, "email": {"ada@example.test"}, "company": {"Acme"}, "team_size": {"11-50"}}
	with := func(k, v string) url.Values {
		out := url.Values{}
		for key, vals := range base {
			out[key] = vals
		}
		out.Set(k, v)
		return out
	}
	cases := []struct {
		name       string
		values     url.Values
		want       string
		wantStored int
	}{
		{"checkbox unticked", base, "/demo-schedule", 1},
		{"checkbox ticked", with("product_news", "true"), "/demo-schedule", 1},
		{"honeypot filled", with("hm_website", "x"), "/demo-schedule", 0},
		{"invalid email", with("email", "nope"), "/demo?form_error=1", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv, repo := newKitFormServer(t)
			req := httptest.NewRequest(http.MethodPost, "/forms/demo/submit", strings.NewReader(c.values.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("slug", "demo")
			rec := httptest.NewRecorder()
			srv.handlePublicFormPost(rec, req)
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != c.want {
				t.Errorf("got %d %q, want 303 %q", rec.Code, rec.Header().Get("Location"), c.want)
			}
			if len(repo.subs) != c.wantStored {
				t.Errorf("stored %d submissions, want %d", len(repo.subs), c.wantStored)
			}
		})
	}
}

func TestFormPostKitFormMultipartEndsOnSuccessPage(t *testing.T) {
	t.Parallel()
	srv, repo := newKitFormServer(t)
	body, ct := multipartBody(t, map[string]string{"_redirect": "/demo", "name": "Ada", "email": "ada@example.test", "company": "Acme", "team_size": "11-50"})
	req := httptest.NewRequest(http.MethodPost, "/forms/demo/submit", bytes.NewReader(body.Bytes()))
	req.Header.Set("Content-Type", ct)
	req.SetPathValue("slug", "demo")
	rec := httptest.NewRecorder()
	srv.handlePublicFormPost(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/demo-schedule" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(repo.subs) != 1 {
		t.Errorf("stored %d submissions, want 1", len(repo.subs))
	}
}
