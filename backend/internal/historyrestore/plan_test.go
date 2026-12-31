package historyrestore

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
)

var (
	t0   = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t1   = t0.Add(time.Hour)
	t2   = t1.Add(time.Hour)
	user = uuid.New()
)

// fakeHistory serves versions valid in [from, to); a zero to is open.
type fakeHistory struct{ rows []fakeRow }

type fakeRow struct {
	kind     history.Kind
	object   string
	menuID   string
	from, to time.Time
	snap     string
}

func (f *fakeHistory) add(kind history.Kind, object string, from, to time.Time, snap string) {
	f.rows = append(f.rows, fakeRow{kind: kind, object: object, from: from, to: to, snap: snap})
}

func (f *fakeHistory) addItem(object, menuID string, from, to time.Time, snap string) {
	f.rows = append(f.rows, fakeRow{kind: history.KindMenuItem, object: object, menuID: menuID, from: from, to: to, snap: snap})
}

func (r fakeRow) valid(at time.Time) bool {
	return !r.from.After(at) && (r.to.IsZero() || r.to.After(at))
}

func (r fakeRow) version() history.Version {
	return history.Version{Kind: r.kind, ObjectID: r.object, Snapshot: jsontext.Value(r.snap)}
}

func (f *fakeHistory) AsOf(_ context.Context, k history.Kind, id string, at time.Time) (*history.Version, error) {
	for _, r := range f.rows {
		if r.kind == k && r.object == id && r.valid(at) {
			v := r.version()
			return &v, nil
		}
	}
	return nil, history.ErrNotFound
}

func (f *fakeHistory) ChildrenAsOf(_ context.Context, menuID string, at time.Time) ([]history.Version, error) {
	var out []history.Version
	for _, r := range f.rows {
		if r.kind == history.KindMenuItem && r.menuID == menuID && r.valid(at) {
			out = append(out, r.version())
		}
	}
	return out, nil
}

func (f *fakeHistory) Since(context.Context, history.Kind, string, time.Time, bool) ([]history.Edit, error) {
	return nil, nil
}

func (f *fakeHistory) Start(context.Context, history.Kind) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

type fakeEngine struct{ published changeset.Result }

func (fakeEngine) LiveToken(_ context.Context, k changeset.Kind, id string) (string, error) {
	return "tok:" + string(k) + ":" + id, nil
}

func (fakeEngine) BeginEdit(context.Context, changeset.EditOptions) (int64, error) { return 1, nil }
func (fakeEngine) Stage(context.Context, int64, changeset.Item) error              { return nil }
func (f fakeEngine) PublishWhole(context.Context, int64, changeset.BranchItemCheck, string) (changeset.Result, error) {
	return f.published, nil
}
func (fakeEngine) Discard(context.Context, int64) error { return nil }

type fakeTheme struct {
	active   string
	problems []string
}

func (f fakeTheme) Active(context.Context) (string, error) { return f.active, nil }
func (f fakeTheme) Validate(context.Context, string, jsontext.Value) ([]string, error) {
	return f.problems, nil
}

type fakeEntities map[uuid.UUID]bool

func (f fakeEntities) Exists(_ context.Context, id uuid.UUID) (bool, error) { return f[id], nil }

func newService(h *fakeHistory) *Service {
	return &Service{History: h, Engine: fakeEngine{}, Theme: fakeTheme{active: "aurora"}, Entities: fakeEntities{}}
}

func preview(t *testing.T, s *Service, k history.Kind, object string, at time.Time) *Preview {
	t.Helper()
	p, err := s.Preview(context.Background(), Target{Kind: k, Object: object, At: at}, user)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	return p
}

func menuItemSnapshot(id, parent uuid.UUID, label string, position int, entity *uuid.UUID) string {
	p, e := "null", "null"
	if parent != uuid.Nil {
		p = `"` + parent.String() + `"`
	}
	link := "custom"
	if entity != nil {
		e, link = `"`+entity.String()+`"`, "entity"
	}
	return fmt.Sprintf(`{"id":%q,"menu_id":"m1","parent_id":%s,"label":%q,"link_type":%q,"entity_id":%s,"position":%d,"open_in_new_tab":false,"attrs":{}}`,
		id, p, label, link, e, position)
}

