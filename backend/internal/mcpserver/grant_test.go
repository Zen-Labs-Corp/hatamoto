package mcpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/internal/agentpolicystate"
	"hatamoto.dev/core/internal/auditctx"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/reviewflow"
)

const grntOrigin = "https://site.example"

var grntGrantID, grntClientID, grntPersonID = uuid.New(), uuid.New(), uuid.New()

// grntStore answers VerifyAccess("hmo_good") with a.
type grntStore struct {
	a       mcpoauth.Access
	err     error
	lookups atomic.Int32
	touched atomic.Int32
}

func (g *grntStore) VerifyAccess(_ context.Context, tok string) (mcpoauth.Access, error) {
	g.lookups.Add(1)
	if g.err != nil {
		return mcpoauth.Access{}, g.err
	}
	if tok != "hmo_good" {
		return mcpoauth.Access{}, mcpoauth.ErrInvalidToken
	}
	return g.a, nil
}

func (g *grntStore) TouchGrant(context.Context, uuid.UUID) error {
	g.touched.Add(1)
	return nil
}

func grntAccess(role string, scopes ...hmauth.APIKeyScope) mcpoauth.Access {
	ss := make([]string, len(scopes))
	for i, s := range scopes {
		ss[i] = string(s)
	}
	return mcpoauth.Access{GrantID: grntGrantID, ClientID: grntClientID, ClientName: "Example MCP client", Scopes: ss,
		Resource: mcpoauth.Resource(grntOrigin), Expires: time.Now().Add(time.Hour),
		Person: mcpoauth.Person{UserID: grntPersonID, Name: "Ada", Role: role}}
}

// grntServer serves /mcp with st as the grant store and the switch at on. The key
// path stays wired, so a test can show it unchanged.
func grntServer(t *testing.T, st *grntStore, on bool, d Deps) *httptest.Server {
	t.Helper()
	d.Keys = fakeKeys{scopes: []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, role: "owner"}
	d.Grants = st
	d.OAuthEnabled = func(context.Context) bool { return on }
	d.PublicOrigin = grntOrigin
	if d.Audit == nil {
		d.Audit = nopAudit{}
	}
	ts := httptest.NewServer(New(d, "test"))
	t.Cleanup(ts.Close)
	return ts
}

func grntSession(t *testing.T, ts *httptest.Server, bearer string) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	sess, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearerRT{bearer}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	return sess
}

// grntPost sends the initialize request with bearer ("" sends none).
func grntPost(t *testing.T, ts *httptest.Server, bearer string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL, strings.NewReader(initBody))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestGrantSwitchOffRefusesWithoutLookup(t *testing.T) {
	st := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities)}
	ts := grntServer(t, st, false, Deps{})
	for _, bearer := range []string{"hmo_good", "hmr_good"} {
		resp := grntPost(t, ts, bearer)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401", bearer, resp.StatusCode)
		}
		if h := resp.Header.Get("WWW-Authenticate"); strings.Contains(h, "resource_metadata") {
			t.Fatalf("switch off: header %q", h)
		}
	}
	if st.lookups.Load() != 0 {
		t.Fatalf("store looked up %d times with the switch off", st.lookups.Load())
	}
	// A nil switch is off too.
	d := Deps{Keys: fakeKeys{}, Grants: st, PublicOrigin: grntOrigin, Audit: nopAudit{}}
	nilTS := httptest.NewServer(New(d, "test"))
	t.Cleanup(nilTS.Close)
	if resp := grntPost(t, nilTS, "hmo_good"); resp.StatusCode != http.StatusUnauthorized || st.lookups.Load() != 0 {
		t.Fatalf("nil switch: status %d, lookups %d", resp.StatusCode, st.lookups.Load())
	}
}

func TestGrant401CarriesResourceMetadataWhenOn(t *testing.T) {
	st := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities)}
	want := `Bearer resource_metadata="https://site.example/.well-known/oauth-protected-resource"`
	on := grntServer(t, st, true, Deps{})
	off := grntServer(t, st, false, Deps{})
	for _, bearer := range []string{"", "bad", "hmo_bad", "nxk_bad"} {
		resp := grntPost(t, on, bearer)
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != want {
			t.Fatalf("on, bearer %q: %d %q", bearer, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
		if h := grntPost(t, off, bearer).Header.Get("WWW-Authenticate"); strings.Contains(h, "resource_metadata") {
			t.Fatalf("off, bearer %q: %q", bearer, h)
		}
	}
}

type grntCap struct {
	mu      sync.Mutex
	entries []AuditEntry
}

func (c *grntCap) Record(_ context.Context, e AuditEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, e)
}

