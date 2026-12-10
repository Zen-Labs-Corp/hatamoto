package server

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/core/internal/testutil"
)

const linkTestSecret = "link-test-secret"

type linkFormRepo struct {
	form.Repository
	sub *form.FormSubmission
	err error
}

func (r *linkFormRepo) GetSubmissionByID(context.Context, uuid.UUID) (*form.FormSubmission, error) {
	return r.sub, r.err
}

type linkRig struct {
	s     *Server
	repo  *linkFormRepo
	sub   *form.FormSubmission
	path  string // the stored file
	log   *bytes.Buffer
	mux   *http.ServeMux
	token func(field string, exp time.Time) string
}

func newLinkRig(t *testing.T, secret string) *linkRig {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	root := t.TempDir()
	store, err := form.NewFileStore(root)
	testutil.NoError(t, err)
	st, err := store.Stage(strings.NewReader("0123456789abcdef"), 1<<20)
	testutil.NoError(t, err)
	formID := uuid.New()
	id, err := store.Commit(formID, st)
	testutil.NoError(t, err)
	sub := &form.FormSubmission{
		ID: uuid.New(), FormID: formID, CreatedAt: time.Now().Add(-time.Hour),
		Data: map[string]any{
			"attachment": map[string]any{"id": id, "name": "report.pdf", "size": 16, "type": "application/pdf"},
			"note":       "hello",
		},
	}
	repo := &linkFormRepo{sub: sub}
	svc := form.NewService(repo, logger)
	svc.SetFileStore(store)
	s := &Server{cfg: &config.Config{Secret: secret}, logger: logger, formService: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+formFileLinkPrefix+"{token}", s.handleFormFileLink)
	signer := formlink.New(linkTestSecret)
	return &linkRig{s: s, repo: repo, sub: sub, log: logs, mux: mux,
		path: filepath.Join(root, formID.String(), id),
		token: func(field string, exp time.Time) string {
			tok, err := signer.Sign(sub.ID, field, exp)
			testutil.NoError(t, err)
			return tok
		}}
}

func (g *linkRig) do(method, token string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, formFileLinkPrefix+token, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	g.mux.ServeHTTP(rec, req)
	return rec
}

func (g *linkRig) downloads() int {
	return strings.Count(g.log.String(), `"action":"form.file_download"`)
}

func TestFormFileLinkServesFile(t *testing.T) {
	g := newLinkRig(t, linkTestSecret)
	tok := g.token("attachment", time.Now().Add(time.Hour))
	rec := g.do(http.MethodGet, tok)
	if rec.Code != 200 || rec.Body.String() != "0123456789abcdef" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if cd := h.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "report.pdf") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	for k, want := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "private, no-store",
		"X-Robots-Tag":            "noindex",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "sandbox",
		"Content-Type":            "application/pdf",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if g.downloads() != 1 {
		t.Errorf("downloads = %d, want 1", g.downloads())
	}
	if strings.Contains(g.log.String(), tok) || strings.Contains(g.log.String(), "report.pdf") {
		t.Error("log holds the token or the file name")
	}
	head := g.do(http.MethodHead, tok)
	if head.Code != 200 || g.downloads() != 1 {
		t.Errorf("HEAD: %d, downloads %d", head.Code, g.downloads())
	}
}

func TestFormFileLinkRefusals(t *testing.T) {
	exp := time.Now().Add(time.Hour)
	cases := map[string]func(g *linkRig) string{
		"expired":  func(g *linkRig) string { return g.token("attachment", time.Now().Add(-time.Minute)) },
		"tampered": func(g *linkRig) string { return "x" + g.token("attachment", exp) },
		"garbage":  func(*linkRig) string { return "garbage" },
		"deleted": func(g *linkRig) string {
			g.repo.sub, g.repo.err = nil, form.ErrSubmissionNotFound
			return g.token("attachment", exp)
		},
		"file removed": func(g *linkRig) string {
			testutil.NoError(t, os.Remove(g.path))
			return g.token("attachment", exp)
		},
		"field without file": func(g *linkRig) string { return g.token("note", exp) },
		"unknown field":      func(g *linkRig) string { return g.token("nope", exp) },
	}
	var want string
	for name, mk := range cases {
		g := newLinkRig(t, linkTestSecret)
		rec := g.do(http.MethodGet, mk(g))
		if rec.Code != 404 {
			t.Errorf("%s: code %d", name, rec.Code)
		}
		if want == "" {
			want = rec.Body.String()
		} else if rec.Body.String() != want {
			t.Errorf("%s: body differs: %q", name, rec.Body.String())
		}
		if g.downloads() != 0 {
			t.Errorf("%s: audited a download", name)
		}
	}
	g := newLinkRig(t, "another-secret")
	if rec := g.do(http.MethodGet, g.token("attachment", exp)); rec.Code != 404 || rec.Body.String() != want {
		t.Errorf("other secret: %d %q", rec.Code, rec.Body.String())
	}
	g = newLinkRig(t, "")
	if rec := g.do(http.MethodGet, g.token("attachment", exp)); rec.Code != 404 || rec.Body.String() != want {
		t.Errorf("no secret: %d %q", rec.Code, rec.Body.String())
	}
}

func TestFormFileLinkCountsAsDownload(t *testing.T) {
	for _, tc := range []struct {
		method, rng string
		want        int
	}{
		{http.MethodGet, "", 1},
		{http.MethodHead, "", 0},
		{http.MethodGet, "bytes=0-9", 1},
		{http.MethodGet, "bytes=10-", 0},
	} {
		g := newLinkRig(t, linkTestSecret)
		tok := g.token("attachment", time.Now().Add(time.Hour))
		if tc.rng != "" {
			g.do(tc.method, tok, "Range", tc.rng)
		} else {
			g.do(tc.method, tok)
		}
		if got := g.downloads(); got != tc.want {
			t.Errorf("%s %q: downloads = %d, want %d", tc.method, tc.rng, got, tc.want)
		}
	}
}
