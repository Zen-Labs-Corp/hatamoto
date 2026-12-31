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
	"hatamoto.dev/core/internal/wpimport"
)

func (w *world) apply(undo ...string) (Result, error) {
	return w.service().Apply(context.Background(), Request{Run: w.store.info.id, User: admin, Undo: undo, CanTheme: true})
}

func TestApplyAskRowKeptUnlessChosen(t *testing.T) {
	page := uuid.New()
	build := func() *world {
		w := newWorld("ready", entityRow(1, page, "created", 0, 1))
		w.ents[page] = &entity.Entity{Version: 2}
		return w
	}
	w := build()
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if w.called("delete entity "+page.String()) || res.Kept != 1 || w.store.outcomes["entity:"+page.String()] != "kept" {
		t.Errorf("not chosen: res = %+v, calls = %v", res, w.calls)
	}
	w = build()
	res, err = w.apply("entity:" + page.String())
	if err != nil {
		t.Fatal(err)
	}
	if !w.called("delete entity "+page.String()) || res.Deleted != 1 || res.State != "undone" {
		t.Errorf("chosen: res = %+v, calls = %v", res, w.calls)
	}
	if !slices.Contains(w.store.dropped, page) {
		t.Error("the import map row of the deleted page is not dropped")
	}
}

func TestApplyDeletesChildrenFirstAndNeverReusedMedia(t *testing.T) {
	parent, child, reused := uuid.New(), uuid.New(), uuid.New()
	w := newWorld("ready", entityRow(1, parent, "created", 0, 1), entityRow(2, child, "created", 0, 1), row(3, wpimport.LedgerMedia, reused.String(), "reused"))
	w.ents[parent] = &entity.Entity{Version: 1}
	w.ents[child] = &entity.Entity{Version: 1, ParentID: &parent}
	w.media[reused] = nil
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"delete entity " + child.String(), "delete entity " + parent.String()}; !slices.Equal(w.calls, want) {
		t.Errorf("calls = %v, want %v", w.calls, want)
	}
	if _, ok := w.media[reused]; !ok {
		t.Error("a reused media row was deleted")
	}
}

func TestApplyRestoresChangedEntity(t *testing.T) {
	page := uuid.New()
	w := newWorld("ready", entityRow(1, page, "changed", 2, 3))
	w.ents[page] = &entity.Entity{Version: 3}
	w.versions[fmt.Sprintf("%s:2", page)] = true
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if !w.called(fmt.Sprintf("restore entity %s 2", page)) || res.Restored != 1 {
		t.Errorf("res = %+v, calls = %v", res, w.calls)
	}
}

func TestApplyFailedRowEndsPartial(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	w := newWorld("ready", entityRow(1, a, "created", 0, 1), entityRow(2, b, "created", 0, 1))
	w.ents[a], w.ents[b] = &entity.Entity{Version: 1}, &entity.Entity{Version: 1}
	w.failOn = "delete entity " + a.String()
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if res.State != "partial" || res.Failed != 1 || res.Deleted != 1 || !w.called("delete entity "+b.String()) {
		t.Errorf("res = %+v, calls = %v", res, w.calls)
	}
	if w.store.info.state != "partial" {
		t.Errorf("run state = %s, want partial", w.store.info.state)
	}
	// A failed row is offered again; the finished one is not.
	w.failOn = ""
	res, err = w.apply()
	if err != nil || res.State != "undone" || res.Deleted != 1 {
		t.Errorf("second apply: res = %+v, err = %v", res, err)
	}
}

func TestApplyTwiceIsRefused(t *testing.T) {
	w := newWorld("ready")
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.apply(); !errors.Is(err, ErrUndone) {
		t.Errorf("second apply err = %v, want ErrUndone", err)
	}
}

func TestApplyBusyRun(t *testing.T) {
	w := newWorld("undoing")
	now := time.Now()
	w.store.info.claimed = &now
	if _, err := w.apply(); !errors.Is(err, ErrBusy) {
		t.Errorf("err = %v, want ErrBusy", err)
	}
}

