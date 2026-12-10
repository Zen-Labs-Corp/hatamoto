package pluginhost

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

type fileLinkRepo struct {
	form.Repository
	sub *form.FormSubmission
}

func (r *fileLinkRepo) GetSubmissionByID(_ context.Context, id uuid.UUID) (*form.FormSubmission, error) {
	if r.sub == nil || r.sub.ID != id {
		return nil, form.ErrSubmissionNotFound
	}
	return r.sub, nil
}

type fileLinkPaths struct {
	EntityPaths
	base string
}

func (p fileLinkPaths) BaseURL(context.Context) string { return p.base }

type fileLinkAudit struct {
	plugin string
	sub    uuid.UUID
	detail map[string]any
}

const fileLinkSecret = "a-server-secret-of-some-length"

func fileLinkRig(t *testing.T, base string, audits *[]fileLinkAudit) (*API, *form.FormSubmission) {
	t.Helper()
	sub := &form.FormSubmission{ID: uuid.New(), FormID: uuid.New(), Data: map[string]any{
		"attachment": map[string]any{"id": strings.Repeat("ab", 16), "name": "a.pdf", "size": 3, "type": "application/pdf"},
		"note":       "x",
	}}
	svc := Services{
		Forms:     form.NewService(&fileLinkRepo{sub: sub}, nil),
		FileLinks: formlink.New(fileLinkSecret),
	}
	if base != "" {
		svc.Paths = fileLinkPaths{base: base}
	}
	if audits != nil {
		svc.FileLinkAudit = func(_ context.Context, plugin string, s uuid.UUID, d map[string]any) {
			*audits = append(*audits, fileLinkAudit{plugin, s, d})
		}
	}
	return fileLinkAPI(t, svc), sub
}

func fileLinkAPI(t *testing.T, svc Services) *API {
	t.Helper()
	g := NewGrantStore(nil)
	if err := g.Set(context.Background(), "a", []string{sdk.PermFormsRead, sdk.PermFormsFilesLink}); err != nil {
		t.Fatal(err)
	}
	return NewAPI(svc, g, func(p string) (sdk.Manifest, bool) { return sdk.Manifest{Name: p}, p == "a" }, nil)
}

func fileLinkCall(t *testing.T, a *API, args any) sdk.CallResponse {
	t.Helper()
	return sealCall(t, a, "a", sdk.FnFormsFileLink, args)
}

func TestFormsFileLinkMints(t *testing.T) {
	var audits []fileLinkAudit
	a, sub := fileLinkRig(t, "https://example.test/", &audits)
	resp := fileLinkCall(t, a, map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 3600})
	if !resp.OK {
		t.Fatalf("mint: %+v", resp.Error)
	}
	var r sdk.FormsFileLink
	if err := jsonx.UnmarshalPinned(resp.Result, &r); err != nil {
		t.Fatal(err)
	}
	const prefix = "https://example.test" + formlink.Prefix
	if !strings.HasPrefix(r.URL, prefix) {
		t.Fatalf("url %q lacks prefix %q", r.URL, prefix)
	}
	exp, err := time.Parse(time.RFC3339, r.ExpiresAt)
	if err != nil || !strings.HasSuffix(r.ExpiresAt, "Z") {
		t.Fatalf("expires_at %q: %v", r.ExpiresAt, err)
	}
	if d := time.Until(exp); d < 3590*time.Second || d > 3601*time.Second {
		t.Errorf("expires in %v, want about an hour", d)
	}
	tok := strings.TrimPrefix(r.URL, prefix)
	gotSub, gotField, ok := formlink.New(fileLinkSecret).Verify(tok, time.Now())
	if !ok || gotSub != sub.ID || gotField != "attachment" {
		t.Errorf("token verifies to %v %q %v", gotSub, gotField, ok)
	}
	if len(audits) != 1 || audits[0].plugin != "a" || audits[0].sub != sub.ID ||
		audits[0].detail["field"] != "attachment" || audits[0].detail["form"] != sub.FormID.String() || audits[0].detail["ttl_s"] != 3600 {
		t.Fatalf("audit = %+v", audits)
	}
	for k, v := range audits[0].detail {
		if s, _ := v.(string); strings.Contains(s, tok) {
			t.Errorf("audit detail %q holds the token", k)
		}
	}

	// Without a base URL the path stays relative.
	a, sub = fileLinkRig(t, "", nil)
	resp = fileLinkCall(t, a, map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 60})
	if !resp.OK {
		t.Fatalf("mint: %+v", resp.Error)
	}
	if err := jsonx.UnmarshalPinned(resp.Result, &r); err != nil || !strings.HasPrefix(r.URL, formlink.Prefix) {
		t.Errorf("relative url = %q (%v)", r.URL, err)
	}
}

