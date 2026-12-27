package mcpserver

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/authz"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/mcpoauth"
)

// grantRoleRepo adds GetVersion (restore) to statusRepo; the version carries the stored attributes.
type grantRoleRepo struct{ statusRepo }

func (r grantRoleRepo) GetVersion(_ context.Context, id uuid.UUID, v int) (*entity.EntityVersion, error) {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return &entity.EntityVersion{EntityID: id, Version: v, Attributes: r.st.ents[id].Attributes}, nil
}

// grantRig serves the real entity service over memStore to a sign-in connection
// of a person with role, holding every preset scope unless scopes say otherwise.
type grantRig struct {
	st   *memStore
	sess *mcp.ClientSession
}

func newGrantRig(t *testing.T, role string, gate entity.ReviewGate, scopes ...hmauth.APIKeyScope) *grantRig {
	t.Helper()
	if len(scopes) == 0 {
		scopes = slices.Clone(mcpoauth.PresetReadWrite)
	}
	st := newMemStore()
	svc := entity.NewService(nil, grantRoleRepo{statusRepo{memRepo{st: st}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if gate != nil {
		svc.SetReviewGate(gate)
	}
	d := Deps{Entities: svc, PageURL: func(context.Context, *entity.Entity) string { return "/p" }, SEO: &fakeSEO{}}
	sess := grntSession(t, grntServer(t, &grntStore{a: grntAccess(role, scopes...)}, true, d), "hmo_good")
	return &grantRig{st: st, sess: sess}
}

func (r *grantRig) add(slug string, builtin bool, status entity.EntityStatus, attrs string, creator *uuid.UUID) *entity.Entity {
	sc := r.st.schema(slug, builtin, `{}`)
	e := r.st.add(sc, status, attrs)
	e.Schema = sc
	e.CreatedBy = creator
	return e
}

func (r *grantRig) page(status entity.EntityStatus, creator *uuid.UUID) *entity.Entity {
	return r.add("page", true, status, `{"page_doc":`+heroDoc+`}`, creator)
}

// person is a person row; its status follows the public attribute.
func (r *grantRig) person(public bool) *entity.Entity {
	status, attrs := entity.StatusDraft, `{"public":false}`
	if public {
		status, attrs = entity.StatusPublished, `{"public":true}`
	}
	return r.add("person", true, status, attrs, &grntPersonID)
}

// block is a reusable block of the person, a draft.
func (r *grantRig) block() *entity.Entity {
	return r.add("block", true, entity.StatusDraft, `{"page_doc":`+heroDoc+`}`, &grntPersonID)
}

func (r *grantRig) call(t *testing.T, tool string, args map[string]any) (string, bool) {
	t.Helper()
	return call(t, r.sess, tool, args)
}

func (r *grantRig) update(t *testing.T, e *entity.Entity) (string, bool) {
	t.Helper()
	return r.call(t, "entities_update", map[string]any{"id": e.ID.String(), "name": "New name",
		"attributes": map[string]any{"page_doc": jsontext.Value(heroDoc), "meta_title": "T"}})
}

func (r *grantRig) apply(t *testing.T, e *entity.Entity) (string, bool) {
	t.Helper()
	return r.call(t, "builder_apply_ops", map[string]any{"entity_id": e.ID.String(), "version": e.Version, "ops": []map[string]any{
		{"op": "setProp", "id": "h", "key": "text", "value": "Changed"}}})
}

func (r *grantRig) writes() int {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return len(r.st.updates) + len(r.st.statusLog)
}

func (r *grantRig) status(e *entity.Entity) entity.EntityStatus {
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return r.st.ents[e.ID].Status
}

var roleLabels = map[string]string{"owner": "Owner", "editor": "Editor", "author": "Author",
	"contributor": "Contributor", "reviewer": "Reviewer", "read-only": "Read-only"}

func wantRefused(t *testing.T, text string, isErr bool, want string) {
	t.Helper()
	if !isErr || text != want {
		t.Fatalf("got %v %q, want refusal %q", isErr, text, want)
	}
}

func wantOK(t *testing.T, text string, isErr bool) {
	t.Helper()
	if isErr {
		t.Fatalf("refused: %s", text)
	}
}

func wantPending(t *testing.T, r *grantRig, text string, isErr bool) {
	t.Helper()
	wantOK(t, text, isErr)
	if m := decode(t, text); m["status"] != "pending_review" {
		t.Fatalf("result = %s", text)
	}
	if n := r.writes(); n != 0 {
		t.Fatalf("the live row was written %d times", n)
	}
}

func noReview(role string) string {
	return "forbidden: your role (" + roleLabels[role] + ") cannot change live content directly, and no review step holds this change. Ask an editor."
}

func TestGrantRolePublish(t *testing.T) {
	const askToPublish = "Ask an editor or reviewer to publish it."
	for _, role := range []string{"owner", "editor", "reviewer", "author", "contributor", "read-only"} {
		t.Run(role, func(t *testing.T) {
			r := newGrantRig(t, role, nil)
			e := r.page(entity.StatusDraft, &grntPersonID)
			text, isErr := r.call(t, "entities_publish", map[string]any{"id": e.ID.String()})
			switch role {
			case "owner", "editor", "reviewer":
				wantOK(t, text, isErr)
				if r.status(e) != entity.StatusPublished {
					t.Fatalf("status = %s", r.status(e))
				}
				return
			case "author":
				wantRefused(t, text, isErr, "forbidden: your role (Author) cannot publish through an MCP client. Publish it in the admin, or ask an editor.")
			default:
				wantRefused(t, text, isErr, "forbidden: your role ("+roleLabels[role]+") cannot publish. "+askToPublish)
			}
			if r.status(e) != entity.StatusDraft || r.writes() != 0 {
				t.Fatalf("status = %s, writes = %d", r.status(e), r.writes())
			}
		})
	}
}

func TestGrantRoleHeldPublishIsStaged(t *testing.T) {
	for _, role := range []string{"author", "contributor"} {
		t.Run(role, func(t *testing.T) {
			r := newGrantRig(t, role, fakeGate{held: true})
			e := r.page(entity.StatusDraft, &grntPersonID)
			text, isErr := r.call(t, "entities_publish", map[string]any{"id": e.ID.String()})
			wantPending(t, r, text, isErr)
		})
	}
}

func TestGrantRoleUnpublish(t *testing.T) {
	r := newGrantRig(t, "author", nil)
	e := r.page(entity.StatusPublished, &grntPersonID)
	text, isErr := r.call(t, "entities_unpublish", map[string]any{"id": e.ID.String()})
	wantRefused(t, text, isErr, "forbidden: your role (Author) cannot unpublish through an MCP client. Unpublish it in the admin, or ask an editor.")
	if r.status(e) != entity.StatusPublished {
		t.Fatalf("status = %s", r.status(e))
	}

	r = newGrantRig(t, "editor", nil)
	e = r.page(entity.StatusPublished, &grntPersonID)
	text, isErr = r.call(t, "entities_unpublish", map[string]any{"id": e.ID.String()})
	wantOK(t, text, isErr)
	if r.status(e) != entity.StatusDraft {
		t.Fatalf("status = %s", r.status(e))
	}
}

func TestGrantRoleUpdateDrafts(t *testing.T) {
	other := uuid.New()
	for _, role := range []string{"author", "contributor"} {
		t.Run(role, func(t *testing.T) {
			r := newGrantRig(t, role, nil)
			own, theirs := r.page(entity.StatusDraft, &grntPersonID), r.page(entity.StatusDraft, &other)
			text, isErr := r.update(t, own)
			wantOK(t, text, isErr)
			text, isErr = r.update(t, theirs)
			wantRefused(t, text, isErr, "forbidden: your role ("+roleLabels[role]+") cannot change this entry. Ask an editor.")
		})
	}
}

func TestGrantRoleLiveWrites(t *testing.T) {
	for _, role := range []string{"author", "contributor"} {
		t.Run(role+"/update unheld", func(t *testing.T) {
			r := newGrantRig(t, role, nil)
			e := r.page(entity.StatusPublished, &grntPersonID)
			text, isErr := r.update(t, e)
			wantRefused(t, text, isErr, noReview(role))
			if n := r.writes(); n != 0 {
				t.Fatalf("writes = %d", n)
			}
		})
		t.Run(role+"/update held", func(t *testing.T) {
			r := newGrantRig(t, role, fakeGate{held: true})
			text, isErr := r.update(t, r.page(entity.StatusPublished, &grntPersonID))
			wantPending(t, r, text, isErr)
		})
		t.Run(role+"/restore unheld", func(t *testing.T) {
			r := newGrantRig(t, role, nil)
			e := r.page(entity.StatusPublished, &grntPersonID)
			text, isErr := r.call(t, "entities_restore", map[string]any{"id": e.ID.String(), "version": 1})
			wantRefused(t, text, isErr, noReview(role))
			if n := r.writes(); n != 0 {
				t.Fatalf("writes = %d", n)
			}
		})
		t.Run(role+"/restore held", func(t *testing.T) {
			r := newGrantRig(t, role, fakeGate{held: true})
			e := r.page(entity.StatusPublished, &grntPersonID)
			text, isErr := r.call(t, "entities_restore", map[string]any{"id": e.ID.String(), "version": 1})
			wantPending(t, r, text, isErr)
		})
	}
	t.Run("author/builder unheld", func(t *testing.T) {
		r := newGrantRig(t, "author", nil)
		text, isErr := r.apply(t, r.page(entity.StatusPublished, &grntPersonID))
		wantRefused(t, text, isErr, noReview("author"))
		if n := r.writes(); n != 0 {
			t.Fatalf("writes = %d", n)
		}
	})
}

func TestGrantRolePerson(t *testing.T) {
	r := newGrantRig(t, "author", nil)
	toLive := r.person(false)
	text, isErr := r.call(t, "entities_update", map[string]any{"id": toLive.ID.String(), "attributes": map[string]any{"public": true}})
	wantRefused(t, text, isErr, "forbidden: your role (Author) cannot publish through an MCP client. Publish it in the admin, or ask an editor.")

	live := r.person(true)
	text, isErr = r.call(t, "entities_update", map[string]any{"id": live.ID.String(), "name": "New name", "attributes": map[string]any{"public": true}})
	wantRefused(t, text, isErr, noReview("author"))

	hidden := r.person(false)
	text, isErr = r.call(t, "entities_update", map[string]any{"id": hidden.ID.String(), "name": "New name", "attributes": map[string]any{"public": false}})
	wantOK(t, text, isErr)
}

func TestGrantRoleBlock(t *testing.T) {
	r := newGrantRig(t, "author", nil)
	b := r.block()
	text, isErr := r.update(t, b)
	wantRefused(t, text, isErr, noReview("author"))
	text, isErr = r.apply(t, b)
	wantRefused(t, text, isErr, noReview("author"))
	if n := r.writes(); n != 0 {
		t.Fatalf("writes = %d", n)
	}
}

func TestGrantRefusalWording(t *testing.T) {
	scope := func(role string, tool string, args map[string]any, scopes ...hmauth.APIKeyScope) (string, bool) {
		r := newGrantRig(t, role, nil, scopes...)
		return r.call(t, tool, args)
	}
	id := map[string]any{"id": uuid.NewString()}

	text, isErr := scope("editor", "seo_update", map[string]any{"patch": map[string]any{}}, hmauth.ScopeReadEntities, hmauth.ScopeWriteSEO)
	wantRefused(t, text, isErr, "forbidden: your role (Editor) cannot change SEO settings. This needs an owner.")

	text, isErr = scope("owner", "entities_publish", id, hmauth.ScopeReadEntities)
	wantRefused(t, text, isErr, "forbidden: this connection was approved as Read only. Connect again and choose Read and edit.")

	text, isErr = scope("author", "analytics_traffic", map[string]any{}, hmauth.ScopeReadReports)
	wantRefused(t, text, isErr, "forbidden: connections made by signing in cannot read analytics. Use an API key created by an owner.")

	text, isErr = scope("read-only", "entities_create", map[string]any{"schema": "page", "name": "N"})
	wantRefused(t, text, isErr, "forbidden: your role (Read-only) cannot create entries. Ask an editor.")

	text, isErr = scope("read-only", "media_upload", map[string]any{"filename": "a.png", "data_base64": "AA=="})
	wantRefused(t, text, isErr, "forbidden: your role (Read-only) cannot upload media. Ask an editor.")
}

// A failing review-decide question limits: the editor's publish is refused as
// the limit, never allowed.
func TestGrantLimitFailsClosed(t *testing.T) {
	authztest.Use(t, authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		if a == authz.ActionEntityReviewDecide {
			return false, context.DeadlineExceeded
		}
		return authz.Default().Can(ctx, s, a, o)
	}))
	r := newGrantRig(t, "editor", nil)
	e := r.page(entity.StatusDraft, &grntPersonID)
	text, isErr := r.call(t, "entities_publish", map[string]any{"id": e.ID.String()})
	wantRefused(t, text, isErr, "forbidden: your role (Editor) cannot publish through an MCP client. Publish it in the admin, or ask an editor.")
	if r.status(e) != entity.StatusDraft {
		t.Fatalf("status = %s", r.status(e))
	}
}

func TestGrantToolsListUnfiltered(t *testing.T) {
	names := func(role string) []string {
		res, err := newGrantRig(t, role, nil).sess.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tl := range res.Tools {
			out = append(out, tl.Name)
		}
		slices.Sort(out)
		return out
	}
	want := names("owner")
	if len(want) == 0 {
		t.Fatal("no tools listed")
	}
	for _, role := range []string{"editor", "reviewer", "author", "contributor", "read-only"} {
		if got := names(role); !slices.Equal(got, want) {
			t.Errorf("%s lists %s, owner lists %s", role, strings.Join(got, ","), strings.Join(want, ","))
		}
	}
}