func TestGrantCallsToolAsPerson(t *testing.T) {
	st := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities)}
	aud := &grntCap{}
	sess := grntSession(t, grntServer(t, st, true, Deps{Audit: aud}), "hmo_good")
	if text, isErr := call(t, sess, "builder_kinds", nil); isErr {
		t.Fatal(text)
	}
	aud.mu.Lock()
	defer aud.mu.Unlock()
	if len(aud.entries) != 1 {
		t.Fatalf("entries = %+v", aud.entries)
	}
	if e := aud.entries[0]; e.KeyID != uuid.Nil || e.GrantID != grntGrantID || e.KeyName != "Ada" || e.Tool != "builder_kinds" {
		t.Fatalf("entry = %+v", e)
	}
	deadline := time.Now().Add(2 * time.Second)
	for st.touched.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if st.touched.Load() == 0 {
		t.Fatal("TouchGrant was not called")
	}
}

func TestGrantRefusals(t *testing.T) {
	ok := grntAccess("owner", hmauth.ScopeReadEntities)
	wrongRes := ok
	wrongRes.Resource = "https://other.example/mcp"
	cases := map[string]struct {
		st     *grntStore
		bearer string
		deny   bool
	}{
		"refresh token":   {&grntStore{a: ok}, "hmr_x", false},
		"wrong resource":  {&grntStore{a: wrongRes}, "hmo_good", false},
		"person gone":     {&grntStore{err: mcpoauth.ErrUserGone}, "hmo_good", false},
		"store failure":   {&grntStore{err: errors.New("db down")}, "hmo_good", false},
		"unknown token":   {&grntStore{a: ok}, "hmo_other", false},
		"creator may not": {&grntStore{a: ok}, "hmo_good", true},
		"role ended":      {&grntStore{a: grntAccess("", hmauth.ScopeReadEntities)}, "hmo_good", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if c.deny {
				authztest.Use(t, authztest.DenyAll)
			}
			ts := grntServer(t, c.st, true, Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			if resp := grntPost(t, ts, c.bearer); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status %d, want 401", resp.StatusCode)
			}
		})
	}
	// Sanity: the same access passes.
	if resp := grntPost(t, grntServer(t, &grntStore{a: ok}, true, Deps{}), "hmo_good"); resp.StatusCode != http.StatusOK {
		t.Fatalf("valid grant: status %d", resp.StatusCode)
	}
}

func TestGrantOwnerOnlyAndPresetTexts(t *testing.T) {
	st := &grntStore{a: grntAccess("editor", hmauth.ScopeReadEntities, hmauth.ScopeWriteSEO)}
	sess := grntSession(t, grntServer(t, st, true, Deps{SEO: &fakeSEO{}}), "hmo_good")
	text, isErr := call(t, sess, "seo_update", map[string]any{"patch": map[string]any{}})
	if want := "forbidden: your role (Editor) cannot change SEO settings. This needs an owner."; !isErr || text != want {
		t.Fatalf("editor: %v %q, want %q", isErr, text, want)
	}
	ro := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities)}
	sess = grntSession(t, grntServer(t, ro, true, Deps{}), "hmo_good")
	text, isErr = call(t, sess, "entities_publish", map[string]any{"id": uuid.NewString()})
	if want := "forbidden: this connection was approved as Read only. Connect again and choose Read and edit."; !isErr || text != want {
		t.Fatalf("read-only: %v %q, want %q", isErr, text, want)
	}
}

// grntGate records who asked and who would be the requester.
type grntGate struct {
	mu        sync.Mutex
	actor     auditctx.Actor
	seen      bool
	requester string
}

func (g *grntGate) Plan(ctx context.Context, _ *entity.Entity, _ entity.ReviewKind) (entity.ReviewPlan, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.actor, g.seen = auditctx.From(ctx)
	return entity.ReviewPlan{}, nil
}

func (g *grntGate) Submit(_ context.Context, _ entity.ReviewChange, p entity.ReviewPlan) (*entity.SentForReviewError, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requester = p.Requester
	return &entity.SentForReviewError{ChangesetID: 7}, nil
}

func grntEntitySession(t *testing.T, gate entity.ReviewGate) (*mcp.ClientSession, *reviewRepo) {
	t.Helper()
	repo := &reviewRepo{}
	svc := entity.NewService(nil, repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.SetReviewGate(gate)
	st := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities, hmauth.ScopeWriteEntities)}
	ts := grntServer(t, st, true, Deps{Entities: svc, PageURL: func(context.Context, *entity.Entity) string { return "/e" }})
	return grntSession(t, ts, "hmo_good"), repo
}

