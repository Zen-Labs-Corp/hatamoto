package server

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/testutil"
)

func TestTrackingAccess_KeyAccessMatrix(t *testing.T) {
	editorKey := func(name string, scopes ...auth.APIKeyScope) *auth.APIKey {
		k := seoKey(name, scopes...)
		k.CreatorRole = "editor"
		return k
	}
	keys := map[string]*auth.APIKey{
		"ws":    seoKey("ws", auth.ScopeWriteSettings),
		"all":   seoKey("all", auth.ScopeAll),
		"wsEd":  editorKey("wsEd", auth.ScopeWriteSettings),
		"allEd": editorKey("allEd", auth.ScopeAll),
		"wseo":  seoKey("wseo", auth.ScopeWriteSEO),
		"rseo":  seoKey("rseo", auth.ScopeReadSEO),
		"rent":  seoKey("rent", auth.ScopeReadEntities),
		"forms": seoKey("forms", auth.ScopeWriteForms),
		"terms": seoKey("terms", auth.ScopeWriteTerms),
	}
	routes := []struct{ method, path, body string }{
		{http.MethodGet, trackingPath, ""},
		{http.MethodPut, trackingPath, `{"exclude_signed_in":true}`},
		{http.MethodGet, siteAccessPath, ""},
		{http.MethodPut, siteAccessPath, `{"mode":"open"}`},
	}
	cases := []struct {
		name, role, key string
		want            int
	}{
		{"owner key ws", "", "ws", 200},
		{"owner key *", "", "all", 200},
		{"editor key ws", "", "wsEd", 403},
		{"editor key *", "", "allEd", 403},
		{"write:seo", "", "wseo", 403},
		{"read:seo", "", "rseo", 403},
		{"read:entities", "", "rent", 403},
		{"write:forms", "", "forms", 403},
		{"write:terms", "", "terms", 403},
		{"session owner", "owner", "", 200},
		{"session editor", "editor", "", 403},
		{"anonymous", "", "", 401},
	}
	for _, c := range cases {
		for _, rt := range routes {
			t.Run(c.name+" "+rt.method+" "+rt.path, func(t *testing.T) {
				f := newTrackingAccessFixture()
				rec := doSiteKey(trackingAccessRouter(c.role, f.h, keys), rt.method, rt.path, c.key, rt.body)
				testutil.Equal(t, c.want, rec.Code, rec.Body.String())
				if c.want == 403 {
					testutil.Equal(t, `{"error":"forbidden"}`, strings.TrimSpace(rec.Body.String()))
				}
				if c.want != 200 {
					testutil.Equal(t, 0, f.tracking.saves+f.access.saves)
				}
			})
		}
	}
}

func TestTrackingAccess_KeySaveAudited(t *testing.T) {
	keys := map[string]*auth.APIKey{"ci": seoKey("ci", auth.ScopeWriteSettings)}
	f := newTrackingAccessFixture()
	var events []admin.AuditEvent
	f.h.audit = func(r *http.Request, action, target string, detail map[string]any) {
		e, ok := restSettingsAuditEvent(r, action, target, detail)
		if !ok {
			t.Errorf("no audit event for %s", action)
		}
		events = append(events, e)
	}
	h := trackingAccessRouter("", f.h, keys)
	testutil.Equal(t, 200, doSiteKey(h, http.MethodPut, trackingPath, "ci", `{"exclude_signed_in":false}`).Code)
	testutil.Equal(t, 200, doSiteKey(h, http.MethodPut, siteAccessPath, "ci", `{"mode":"maintenance"}`).Code)
	testutil.Equal(t, 2, len(events))
	for i, action := range []string{"tracking.settings", "site-access.change"} {
		e := events[i]
		testutil.Equal(t, action, e.Action)
		testutil.Equal(t, "api_key", e.ActorKind)
		testutil.Equal(t, "api-key:ci", e.Actor)
		if e.KeyID == "" {
			t.Errorf("%s: KeyID empty", action)
		}
		testutil.Equal(t, "api", e.Detail["via"])
	}
}