func TestApplySiteSettingsOneRestore(t *testing.T) {
	w := newWorld("ready", row(1, wpimport.LedgerSiteSetting, "tagline", "changed"), row(2, wpimport.LedgerSiteSetting, "company_name", "changed"))
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if len(w.restoreAt) != 1 || !slices.Equal(w.restoreAt[0].Keys, []string{"company_name", "tagline"}) && !slices.Equal(w.restoreAt[0].Keys, []string{"tagline", "company_name"}) {
		t.Errorf("restores = %+v, want one with both keys", w.restoreAt)
	}
	if res.Restored != 2 {
		t.Errorf("res = %+v", res)
	}
}

func TestApplyEditedTermChosenIsRestored(t *testing.T) {
	term := uuid.New()
	w := newWorld("ready", row(1, wpimport.LedgerTerm, term.String(), "changed"))
	w.terms[term] = true
	w.edits["term/"+term.String()] = []history.Edit{{At: importAt.Add(time.Hour)}}
	res, err := w.apply("term:" + term.String())
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || len(w.restoreAt) != 1 {
		t.Errorf("res = %+v, restores = %v", res, w.restoreAt)
	}
}

func TestApplyDesignActivatesPreviousTheme(t *testing.T) {
	look := row(1, wpimport.LedgerThemeActive, "aurora", "changed")
	look.Before = jsontext.Value(`{"theme":"classic"}`)
	w := newWorld("ready", look, row(2, wpimport.LedgerThemeSettings, "aurora", "changed"))
	w.active = "aurora"
	w.installed["classic"] = true
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if !w.called("activate classic") || len(w.restoreAt) != 0 || res.State != "undone" {
		t.Errorf("res = %+v, calls = %v, restores = %v", res, w.calls, w.restoreAt)
	}
}

func TestApplyDesignSameThemeRestoresSettings(t *testing.T) {
	look := row(1, wpimport.LedgerThemeActive, "aurora", "changed")
	look.Before = jsontext.Value(`{"theme":"aurora"}`)
	w := newWorld("ready", look, row(2, wpimport.LedgerThemeSettings, "aurora", "changed"))
	w.active = "aurora"
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if len(w.restoreAt) != 1 || w.restoreAt[0].Object != "aurora" || w.called("activate aurora") {
		t.Errorf("calls = %v, restores = %v", w.calls, w.restoreAt)
	}
}

func TestApplyDesignNeedsPermission(t *testing.T) {
	look := row(1, wpimport.LedgerThemeActive, "aurora", "changed")
	look.Before = jsontext.Value(`{"theme":"classic"}`)
	w := newWorld("ready", look)
	w.installed["classic"] = true
	res, err := w.service().Apply(context.Background(), Request{Run: w.store.info.id, User: admin})
	if err != nil {
		t.Fatal(err)
	}
	if res.Blocked != 1 || w.called("activate classic") {
		t.Errorf("res = %+v, calls = %v", res, w.calls)
	}
}

// Pick your look applied twice: undo brings back the theme from before the first look.
func TestApplyDesignTwoLooksRestoresOriginalTheme(t *testing.T) {
	a := row(1, wpimport.LedgerThemeActive, "aurora", "changed")
	a.Before = jsontext.Value(`{"theme":"classic"}`)
	b := row(2, wpimport.LedgerThemeActive, "bold", "changed")
	b.Before = jsontext.Value(`{"theme":"aurora"}`)
	w := newWorld("ready", a, row(3, wpimport.LedgerThemeSettings, "aurora", "changed"), b, row(4, wpimport.LedgerThemeSettings, "bold", "changed"))
	w.active = "bold"
	w.installed["classic"], w.installed["aurora"] = true, true
	res, err := w.apply()
	if err != nil {
		t.Fatal(err)
	}
	if w.active != "classic" || res.State != "undone" || res.Blocked != 0 || res.Kept != 0 {
		t.Errorf("active = %s, res = %+v, calls = %v", w.active, res, w.calls)
	}
	if w.called("activate aurora") {
		t.Errorf("an earlier look's theme was activated: %v", w.calls)
	}
}
