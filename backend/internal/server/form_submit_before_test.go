package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/sdk"
)

// refuseSlug registers a form.submit.before filter that refuses one form slug
// and records what it was shown.
func refuseSlug(t *testing.T, srv *Server, slug string, reason error) *[]sdk.FormSubmitBeforeEvent {
	t.Helper()
	var seen []sdk.FormSubmitBeforeEvent
	srv.hooks = hooks.New(srv.logger)
	srv.hooks.AddFilter(sdk.FormSubmitBefore.Name, 0, func(_ context.Context, v any) (any, error) {
		ev := v.(sdk.FormSubmitBeforeEvent)
		seen = append(seen, ev)
		if ev.FormSlug == slug {
			return v, reason
		}
		return v, nil
	})
	return &seen
}

// addSecondForm puts a form "other" with the same fields next to "t".
func addSecondForm(repo *fakeFormRepo) {
	t := repo.forms["t"]
	o := *t
	o.ID, o.Slug = uuid.New(), "other"
	repo.forms["other"] = &o
}

func submitMultipart(srv *Server, slug string, body *strings.Reader, ct string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/public/forms/"+slug+"/submit", body)
	req.Header.Set("Content-Type", ct)
	req.SetPathValue("slug", slug)
	rec := httptest.NewRecorder()
	srv.handlePublicFormSubmit(rec, req)
	return rec
}

