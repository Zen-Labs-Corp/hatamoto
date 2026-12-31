package importundo

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
)

var (
	importAt = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	admin    = uuid.New()
)

// fakeStore is an in-memory Store.
type fakeStore struct {
	info     runInfo
	rows     []Row
	outcomes map[string]string
	finished string
	released string
	dropped  []uuid.UUID
	claimed  bool
}

func newFakeStore(state string, rows ...Row) *fakeStore {
	return &fakeStore{info: runInfo{id: uuid.New(), source: wpimport.SourceName, ref: "ref", status: wpimport.RunCompleted, state: state},
		rows: rows, outcomes: map[string]string{}}
}

func (f *fakeStore) Run(context.Context, uuid.UUID) (*runInfo, error) { i := f.info; return &i, nil }

func (f *fakeStore) Rows(context.Context, uuid.UUID) ([]Row, error) {
	var out []Row
	for _, r := range f.rows {
		if f.outcomes[r.Key()] != "undone" {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) Claim(context.Context, uuid.UUID) (string, bool, error) {
	if f.info.state != "ready" && f.info.state != "partial" {
		return "", false, nil
	}
	prev := f.info.state
	f.info.state, f.claimed = "undoing", true
	return prev, true, nil
}

func (f *fakeStore) Release(_ context.Context, _ uuid.UUID, state string) error {
	f.info.state, f.released = state, state
	return nil
}

func (f *fakeStore) SetOutcome(_ context.Context, _ uuid.UUID, kind, target, outcome string) error {
	f.outcomes[kind+":"+target] = outcome
	return nil
}

func (f *fakeStore) Finish(_ context.Context, _ uuid.UUID, state string, _ uuid.UUID) error {
	f.info.state, f.finished = state, state
	return nil
}

func (f *fakeStore) DropMap(_ context.Context, _ string, ids []uuid.UUID) error {
	f.dropped = append(f.dropped, ids...)
	return nil
}

// world is the set of fake services one test wires together.
type world struct {
	store     *fakeStore
	ents      map[uuid.UUID]*entity.Entity
	versions  map[string]bool // "id:version" kept
	media     map[uuid.UUID][]media.Usage
	terms     map[uuid.UUID]bool
	menus     map[uuid.UUID]bool
	locations map[string]uuid.UUID // menu location -> holder
	redirects map[uuid.UUID]bool
	edits     map[string][]history.Edit // "kind/object"
	active    string
	installed map[string]bool
	calls     []string
	failOn    string // a call that fails, e.g. "delete entity <id>"
	restoreAt []historyrestore.Target
}

func newWorld(state string, rows ...Row) *world {
	return &world{store: newFakeStore(state, rows...), ents: map[uuid.UUID]*entity.Entity{}, versions: map[string]bool{},
		media: map[uuid.UUID][]media.Usage{}, terms: map[uuid.UUID]bool{}, menus: map[uuid.UUID]bool{}, locations: map[string]uuid.UUID{}, redirects: map[uuid.UUID]bool{},
		edits: map[string][]history.Edit{}, installed: map[string]bool{}}
}

func (w *world) service() *Service {
	return &Service{Store: w.store, Entities: (*fakeEntities)(w), Media: (*fakeMedia)(w), Terms: (*fakeTerms)(w), Menus: (*fakeMenus)(w),
		Redirects: (*fakeRedirects)(w), History: (*fakeHistory)(w), Restore: (*fakeRestorer)(w), Themes: (*fakeThemes)(w)}
}

func (w *world) call(format string, a ...any) error {
	c := fmt.Sprintf(format, a...)
	w.calls = append(w.calls, c)
	if c == w.failOn {
		return errors.New("boom")
	}
	return nil
}

func (w *world) called(c string) bool { return slices.Contains(w.calls, c) }

type fakeEntities world

func (f *fakeEntities) GetEntity(_ context.Context, id uuid.UUID) (*entity.Entity, error) {
	if e, ok := f.ents[id]; ok {
		return e, nil
	}
	return nil, entity.ErrEntityNotFound
}

func (f *fakeEntities) DeleteEntity(_ context.Context, id uuid.UUID) error {
	if err := (*world)(f).call("delete entity %s", id); err != nil {
		return err
	}
	delete(f.ents, id)
	return nil
}

func (f *fakeEntities) RestoreVersionIf(_ context.Context, id uuid.UUID, _ *uuid.UUID, v int, _ *int, _ ...entity.RestoreOption) (*entity.Entity, error) {
	if err := (*world)(f).call("restore entity %s %d", id, v); err != nil {
		return nil, err
	}
	return f.ents[id], nil
}

func (f *fakeEntities) GetVersion(_ context.Context, id uuid.UUID, v int) (*entity.EntityVersion, error) {
	if f.versions[fmt.Sprintf("%s:%d", id, v)] {
		return &entity.EntityVersion{EntityID: id, Version: v}, nil
	}
	return nil, entity.ErrVersionNotFound
}

type fakeMedia world

func (f *fakeMedia) Get(_ context.Context, id uuid.UUID) (*media.Media, error) {
	if _, ok := f.media[id]; ok {
		return &media.Media{ID: id}, nil
	}
	return nil, media.ErrMediaNotFound
}

func (f *fakeMedia) Delete(_ context.Context, id uuid.UUID) error {
	if err := (*world)(f).call("delete media %s", id); err != nil {
		return err
	}
	delete(f.media, id)
	return nil
}

func (f *fakeMedia) Usage(_ context.Context, m *media.Media) ([]media.Usage, error) {
	return f.media[m.ID], nil
}

type fakeTerms world

func (f *fakeTerms) GetTerm(_ context.Context, id uuid.UUID) (*taxonomy.Term, error) {
	if f.terms[id] {
		return &taxonomy.Term{}, nil
	}
	return nil, taxonomy.ErrTermNotFound
}

func (f *fakeTerms) DeleteTerm(_ context.Context, id uuid.UUID) error {
	delete(f.terms, id)
	return (*world)(f).call("delete term %s", id)
}

type fakeMenus world

func (f *fakeMenus) GetMenu(_ context.Context, id uuid.UUID) (*menu.Menu, error) {
	if f.menus[id] {
		return &menu.Menu{}, nil
	}
	return nil, menu.ErrMenuNotFound
}

func (f *fakeMenus) GetMenuByLocation(_ context.Context, loc string) (*menu.Menu, error) {
	if id, ok := f.locations[loc]; ok {
		return &menu.Menu{ID: id}, nil
	}
	return nil, menu.ErrMenuNotFound
}

func (f *fakeMenus) UpdateMenu(_ context.Context, id uuid.UUID, in *menu.UpdateMenuInput) (*menu.Menu, error) {
	if in.Location != nil {
		f.locations[*in.Location] = id
	}
	return &menu.Menu{ID: id}, (*world)(f).call("locate menu %s at %s", id, *in.Location)
}

func (f *fakeMenus) DeleteMenu(_ context.Context, id uuid.UUID) error {
	delete(f.menus, id)
	return (*world)(f).call("delete menu %s", id)
}

type fakeRedirects world

func (f *fakeRedirects) GetRedirect(_ context.Context, id uuid.UUID) (*redirect.Redirect, error) {
	if f.redirects[id] {
		return &redirect.Redirect{}, nil
	}
	return nil, redirect.ErrRedirectNotFound
}

func (f *fakeRedirects) DeleteRedirect(_ context.Context, id uuid.UUID) error {
	delete(f.redirects, id)
	return (*world)(f).call("delete redirect %s", id)
}

type fakeHistory world

func (f *fakeHistory) Since(_ context.Context, k history.Kind, object string, at time.Time, _ bool) ([]history.Edit, error) {
	var out []history.Edit
	for _, e := range f.edits[string(k)+"/"+object] {
		if e.At.After(at) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeHistory) AsOf(context.Context, history.Kind, string, time.Time) (*history.Version, error) {
	return nil, history.ErrNotFound
}

type fakeRestorer world

func (f *fakeRestorer) Preview(_ context.Context, t historyrestore.Target, _ uuid.UUID) (*historyrestore.Preview, error) {
	return &historyrestore.Preview{Target: t, Items: []historyrestore.Item{{Key: "k"}}}, nil
}

func (f *fakeRestorer) Apply(_ context.Context, r historyrestore.Request) (historyrestore.Result, error) {
	f.restoreAt = append(f.restoreAt, r.Target)
	return historyrestore.Result{Items: 1}, (*world)(f).call("restore %s %s %v", r.Target.Kind, r.Target.Object, r.Target.Keys)
}

type fakeThemes world

func (f *fakeThemes) Active(context.Context) (string, error) { return f.active, nil }

func (f *fakeThemes) Activate(_ context.Context, name string) error {
	f.active = name
	return (*world)(f).call("activate %s", name)
}

func (f *fakeThemes) Installed(_ context.Context, name string) bool { return f.installed[name] }

// row builds a ledger row written at importAt.
func row(seq int64, kind wpimport.LedgerKind, target, action string) Row {
	return Row{Seq: seq, Kind: string(kind), Target: target, Action: action, Label: target, BeforeAt: importAt, AfterAt: importAt.Add(time.Second)}
}

func entityRow(seq int64, id uuid.UUID, action string, before, after int) Row {
	r := row(seq, wpimport.LedgerEntity, id.String(), action)
	r.BeforeVersion, r.AfterVersion = &before, &after
	return r
}

func decisionOf(t *testing.T, p *Plan, kind wpimport.LedgerKind, target string) Row {
	t.Helper()
	for _, r := range p.Rows {
		if r.Kind == string(kind) && r.Target == target {
			return r
		}
	}
	t.Fatalf("no row %s:%s in %+v", kind, target, p.Rows)
	return Row{}
}

func TestPreviewEntities(t *testing.T) {
	clean, edited, changed, pruned, gone := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	w := newWorld("ready", entityRow(1, clean, "created", 0, 1), entityRow(2, edited, "created", 0, 1),
		entityRow(3, changed, "changed", 2, 3), entityRow(4, pruned, "changed", 2, 3), entityRow(5, gone, "created", 0, 1))
	w.ents[clean] = &entity.Entity{Version: 1}
	w.ents[edited] = &entity.Entity{Version: 2}
	w.ents[changed] = &entity.Entity{Version: 3}
	w.ents[pruned] = &entity.Entity{Version: 3}
	w.versions[fmt.Sprintf("%s:2", changed)] = true
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   uuid.UUID
		want Decision
	}{{clean, Delete}, {edited, Ask}, {changed, Restore}, {pruned, Blocked}, {gone, Stays}} {
		if got := decisionOf(t, p, wpimport.LedgerEntity, c.id.String()); got.Do != c.want {
			t.Errorf("%s: Do = %s (%s), want %s", c.id, got.Do, got.Reason, c.want)
		}
	}
	if !decisionOf(t, p, wpimport.LedgerEntity, edited.String()).Edited {
		t.Error("the edited page is not flagged Edited")
	}
	if p.Counts["entity"][Delete] != 1 || p.Counts["entity"][Ask] != 1 {
		t.Errorf("Counts = %v", p.Counts)
	}
}

func TestPreviewMedia(t *testing.T) {
	reused, fresh, shared, page := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	w := newWorld("ready", row(1, wpimport.LedgerMedia, reused.String(), "reused"), row(2, wpimport.LedgerMedia, fresh.String(), "created"),
		row(3, wpimport.LedgerMedia, shared.String(), "created"), entityRow(4, page, "created", 0, 1))
	w.ents[page] = &entity.Entity{Version: 1}
	w.media[reused] = nil
	w.media[fresh] = []media.Usage{{Kind: "entity", ID: page}}
	w.media[shared] = []media.Usage{{Kind: "entity", ID: page}, {Kind: "entity", ID: uuid.New()}}
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   uuid.UUID
		want Decision
	}{{reused, Stays}, {fresh, Delete}, {shared, Ask}} {
		if got := decisionOf(t, p, wpimport.LedgerMedia, c.id.String()); got.Do != c.want {
			t.Errorf("%s: Do = %s, want %s", c.id, got.Do, c.want)
		}
	}
}

func TestPreviewTermEditedSince(t *testing.T) {
	edited, clean := uuid.New(), uuid.New()
	w := newWorld("ready", row(1, wpimport.LedgerTerm, edited.String(), "changed"), row(2, wpimport.LedgerTerm, clean.String(), "changed"))
	w.terms[edited], w.terms[clean] = true, true
	w.edits["term/"+edited.String()] = []history.Edit{{At: importAt.Add(time.Hour)}}
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := decisionOf(t, p, wpimport.LedgerTerm, edited.String()).Do; got != Ask {
		t.Errorf("edited term = %s, want ask", got)
	}
	if got := decisionOf(t, p, wpimport.LedgerTerm, clean.String()).Do; got != Restore {
		t.Errorf("clean term = %s, want restore", got)
	}
}

func TestPreviewSiteSettingOnlyOwnKey(t *testing.T) {
	w := newWorld("ready", row(1, wpimport.LedgerSiteSetting, "tagline", "changed"), row(2, wpimport.LedgerSiteSetting, "company_name", "changed"))
	w.edits["site_config/site"] = []history.Edit{{At: importAt.Add(time.Hour), Version: history.Version{Snapshot: jsontext.Value(`{"tagline":"x"}`)}}}
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := decisionOf(t, p, wpimport.LedgerSiteSetting, "tagline").Do; got != Ask {
		t.Errorf("tagline = %s, want ask", got)
	}
	if got := decisionOf(t, p, wpimport.LedgerSiteSetting, "company_name").Do; got != Restore {
		t.Errorf("company_name = %s, want restore", got)
	}
}

func TestPreviewThemeNeedsPermission(t *testing.T) {
	look := row(1, wpimport.LedgerThemeActive, "aurora", "changed")
	look.Before = jsontext.Value(`{"theme":"default"}`)
	w := newWorld("ready", look, row(2, wpimport.LedgerThemeSettings, "aurora", "changed"))
	w.active = "aurora"
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Rows {
		if r.Do != Blocked || r.Reason != "needs theme permission" {
			t.Errorf("%s = %s (%s), want blocked for permission", r.Kind, r.Do, r.Reason)
		}
	}
}

func TestPreviewStates(t *testing.T) {
	for state, want := range map[string]error{"none": ErrNoLedger, "broken": ErrBroken, "undone": ErrUndone} {
		w := newWorld(state)
		if _, err := w.service().Preview(context.Background(), w.store.info.id, admin, true); !errors.Is(err, want) {
			t.Errorf("state %s: err = %v, want %v", state, err, want)
		}
	}
	w := newWorld("ready")
	w.store.info.status = wpimport.RunRunning
	if _, err := w.service().Preview(context.Background(), w.store.info.id, admin, true); !errors.Is(err, ErrRunning) {
		t.Errorf("running: err = %v, want ErrRunning", err)
	}
	w = newWorld("ready")
	w.store.info.source = "csv"
	if _, err := w.service().Preview(context.Background(), w.store.info.id, admin, true); !errors.Is(err, ErrNoLedger) {
		t.Errorf("other source: err = %v, want ErrNoLedger", err)
	}
}

func TestPreviewMediaUnderKeptPageIsNotDeleted(t *testing.T) {
	img, page := uuid.New(), uuid.New()
	w := newWorld("ready", entityRow(1, page, "created", 0, 1), row(2, wpimport.LedgerMedia, img.String(), "created"))
	w.ents[page] = &entity.Entity{Version: 2} // edited since the import
	w.media[img] = []media.Usage{{Kind: "entity", ID: page}}
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := decisionOf(t, p, wpimport.LedgerMedia, img.String()); got.Do != Ask {
		t.Errorf("image under an edited page: Do = %s, want %s", got.Do, Ask)
	}
	// The default undo keeps the page, so it must keep the image too.
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if w.called("delete media " + img.String()) {
		t.Errorf("the image of a kept page was deleted: %v", w.calls)
	}
}

func TestApplyChosenMediaStaysWhilePageStays(t *testing.T) {
	img, page := uuid.New(), uuid.New()
	w := newWorld("ready", entityRow(1, page, "created", 0, 1), row(2, wpimport.LedgerMedia, img.String(), "created"))
	w.ents[page] = &entity.Entity{Version: 2}
	w.media[img] = []media.Usage{{Kind: "entity", ID: page}}
	if _, err := w.apply("media:" + img.String()); err != nil {
		t.Fatal(err)
	}
	if w.called("delete media " + img.String()) {
		t.Errorf("image deleted while its page stays: %v", w.calls)
	}
	w = newWorld("ready", entityRow(1, page, "created", 0, 1), row(2, wpimport.LedgerMedia, img.String(), "created"))
	w.ents[page] = &entity.Entity{Version: 2}
	w.media[img] = []media.Usage{{Kind: "entity", ID: page}}
	if _, err := w.apply("media:"+img.String(), "entity:"+page.String()); err != nil {
		t.Fatal(err)
	}
	if !w.called("delete media " + img.String()) {
		t.Errorf("image kept although page and image were both chosen: %v", w.calls)
	}
}

// A menu the import took a location from gets it back on undo, and the preview says so.
func TestUndoGivesTakenLocationBack(t *testing.T) {
	owner, imported := uuid.New(), uuid.New()
	taken := row(2, wpimport.LedgerMenu, owner.String(), "changed")
	taken.Before = jsontext.Value(`{"location":"primary"}`)
	w := newWorld("ready", taken, row(3, wpimport.LedgerMenu, imported.String(), "created"))
	w.menus[owner], w.menus[imported] = true, true
	w.locations["primary"] = imported
	p, err := w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	got := decisionOf(t, p, wpimport.LedgerMenu, owner.String())
	if got.Do != Restore || got.TakenLocation() != "primary" {
		t.Errorf("owner menu row: Do = %s, location = %q, want restore and primary", got.Do, got.TakenLocation())
	}
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if w.locations["primary"] != owner || !w.called("delete menu "+imported.String()) {
		t.Errorf("location holder = %s, calls = %v", w.locations["primary"], w.calls)
	}
	// The owner gave the location to a third menu since: ask first.
	other := uuid.New()
	w = newWorld("ready", taken)
	w.menus[owner], w.menus[other] = true, true
	w.locations["primary"] = other
	p, err = w.service().Preview(context.Background(), w.store.info.id, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := decisionOf(t, p, wpimport.LedgerMenu, owner.String()); got.Do != Ask {
		t.Errorf("location held by another menu: Do = %s, want ask", got.Do)
	}
}