func TestFormsFileLinkInvalidArguments(t *testing.T) {
	a, sub := fileLinkRig(t, "", nil)
	id := sub.ID.String()
	ok := func() map[string]any { return map[string]any{"submission_id": id, "field": "attachment", "ttl_s": 60} }
	with := func(k string, v any) map[string]any { m := ok(); m[k] = v; return m }
	without := func(k string) map[string]any { m := ok(); delete(m, k); return m }
	for name, args := range map[string]map[string]any{
		"ttl missing":      without("ttl_s"),
		"ttl 0":            with("ttl_s", 0),
		"ttl 59":           with("ttl_s", 59),
		"ttl 604801":       with("ttl_s", 604801),
		"ttl float":        with("ttl_s", 60.5),
		"unknown member":   with("extra", 1),
		"bad uuid":         with("submission_id", "nope"),
		"unknown sub":      with("submission_id", uuid.NewString()),
		"unknown field":    with("field", "missing"),
		"text field":       with("field", "note"),
		"empty field":      with("field", ""),
		"field too long":   with("field", strings.Repeat("f", formlink.MaxFieldBytes+1)),
		"field not UTF-8":  with("field", "\xff"),
		"submission empty": with("submission_id", ""),
	} {
		resp := fileLinkCall(t, a, args)
		if resp.OK || resp.Error == nil || resp.Error.Code != sdk.ErrInvalidArgument {
			t.Errorf("%s: %+v, want invalid_argument", name, resp)
		}
	}
}

func TestFormsFileLinkUnavailable(t *testing.T) {
	a, sub := fileLinkRig(t, "", nil)
	args := map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 60}
	for name, svc := range map[string]Services{
		"no forms":     {FileLinks: formlink.New(fileLinkSecret)},
		"no signer":    {Forms: a.svc.Forms},
		"empty secret": {Forms: a.svc.Forms, FileLinks: formlink.New("")},
	} {
		resp := fileLinkCall(t, fileLinkAPI(t, svc), args)
		if resp.OK || resp.Error == nil || resp.Error.Code != sdk.ErrUnavailable {
			t.Errorf("%s: %+v, want unavailable", name, resp)
		}
	}
}

func TestFormsFileLinkRateLimit(t *testing.T) {
	a, sub := fileLinkRig(t, "", nil)
	clock := time.Now()
	a.limits("a").links = &mintWindow{now: func() time.Time { return clock }}
	args := map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 60}
	for i := 0; i < 60; i++ {
		if resp := fileLinkCall(t, a, args); !resp.OK {
			t.Fatalf("mint %d: %+v", i+1, resp.Error)
		}
	}
	if resp := fileLinkCall(t, a, args); resp.OK || resp.Error.Code != sdk.ErrRateLimited {
		t.Fatalf("61st mint: %+v, want rate_limited", resp)
	}
	args["ttl_s"] = 1
	if resp := fileLinkCall(t, a, args); resp.OK || resp.Error.Code != sdk.ErrInvalidArgument {
		t.Errorf("invalid call after the limit: %+v, want invalid_argument", resp)
	}
	args["ttl_s"] = 60
	clock = clock.Add(59 * time.Second)
	if resp := fileLinkCall(t, a, args); resp.OK || resp.Error.Code != sdk.ErrRateLimited {
		t.Fatalf("mint at 59s: %+v, want rate_limited", resp)
	}
	clock = clock.Add(time.Second)
	if resp := fileLinkCall(t, a, args); !resp.OK {
		t.Fatalf("mint after the window: %+v", resp.Error)
	}
}

func TestFormsFileLinkNeedsFormsRead(t *testing.T) {
	a, sub := fileLinkRig(t, "", nil)
	g := NewGrantStore(nil)
	if err := g.Set(context.Background(), "a", []string{sdk.PermFormsFilesLink}); err != nil {
		t.Fatal(err)
	}
	a.grants = g
	resp := fileLinkCall(t, a, map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 60})
	if resp.OK || resp.Error.Code != sdk.ErrCapabilityDenied || resp.Error.Capability != sdk.PermFormsRead {
		t.Fatalf("without forms.read: %+v, want capability_denied for forms.read", resp)
	}
}

func TestFormsFileLinkFormNotFound(t *testing.T) {
	a, sub := fileLinkRig(t, "", nil)
	a.svc.Forms = form.NewService(&formGoneRepo{fileLinkRepo{sub: sub}}, nil)
	resp := fileLinkCall(t, a, map[string]any{"submission_id": sub.ID.String(), "field": "attachment", "ttl_s": 60})
	if resp.OK || resp.Error.Code != sdk.ErrInvalidArgument {
		t.Fatalf("form not found: %+v, want invalid_argument", resp)
	}
}

type formGoneRepo struct{ fileLinkRepo }

func (r *formGoneRepo) GetSubmissionByID(context.Context, uuid.UUID) (*form.FormSubmission, error) {
	return nil, form.ErrFormNotFound
}

func TestFormsFileLinkLoadRefused(t *testing.T) {
	r := newCapaRig(t)
	for name, mutate := range map[string]func(*sdk.Manifest){
		"no forms.read": func(m *sdk.Manifest) {
			m.SDK = "^0.32"
			m.Permissions = []string{sdk.PermKV, sdk.PermFormsFilesLink}
		},
		"sdk ^0.31": func(m *sdk.Manifest) {
			m.SDK = "^0.31"
			m.Permissions = []string{sdk.PermKV, sdk.PermFormsRead, sdk.PermFormsFilesLink}
		},
	} {
		st := r.rt.Load(context.Background(), capaManifest(mutate), plugintest.Build(t, "capa"))
		if st.Loaded {
			t.Errorf("%s: plugin loaded", name)
		}
	}
}
