package admin

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func pseudoL(t *testing.T) i18n.Localizer {
	t.Helper()
	a := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	return a.adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
}

func TestLocalizedFillsLocalizer(t *testing.T) {
	pl := pseudoL(t)
	v := &View{loc: pl}
	tag := i18ntest.PseudoTag

	if got := localized(v, ui.Table{ID: "x"}).(ui.Table).L.Locale(); got != tag {
		t.Errorf("Table L locale %v", got)
	}
	orig := &ui.Table{ID: "x"}
	if got := localized(v, orig).(ui.Table); got.L.Locale() != tag || !orig.L.IsZero() {
		t.Errorf("*Table: copy L %v, original L zero %v", got.L.Locale(), orig.L.IsZero())
	}
	if got := localized(v, (*ui.Table)(nil)); got != any((*ui.Table)(nil)) {
		t.Errorf("nil *Table = %#v", got)
	}
	if got := localized(v, ui.Pagination{}).(ui.Pagination).L.Locale(); got != tag {
		t.Errorf("Pagination L locale %v", got)
	}
	po := &ui.Pagination{}
	if got := localized(v, po).(ui.Pagination); got.L.Locale() != tag || !po.L.IsZero() {
		t.Error("*Pagination not copied")
	}
	if got := localized(v, (*ui.Pagination)(nil)); got != any((*ui.Pagination)(nil)) {
		t.Errorf("nil *Pagination = %#v", got)
	}
	if got := localized(v, ui.DataTable{}).(ui.DataTable).L.Locale(); got != tag {
		t.Errorf("DataTable L locale %v", got)
	}
	do := &ui.DataTable{}
	if got := localized(v, do).(ui.DataTable); got.L.Locale() != tag || !do.L.IsZero() {
		t.Error("*DataTable not copied")
	}
	if got := localized(v, (*ui.DataTable)(nil)); got != any((*ui.DataTable)(nil)) {
		t.Errorf("nil *DataTable = %#v", got)
	}

	if got := localized(v, ui.DangerConfirm{}).(ui.DangerConfirm).CancelLabel; got != i18ntest.Pseudo("Cancel") {
		t.Errorf("CancelLabel %q", got)
	}
	if got := localized(v, ui.DangerConfirm{CancelLabel: "Keep"}).(ui.DangerConfirm).CancelLabel; got != "Keep" {
		t.Errorf("CancelLabel overwritten: %q", got)
	}
	if got := localized(v, &ui.DangerConfirm{}).(ui.DangerConfirm).CancelLabel; got != i18ntest.Pseudo("Cancel") {
		t.Errorf("*DangerConfirm CancelLabel %q", got)
	}
	if got := localized(v, (*ui.DangerConfirm)(nil)); got != any((*ui.DangerConfirm)(nil)) {
		t.Errorf("nil *DangerConfirm = %#v", got)
	}

	if got := localized(v, "text"); got != "text" {
		t.Errorf("string = %#v", got)
	}
	if got := localized(v, 42); got != 42 {
		t.Errorf("int = %#v", got)
	}
	if got := localized(nil, ui.Table{}).(ui.Table).L.T(msgCommonCancel); got != "Cancel" {
		t.Errorf("nil view Cancel = %q", got)
	}
}

func TestAdminLocalizerOfStructs(t *testing.T) {
	pl := pseudoL(t)
	for name, v := range map[string]any{
		"Table": ui.Table{}, "*Table": &ui.Table{}, "nil *Table": (*ui.Table)(nil),
		"Pagination": ui.Pagination{}, "DataTable": ui.DataTable{}, "*DataTable": &ui.DataTable{},
	} {
		if got := adminLocalizerOf(v); got.T(msgCommonCancel) != "Cancel" {
			t.Errorf("%s with zero L: Cancel %q", name, got.T(msgCommonCancel))
		}
	}
	for name, v := range map[string]any{
		"Table": ui.Table{L: pl}, "*Table": &ui.Table{L: pl},
		"Pagination": ui.Pagination{L: pl}, "*Pagination": &ui.Pagination{L: pl},
		"DataTable": ui.DataTable{L: pl}, "*DataTable": &ui.DataTable{L: pl},
	} {
		if got := adminLocalizerOf(v); got.Locale() != i18ntest.PseudoTag {
			t.Errorf("%s with L: locale %v", name, got.Locale())
		}
	}
	if got := (ui.Table{L: pl}).Pager().L; got.Locale() != i18ntest.PseudoTag {
		t.Errorf("Pager L locale %v", got.Locale())
	}
}