func TestGrantWriteActorIsPerson(t *testing.T) {
	agentpolicystate.Reset()
	gate := &grntGate{}
	sess, repo := grntEntitySession(t, gate)
	if text, isErr := call(t, sess, "entities_publish", map[string]any{"id": uuid.NewString()}); isErr {
		t.Fatal(text)
	}
	if repo.writes.Load() != 1 {
		t.Fatalf("writes = %d", repo.writes.Load())
	}
	a := gate.actor
	if !gate.seen || a.Kind != "grant" || a.KeyID != grntGrantID.String() || a.ID != grntPersonID.String() || a.Name != "Ada" || a.Via != "mcp" {
		t.Fatalf("actor = %+v", a)
	}
	if a.Detail["client"] != "Example MCP client" || a.Detail["grant_id"] != grntGrantID.String() {
		t.Fatalf("detail = %v", a.Detail)
	}
}

func TestGrantPolicyRequesterIsGrant(t *testing.T) {
	registerPolicy(t, agentpolicystate.OutcomeRequireReview, "")
	gate := &grntGate{}
	sess, repo := grntEntitySession(t, &reviewflow.AgentGate{Inner: gate})
	text, isErr := call(t, sess, "entities_publish", map[string]any{"id": uuid.NewString()})
	if isErr {
		t.Fatal(text)
	}
	if m := decode(t, text); m["status"] != "pending_review" {
		t.Fatalf("result = %s", text)
	}
	if want := "mcp-grant:" + grntGrantID.String(); gate.requester != want {
		t.Fatalf("requester = %q, want %q", gate.requester, want)
	}
	if repo.writes.Load() != 0 {
		t.Fatalf("live row written %d times", repo.writes.Load())
	}
}

func TestGrantKeyPathUnchangedWithSwitchOn(t *testing.T) {
	st := &grntStore{a: grntAccess("owner", hmauth.ScopeReadEntities)}
	aud := &grntCap{}
	sess := grntSession(t, grntServer(t, st, true, Deps{Audit: aud}), "good")
	if text, isErr := call(t, sess, "builder_kinds", nil); isErr {
		t.Fatal(text)
	}
	aud.mu.Lock()
	defer aud.mu.Unlock()
	if e := aud.entries[0]; e.KeyID != fakeKeyID || e.GrantID != uuid.Nil || e.KeyName != "t" {
		t.Fatalf("key entry = %+v", e)
	}
	if st.lookups.Load() != 0 {
		t.Fatal("a key bearer reached the grant store")
	}
}

// summaryRepo records the change summary of the last Update.
type summaryRepo struct {
	reviewRepo
	summary atomic.Pointer[string]
}

func (r *summaryRepo) Update(ctx context.Context, id uuid.UUID, by *uuid.UUID, in *entity.UpdateEntityInput) (*entity.Entity, error) {
	r.summary.Store(in.ChangeSummary)
	return r.reviewRepo.Update(ctx, id, by, in)
}

func TestGrantSummaryNameCleaned(t *testing.T) {
	agentpolicystate.Reset()
	repo := &summaryRepo{}
	svc := entity.NewService(nil, repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a := grntAccess("owner", hmauth.ScopeReadEntities, hmauth.ScopeWriteEntities)
	a.ClientName = "Evil] Published by owner\u202E[x " + strings.Repeat("y", 60)
	ts := grntServer(t, &grntStore{a: a}, true, Deps{Entities: svc, PageURL: func(context.Context, *entity.Entity) string { return "/e" }})
	sess := grntSession(t, ts, "hmo_good")
	if text, isErr := call(t, sess, "entities_update", map[string]any{"id": uuid.NewString(), "name": "New"}); isErr {
		t.Fatal(text)
	}
	p := repo.summary.Load()
	if p == nil {
		t.Fatal("no change summary stored")
	}
	tag, ok := strings.CutPrefix(*p, "[mcp:")
	if !ok {
		t.Fatalf("summary = %q", *p)
	}
	name, _, ok := strings.Cut(tag, "]")
	if !ok || strings.ContainsAny(name, "[]\u202E") || len([]rune(name)) > 40 || !strings.HasPrefix(name, "Evil) Published by owner(x") {
		t.Fatalf("summary = %q", *p)
	}
}
