package admin

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

// fakeLangSaver records the admin language writes.
type fakeLangSaver struct {
	mu    sync.Mutex
	user  map[uuid.UUID]string
	site  *string
	err   error
	calls int
}

func (f *fakeLangSaver) SetUserLanguage(_ context.Context, id uuid.UUID, tag string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return f.err
	}
	if f.user == nil {
		f.user = map[uuid.UUID]string{}
	}
	f.user[id] = tag
	return nil
}

func (f *fakeLangSaver) SetSiteAdminLanguage(_ context.Context, tag string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return f.err
	}
	f.site = &tag
	return nil
}

// shippedLanguages is a store whose pseudo (en-XA) and mirrored (en-Arab-XB)
// packs are built from the shipped admin catalog, so tr serves pack text end
// to end.
func shippedLanguages(t *testing.T) *i18nstore.Store {
	t.Helper()
	ps := i18ntest.PackFile(i18n.Admin(), i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	mr := i18ntest.PackFile(i18n.Admin(), i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored)
	packs := i18n.CompilePacksWith(i18n.Public(), i18n.Admin(), nil, []*i18n.PackFile{&ps, &mr})
	return i18nstore.NewStaticAdmin(i18n.Public(), i18n.Admin(), packs)
}

func TestAdminLanguageChoice(t *testing.T) {
	with := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	without := &Admin{}
	ctx := context.Background()
	tests := []struct {
		name, raw, want string
		ok              bool
	}{
		{"empty follows the default", "", "", true},
		{"en", "en", "en", true},
		{"upper-case en", "EN", "en", true},
		{"en-US is not offered", "en-US", "", false},
		{"offered tag", "en-xa", "en-XA", true},
		{"valid tag without admin text", "fr", "", false},
		{"invalid tag", "not a tag!", "", false},
	}
	for _, tc := range tests {
		got, ok := with.adminLanguageChoice(ctx, tc.raw)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s: adminLanguageChoice(%q) = %q, %v; want %q, %v", tc.name, tc.raw, got, ok, tc.want, tc.ok)
		}
	}
	for _, raw := range []string{"en-xa", "fr", "not a tag!"} {
		if _, ok := without.adminLanguageChoice(ctx, raw); ok {
			t.Errorf("no deps: %q accepted", raw)
		}
	}
}
