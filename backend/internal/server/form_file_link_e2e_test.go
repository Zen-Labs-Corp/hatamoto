package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/testutil"
	"hatamoto.dev/sdk"
)

// mintLink calls forms.file_link as a plugin through the host dispatcher and
// returns the minted path.
func mintLink(t *testing.T, g *linkRig, secret string) (string, sdk.CallResponse) {
	t.Helper()
	grants := pluginhost.NewGrantStore(nil)
	testutil.NoError(t, grants.Set(context.Background(), "board", []string{sdk.PermFormsRead, sdk.PermFormsFilesLink}))
	api := pluginhost.NewAPI(pluginhost.Services{
		Forms:         g.s.formService,
		FileLinks:     formlink.New(secret),
		FileLinkAudit: g.s.pluginFileLinkAudit,
	}, grants, func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p}, p == "board" }, nil)
	in, err := jsonx.MarshalPinned(map[string]any{"fn": sdk.FnFormsFileLink, "args": map[string]any{
		"submission_id": g.sub.ID.String(), "field": "attachment", "ttl_s": 600}})
	testutil.NoError(t, err)
	var resp sdk.CallResponse
	testutil.NoError(t, jsonx.UnmarshalPinned(api.Call(context.Background(), "board", in), &resp))
	if !resp.OK {
		return "", resp
	}
	var link sdk.FormsFileLink
	testutil.NoError(t, jsonx.UnmarshalPinned(resp.Result, &link))
	return link.URL, resp
}

func TestFormFileLinkEndToEnd(t *testing.T) {
	t.Run("mint then download then submission gone", func(t *testing.T) {
		g := newLinkRig(t, linkTestSecret)
		u, resp := mintLink(t, g, linkTestSecret)
		if u == "" || !strings.HasPrefix(u, formlink.Prefix) {
			t.Fatalf("mint: %+v url %q", resp, u)
		}
		tok := strings.TrimPrefix(u, formlink.Prefix)

		rec := g.do(http.MethodGet, tok)
		if rec.Code != 200 || rec.Body.String() != "0123456789abcdef" {
			t.Fatalf("download: %d %q", rec.Code, rec.Body.String())
		}
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"Cache-Control":          "private, no-store",
			"X-Robots-Tag":           "noindex",
			"Referrer-Policy":        "no-referrer",
		} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("Content-Disposition = %q", rec.Header().Get("Content-Disposition"))
		}

		logs := g.log.String()
		for _, action := range []string{formlink.ActionLink, formlink.ActionDownload} {
			if !strings.Contains(logs, `"action":"`+action+`"`) {
				t.Errorf("no %s audit line", action)
			}
		}
		if !strings.Contains(logs, `"actor":"plugin:board"`) {
			t.Error("mint is not attributed to the plugin")
		}
		if strings.Contains(logs, tok) {
			t.Error("a log line holds the token")
		}

		g.repo.sub, g.repo.err = nil, form.ErrSubmissionNotFound
		if rec := g.do(http.MethodGet, tok); rec.Code != http.StatusNotFound {
			t.Errorf("after the submission is gone: %d, want 404", rec.Code)
		}
	})

	t.Run("no secret", func(t *testing.T) {
		g := newLinkRig(t, "")
		if _, resp := mintLink(t, g, ""); resp.OK || resp.Error.Code != sdk.ErrUnavailable {
			t.Errorf("mint without a secret: %+v, want unavailable", resp)
		}
		tok := g.token("attachment", time.Now().Add(time.Hour))
		if rec := g.do(http.MethodGet, tok); rec.Code != http.StatusNotFound {
			t.Errorf("route without a secret: %d, want 404", rec.Code)
		}
	})
}