func menuPayloadOf(t *testing.T, it Item) changeset.MenuPayload {
	t.Helper()
	var p changeset.MenuPayload
	if err := jsonx.Unmarshal(it.CS.Payload, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanMenu(t *testing.T) {
	home, docs, gone, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	missing, present := uuid.New(), uuid.New()
	h := &fakeHistory{}
	h.add(history.KindMenu, "m1", t0, t1, `{"id":"m1","name":"Main","slug":"main"}`)
	h.add(history.KindMenu, "m1", t1, time.Time{}, `{"id":"m1","name":"Main v2","slug":"main"}`)
	// Added out of order on purpose: the child comes before its parent, positions are swapped.
	h.addItem(sub.String(), "m1", t0, time.Time{}, menuItemSnapshot(sub, docs, "Sub", 0, nil))
	h.addItem(docs.String(), "m1", t0, time.Time{}, menuItemSnapshot(docs, uuid.Nil, "Docs", 1, nil))
	h.addItem(home.String(), "m1", t0, time.Time{}, menuItemSnapshot(home, uuid.Nil, "Home", 0, &present))
	h.addItem(gone.String(), "m1", t0, time.Time{}, menuItemSnapshot(gone, uuid.Nil, "Old page", 2, &missing))
	h.addItem(uuid.NewString(), "m1", t1, time.Time{}, menuItemSnapshot(uuid.New(), uuid.Nil, "Added later", 3, nil))
	s := newService(h)
	s.Entities = fakeEntities{present: true}

	p := preview(t, s, history.KindMenu, "m1", t0)
	if len(p.Items) != 1 || p.Items[0].Key != "menu" || p.Items[0].CS.Kind != changeset.KindMenu {
		t.Fatalf("items = %+v", p.Items)
	}
	if p.Items[0].Token != "tok:menu:m1" {
		t.Errorf("token = %q", p.Items[0].Token)
	}
	got := menuPayloadOf(t, p.Items[0])
	if got.Name != "Main" || got.Slug != "main" {
		t.Errorf("payload = %+v", got)
	}
	var labels []string
	for _, it := range got.Items {
		labels = append(labels, it.Label)
	}
	if want := []string{"Home", "Docs", "Sub"}; !slices.Equal(labels, want) {
		t.Errorf("labels = %v, want %v", labels, want)
	}
	if got.Items[2].Parent != 1 || got.Items[0].Parent != -1 || got.Items[1].Parent != -1 {
		t.Errorf("parents = %d %d %d", got.Items[0].Parent, got.Items[1].Parent, got.Items[2].Parent)
	}
	if !slices.Equal(p.LeftOut, []string{"Old page"}) {
		t.Errorf("LeftOut = %v", p.LeftOut)
	}
	if p.Basis == "" {
		t.Error("no basis")
	}
}

func TestPlanMenuItemTargetsItsMenu(t *testing.T) {
	item := uuid.New()
	h := &fakeHistory{}
	h.add(history.KindMenu, "m1", t0, t1, `{"name":"Main","slug":"main"}`)
	h.add(history.KindMenu, "m1", t1, time.Time{}, `{"name":"Main","slug":"main2"}`)
	h.addItem(item.String(), "m1", t0, time.Time{}, menuItemSnapshot(item, uuid.Nil, "Home", 0, nil))
	p := preview(t, newService(h), history.KindMenuItem, item.String(), t0)
	if p.Target.Kind != history.KindMenu || p.Target.Object != "m1" {
		t.Errorf("target = %+v", p.Target)
	}
}

func TestPlanMenuSame(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindMenu, "m1", t0, time.Time{}, `{"name":"Main","slug":"main"}`)
	_, err := newService(h).Preview(context.Background(), Target{Kind: history.KindMenu, Object: "m1", At: t0}, user)
	if err != ErrNothing {
		t.Errorf("err = %v, want ErrNothing", err)
	}
}

func TestPlanMenuGone(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindMenu, "m1", t0, t1, `{"name":"Main","slug":"main"}`)
	if p := preview(t, newService(h), history.KindMenu, "m1", t0); p.Blocked != BlockedGone {
		t.Errorf("Blocked = %q", p.Blocked)
	}
}