func TestFormSubmitBeforeRejectJSON(t *testing.T) {
	t.Parallel()
	srv, repo, root := newUploadServer(t)
	addSecondForm(repo)
	seen := refuseSlug(t, srv, "t", &sdk.Reject{Reason: "  no thanks\n"})

	body, ct := multipartBody(t, map[string]string{"name": "Ada"}, uploadPart{"cv", "cv.pdf", testPDF})
	rec := postMultipart(srv, body, ct)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"error":"no thanks"`) {
		t.Fatalf("refused submit = %d %s", rec.Code, rec.Body)
	}
	if len(repo.subs) != 0 {
		t.Errorf("a refused submission was stored: %+v", repo.subs)
	}
	if left := storedFiles(t, root); len(left) != 0 {
		t.Errorf("uploads left behind: %v", left)
	}
	if len(*seen) != 1 || (*seen)[0].FormSlug != "t" || (*seen)[0].Fields["name"] != "Ada" {
		t.Errorf("filter saw %+v", *seen)
	}

	// The same plugin lets another form through.
	b2, ct2 := multipartBody(t, map[string]string{"name": "Bob"}, uploadPart{"cv", "cv.pdf", testPDF})
	rec = submitMultipart(srv, "other", strings.NewReader(b2.String()), ct2)
	if rec.Code != http.StatusCreated || len(repo.subs) != 1 {
		t.Fatalf("other form = %d %s subs=%d", rec.Code, rec.Body, len(repo.subs))
	}
}

func TestFormSubmitBeforeOtherErrorFailsOpen(t *testing.T) {
	t.Parallel()
	srv, repo, _ := newUploadServer(t)
	refuseSlug(t, srv, "t", errors.New("plugin crashed"))
	body, ct := multipartBody(t, map[string]string{"name": "Ada"}, uploadPart{"cv", "cv.pdf", testPDF})
	if rec := postMultipart(srv, body, ct); rec.Code != http.StatusCreated || len(repo.subs) != 1 {
		t.Fatalf("a failing filter must not block: %d %s subs=%d", rec.Code, rec.Body, len(repo.subs))
	}
}

func TestFormSubmitBeforeBrokenPluginDoesNotShieldLaterReject(t *testing.T) {
	t.Parallel()
	srv, repo := newFormPostServer(t)
	srv.hooks = hooks.New(srv.logger)
	srv.hooks.AddFilter(sdk.FormSubmitBefore.Name, 0, func(_ context.Context, v any) (any, error) {
		return v, hooks.ErrFailClosed
	})
	srv.hooks.AddFilter(sdk.FormSubmitBefore.Name, 0, func(_ context.Context, v any) (any, error) {
		return v, &sdk.Reject{Reason: "no"}
	})
	rec := postForm(srv, "contact", url.Values{"name": {"Ada"}, "_redirect": {"/contact"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/contact?form_error=1" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(repo.subs) != 0 {
		t.Errorf("a refused submission was stored")
	}
}

func TestFormSubmitBeforeRejectNativePost(t *testing.T) {
	t.Parallel()
	srv, repo := newFormPostServer(t)
	srv.hooks = hooks.New(srv.logger)
	srv.hooks.AddFilter(sdk.FormSubmitBefore.Name, 0, func(_ context.Context, v any) (any, error) {
		return v, &sdk.Reject{Reason: "no"}
	})
	rec := postForm(srv, "contact", url.Values{"name": {"Ada"}, "_redirect": {"/contact"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/contact?form_error=1" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(repo.subs) != 0 {
		t.Errorf("a refused submission was stored")
	}
}

func TestFormSubmitBeforeSkippedWithoutFilter(t *testing.T) {
	t.Parallel()
	// No engine at all, and an engine with no such filter: both behave as before.
	srv, repo := newFormPostServer(t)
	if rec := postForm(srv, "contact", url.Values{"name": {"Ada"}, "_redirect": {"/c"}}); rec.Code != http.StatusSeeOther || len(repo.subs) != 1 {
		t.Fatalf("nil hooks: %d subs=%d", rec.Code, len(repo.subs))
	}
	srv.hooks = hooks.New(srv.logger)
	if rec := postForm(srv, "contact", url.Values{"name": {"Ada"}, "_redirect": {"/c"}}); rec.Code != http.StatusSeeOther || len(repo.subs) != 2 {
		t.Fatalf("empty engine: %d subs=%d", rec.Code, len(repo.subs))
	}
	if err := srv.applyFormSubmitBefore(context.Background(), &form.Form{}, nil, submitMeta{}); err != nil {
		t.Errorf("no filter registered but got %v", err)
	}
}

func TestCleanSubmitReject(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 150) // 300 bytes
	for in, want := range map[string]string{
		"":              "",
		" \n\t ":        "",
		" a\x00b\x1b c": "ab c",
		"bad\xffbyte":   "badbyte",
		long:            strings.Repeat("é", 100),
	} {
		if got := cleanSubmitReject(in); got != want {
			t.Errorf("cleanSubmitReject(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormSubmitBeforeEmptyReasonUsesGenericMessage(t *testing.T) {
	t.Parallel()
	srv, repo, _ := newUploadServer(t)
	refuseSlug(t, srv, "t", &sdk.Reject{})
	body, ct := multipartBody(t, map[string]string{"name": "Ada"}, uploadPart{"cv", "cv.pdf", testPDF})
	rec := postMultipart(srv, body, ct)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "could not be accepted") || len(repo.subs) != 0 {
		t.Fatalf("got %d %s subs=%d", rec.Code, rec.Body, len(repo.subs))
	}
}

func TestFormSubmitBeforeNotCalledForSpam(t *testing.T) {
	t.Parallel()
	srv, repo := settingsServer(t, form.FormSettings{BlockedWords: []string{"casino"}})
	seen := refuseSlug(t, srv, "contact", &sdk.Reject{Reason: "no"})
	if code := sendJSON(srv, "203.0.113.1", `{"name":"Ada","message":"casino"}`); code != http.StatusCreated {
		t.Fatalf("spam status = %d, want it stored quietly", code)
	}
	if len(*seen) != 0 || len(repo.subs) != 1 || repo.subs[0].Status != form.SubmissionStatusSpam {
		t.Fatalf("filter saw %d, stored %+v", len(*seen), repo.subs)
	}
	if code := sendJSON(srv, "203.0.113.1", `{"name":"Ada","message":"hello"}`); code != http.StatusUnprocessableEntity || len(*seen) != 1 {
		t.Fatalf("clean submit = %d, filter saw %d", code, len(*seen))
	}
}
