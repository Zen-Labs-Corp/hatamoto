//go:build integration

package i18nstore

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/i18n"
)

func newIntegrationStore(t *testing.T) (*Store, func(sql string, args ...any) error) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Fatal("DATABASE_URL not set")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec := func(sql string, args ...any) error {
		conn, err := db.GetConn(database.WithSuperadmin(context.Background()))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		_, err = conn.Exec(context.Background(), sql, args...)
		return err
	}
	clean := func() {
		if err := exec(`DELETE FROM hatamoto_i18n_overrides`); err != nil {
			t.Fatal(err)
		}
	}
	clean()
	t.Cleanup(clean)
	return New(db, quiet(), testCat), exec
}

func TestStoreRoundTrip(t *testing.T) {
	s, _ := newIntegrationStore(t)
	ctx := context.Background()
	const id = "core.test.hello"

	if err := s.Set(ctx, "fr_FR", id, "[fr] Hello"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.List(ctx, "fr-FR")
	if err != nil || rows[id] != "[fr] Hello" {
		t.Fatalf("List = %v, %v", rows, err)
	}
	if got := s.Get(ctx).For("fr-FR").T(id); got != "[fr] Hello" {
		t.Errorf("after Set: %q", got)
	}
	if err := s.Set(ctx, "fr-FR", id, "[fr] Hello again"); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(ctx).For("fr-FR").T(id); got != "[fr] Hello again" {
		t.Errorf("after upsert: %q", got)
	}
	if err := s.Set(ctx, "fr", "core.test.items:one", "[fr] {n} item"); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(ctx).For("fr").Plural("core.test.items", 1); got != "[fr] 1 item" {
		t.Errorf("plural: %q", got)
	}
	if err := s.Delete(ctx, "fr-FR", id); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(ctx).For("fr-FR").T(id); got != "Hello" {
		t.Errorf("after Delete: %q", got)
	}
}

func TestSetManyRoundTrip(t *testing.T) {
	s, _ := newIntegrationStore(t)
	ctx := context.Background()
	rows := map[string]string{"core.test.hello": "[fr] Hello", "core.test.greet": "[fr] Hi {name}"}
	if err := s.SetMany(ctx, "fr", rows); err != nil {
		t.Fatal(err)
	}
	loc := s.Get(ctx).For("fr")
	if got := loc.T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("hello: %q", got)
	}
	if got := loc.T("core.test.greet", i18n.A("name", "Ann")); got != "[fr] Hi Ann" {
		t.Errorf("greet: %q", got)
	}
	count := func() int {
		t.Helper()
		got, err := s.List(ctx, "fr")
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if n := count(); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	bad := map[string]string{"core.test.items:one": "[fr] {n} item", "core.test.hello": "<b>"}
	if err := s.SetMany(ctx, "fr", bad); err == nil {
		t.Fatal("bad row accepted")
	}
	if n := count(); n != 2 {
		t.Errorf("rows after refused batch = %d, want 2", n)
	}
}

func TestApplyRoundTrip(t *testing.T) {
	s, _ := newIntegrationStore(t)
	ctx := context.Background()
	if err := s.SetMany(ctx, "fr", map[string]string{"core.test.hello": "[fr] Hello", "core.test.greet": "[fr] Hi {name}"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Fatalf("seed: %q", got)
	}
	if err := s.Apply(ctx, "fr", map[string]string{"core.test.hello": "[fr] Hello again"}, []string{"core.test.greet"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.List(ctx, "fr")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["core.test.hello"] != "[fr] Hello again" {
		t.Errorf("rows = %v", got)
	}
	loc := s.Get(ctx).For("fr")
	if got := loc.T("core.test.hello"); got != "[fr] Hello again" {
		t.Errorf("cache not invalidated: %q", got)
	}
	if got := loc.T("core.test.greet", i18n.A("name", "Ann")); got != "Hi Ann" {
		t.Errorf("cleared row still resolves: %q", got)
	}
}

func TestStoreDropsUnknownRows(t *testing.T) {
	s, exec := newIntegrationStore(t)
	ctx := context.Background()
	for _, r := range [][3]string{
		{"fr", "core.test.nope", "x"},
		{"fr", "core.test.greet", "a<b"},
		{"fr", "core.test.hello", "[fr] Hello"},
	} {
		if err := exec(`INSERT INTO hatamoto_i18n_overrides (locale, string_id, text) VALUES ($1, $2, $3)`, r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	l := s.Get(ctx).For("fr")
	if got := l.T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("valid row: %q", got)
	}
	if got := l.T("core.test.greet", i18n.Arg{Name: "name", Value: "Ann"}); got != "Hi Ann" {
		t.Errorf("invalid text row not dropped: %q", got)
	}
	if got := l.T("core.test.nope"); got != "core.test.nope" {
		t.Errorf("unknown id: %q", got)
	}
}

func TestStoreTableChecks(t *testing.T) {
	_, exec := newIntegrationStore(t)
	ins := `INSERT INTO hatamoto_i18n_overrides (locale, string_id, text) VALUES ($1, $2, $3)`
	for name, args := range map[string][3]string{
		"empty locale": {"", "core.x", "t"},
		"empty key":    {"fr", "", "t"},
		"long locale":  {strings.Repeat("a", 36), "core.x", "t"},
		"long key":     {"fr", strings.Repeat("k", 141), "t"},
		"empty text":   {"fr", "core.x", ""},
		"long text":    {"fr", "core.x", strings.Repeat("t", 1001)},
	} {
		if err := exec(ins, args[0], args[1], args[2]); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := exec(ins, "fr", "core.x", "t"); err != nil {
		t.Fatal(err)
	}
	if err := exec(ins, "fr", "core.x", "u"); err == nil {
		t.Error("duplicate (locale, string_id) accepted")
	}
}