func TestPlanTerm(t *testing.T) {
	parent := uuid.New()
	h := &fakeHistory{}
	h.add(history.KindTerm, "t1", t0, t1, fmt.Sprintf(`{"kind":"tag","slug":"a","name":"A","description":"","parent_id":%q,"locale":"","seo":{},"sort_order":1}`, parent))
	h.add(history.KindTerm, "t1", t1, time.Time{}, `{"kind":"tag","slug":"a","name":"A2","description":"","parent_id":null,"locale":"","seo":{},"sort_order":2}`)
	p := preview(t, newService(h), history.KindTerm, "t1", t0)
	if len(p.Items) != 1 || p.Items[0].CS.Kind != changeset.KindTerm {
		t.Fatalf("items = %+v", p.Items)
	}
	var tp changeset.TermPayload
	if err := jsonx.Unmarshal(p.Items[0].CS.Payload, &tp); err != nil {
		t.Fatal(err)
	}
	if tp.Name != "A" || tp.ParentID != nil {
		t.Errorf("payload = %+v", tp)
	}
	if !slices.Equal(p.LeftOut, []string{"parent term"}) || !slices.Equal(p.NotRestored, []string{"sort order"}) {
		t.Errorf("LeftOut = %v, NotRestored = %v", p.LeftOut, p.NotRestored)
	}
}

func TestPlanRedirect(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindRedirect, "r1", t0, t1, `{"source_path":"/a","target_url":"/b","status_code":301,"is_active":true}`)
	h.add(history.KindRedirect, "r1", t1, time.Time{}, `{"source_path":"/a","target_url":"/c","status_code":302,"is_active":false}`)
	p := preview(t, newService(h), history.KindRedirect, "r1", t0)
	var rp changeset.RedirectPayload
	if err := jsonx.Unmarshal(p.Items[0].CS.Payload, &rp); err != nil {
		t.Fatal(err)
	}
	if rp.Target != "/b" || rp.Status != 301 || p.Items[0].CS.Kind != changeset.KindRedirect {
		t.Errorf("payload = %+v", rp)
	}
	if !slices.Equal(p.NotRestored, []string{"switched on or off"}) {
		t.Errorf("NotRestored = %v", p.NotRestored)
	}
}

func TestPlanSite(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindSiteConfig, "site", t0, t1, `{"company_name":"Old","tagline":"same","timezone":"UTC","theme_extra":{}}`)
	h.add(history.KindSiteConfig, "site", t1, time.Time{}, `{"company_name":"New","tagline":"same","timezone":"Europe/Paris","theme_extra":{}}`)
	p := preview(t, newService(h), history.KindSiteConfig, "site", t0)
	if len(p.Items) != 1 || p.Items[0].Key != "company_name" || p.Items[0].CS.Kind != changeset.KindSiteSettings ||
		p.Items[0].CS.TargetID != "site:company_name" {
		t.Fatalf("items = %+v", p.Items)
	}
	if !slices.Equal(p.NotRestored, []string{"timezone"}) {
		t.Errorf("NotRestored = %v", p.NotRestored)
	}
}

func TestPlanSiteKeys(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindSiteConfig, "site", t0, t1, `{"company_name":"Old","tagline":"Old","timezone":"UTC","theme_extra":{}}`)
	h.add(history.KindSiteConfig, "site", t1, time.Time{}, `{"company_name":"New","tagline":"New","timezone":"UTC","theme_extra":{}}`)
	s := newService(h)
	all := preview(t, s, history.KindSiteConfig, "site", t0)
	if len(all.Items) != 2 {
		t.Fatalf("nil Keys items = %+v, want two", all.Items)
	}
	p, err := s.Preview(context.Background(), Target{Kind: history.KindSiteConfig, Object: "site", At: t0, Keys: []string{"tagline"}}, user)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(p.Items) != 1 || p.Items[0].Key != "tagline" {
		t.Errorf("Keys=[tagline] items = %+v, want only tagline", p.Items)
	}
}

func TestPlanTheme(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindThemeSettings, "aurora", t0, t1, `{"theme":"aurora","settings":{"accent":"red","title":"x"}}`)
	h.add(history.KindThemeSettings, "aurora", t1, time.Time{}, `{"theme":"aurora","settings":{"accent":"blue","title":"x","extra":1}}`)
	h.add(history.KindThemeSettings, "other", t0, time.Time{}, `{"theme":"other","settings":{}}`)

	s := newService(h)
	p := preview(t, s, history.KindThemeSettings, "aurora", t0)
	var keys []string
	for _, it := range p.Items {
		keys = append(keys, it.Key)
	}
	if !slices.Equal(keys, []string{"accent", "extra"}) {
		t.Fatalf("keys = %v", keys)
	}
	if p.Items[0].CS.Op != changeset.OpUpsert || p.Items[1].CS.Op != changeset.OpDelete || p.Items[0].CS.TargetID != "aurora:accent" {
		t.Errorf("items = %+v %+v", p.Items[0].CS, p.Items[1].CS)
	}

	if p := preview(t, s, history.KindThemeSettings, "other", t0); p.Blocked != BlockedThemeInactive {
		t.Errorf("inactive: Blocked = %q", p.Blocked)
	}

	s.Theme = fakeTheme{active: "aurora", problems: []string{"accent: not a colour"}}
	p = preview(t, s, history.KindThemeSettings, "aurora", t0)
	if p.Blocked != BlockedInvalid || !slices.Equal(p.Invalid, []string{"accent: not a colour"}) || len(p.Items) != 0 {
		t.Errorf("invalid: %+v", p)
	}
}

func TestOrderMenuItemsParentIndex(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	items, _, err := orderMenuItems([]menuItemSnap{
		{ID: c, ParentID: &b, Label: "c"},
		{ID: b, ParentID: &a, Label: "b"},
		{ID: a, Label: "a"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var parents []int
	for _, it := range items {
		parents = append(parents, it.Parent)
	}
	if !slices.Equal(parents, []int{-1, 0, 1}) {
		t.Errorf("parents = %v", parents)
	}
}

func TestApplyInvalidThemeValue(t *testing.T) {
	h := &fakeHistory{}
	h.add(history.KindThemeSettings, "aurora", t0, t1, `{"theme":"aurora","settings":{"accent":"red"}}`)
	h.add(history.KindThemeSettings, "aurora", t1, time.Time{}, `{"theme":"aurora","settings":{"accent":"blue"}}`)
	s := newService(h)
	p := preview(t, s, history.KindThemeSettings, "aurora", t0)

	s.Engine = fakeEngine{published: changeset.Result{Conflicts: []changeset.ConflictItem{{Reason: changeset.ReasonInvalidValue}}}}
	if _, err := s.Apply(context.Background(), Request{Target: p.Target, Basis: p.Basis, User: user}); !errors.Is(err, ErrInvalidValue) {
		t.Errorf("invalid value: %v, want ErrInvalidValue, not a stale page", err)
	}
	s.Engine = fakeEngine{published: changeset.Result{Conflicts: []changeset.ConflictItem{{Reason: "the setting changed"}}}}
	if _, err := s.Apply(context.Background(), Request{Target: p.Target, Basis: p.Basis, User: user}); !errors.Is(err, ErrStale) {
		t.Errorf("other conflict: %v, want ErrStale", err)
	}
}
