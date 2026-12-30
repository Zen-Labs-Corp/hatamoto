package authz_test

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
)

// want is the default policy written out independently of default.go.
var want = map[authz.Action]struct {
	editor bool
	scope  string
}{
	"admin.styleguide":                {false, ""},
	"analytics.read":                  {true, "read:reports"},
	"analytics.settings.manage":       {false, ""},
	"apikey.creator.act":              {true, ""},
	"apikey.manage":                   {false, ""},
	"audit.read":                      {false, ""},
	"author.manage":                   {true, ""},
	"branch.use":                      {true, ""},
	"branch.merge":                    {false, ""},
	"builder.block.manage":            {true, ""},
	"builder.preset.create":           {true, ""},
	"builder.style":                   {false, ""},
	"cache.flush":                     {false, ""},
	"comment.blocklist.manage":        {true, ""},
	"comment.commenter.erase":         {false, ""},
	"comment.commenter.export":        {false, ""},
	"comment.moderate":                {true, "write:comments"},
	"comment.read":                    {true, "read:comments"},
	"comment.receive_moderation_mail": {true, ""},
	"comment.reply_as_staff":          {true, "write:comments"},
	"comment.settings.manage":         {false, ""},
	"comment.settings.read":           {true, ""},
	"content.write":                   {true, ""},
	"dashboard.owner.read":            {false, ""},
	"dashboard.read":                  {true, ""},
	"entity.create":                   {true, "write:entities"},
	"entity.delete":                   {true, ""},
	"entity.duplicate":                {true, "write:entities"},
	"entity.export":                   {true, ""},
	"entity.handback":                 {true, ""},
	"entity.publish":                  {true, "write:entities"},
	"entity.read":                     {true, "read:entities"},
	"entity.reorder":                  {true, "write:entities"},
	"entity.review.bypass":            {false, "write:entities"},
	"entity.review.decide":            {true, ""},
	"entity.review.request":           {true, "write:entities"},
	"entity.share":                    {true, ""},
	"entity.takeover":                 {true, "write:entities"},
	"entity.terms.update":             {true, ""},
	"entity.translate":                {true, ""},
	"entity.unpublish":                {true, "write:entities"},
	"entity.update":                   {true, "write:entities"},
	"entity.version.restore":          {true, "write:entities"},
	"form.manage":                     {true, "write:forms"},
	"form.read":                       {true, "read:forms"},
	"form.settings.manage":            {false, ""},
	"form.submission.manage":          {true, ""},
	"form.submission.read":            {true, "read:forms"},
	"history.read":                    {false, "write:settings"},
	"import.run":                      {false, ""},
	"kit.apply":                       {false, ""},
	"link.insert":                     {true, "write:entities"},
	"link.rule.manage":                {true, ""},
	"link.suggest":                    {true, "read:entities"},
	"media.delete":                    {true, ""},
	"media.read":                      {true, "read:media"},
	"media.settings.manage":           {false, ""},
	"media.update":                    {true, ""},
	"media.upload":                    {true, "write:media"},
	"menu.manage":                     {true, "write:menus"},
	"menu.read":                       {true, "read:entities"},
	"person.manage":                   {true, ""},
	"plugin.changeset.review":         {false, ""},
	"plugin.grant":                    {false, ""},
	"plugin.manage":                   {false, ""},
	"plugin.route.invoke":             {true, ""},
	"plugin.ui.access":                {true, ""},
	"plugin.ui.host":                  {false, ""},
	"plugin.view":                     {true, ""},
	"preview_site.manage":             {true, ""},
	"profile.update":                  {true, ""},
	"redirect.manage":                 {true, "write:redirects"},
	"redirect.read":                   {true, "read:entities"},
	"render.preview":                  {true, "read:entities"},
	"robots.policy.write":             {false, ""},
	"schema.manage":                   {false, ""},
	"schema.read":                     {true, "read:entities"},
	"section_template.manage":         {true, ""},
	"settings.manage":                 {false, "write:settings"},
	"settings.seo.read":               {false, "read:seo"},
	"settings.seo.write":              {false, "write:seo"},
	"setup.run":                       {false, ""},
	"site.receive_owner_mail":         {false, ""},
	"site.write":                      {true, ""},
	"term.manage":                     {false, "write:terms"},
	"term.read":                       {true, "read:entities"},
	"theme.manage":                    {false, "write:themes"},
	"theme.preview":                   {true, ""},
	"user.delete":                     {false, ""},
	"user.manage":                     {false, ""},
	"user.owner.grant":                {false, ""},
	"webhook.manage":                  {false, ""},
}

func TestCatalogueMatchesWant(t *testing.T) {
	got := authz.Actions()
	if len(got) != len(want) {
		t.Fatalf("catalogue has %d actions, want table has %d", len(got), len(want))
	}
	for _, a := range got {
		if _, ok := want[a]; !ok {
			t.Errorf("action %q missing from the want table", a)
		}
	}
}

func TestActionsReturnsCopy(t *testing.T) {
	a := authz.Actions()
	a[0] = "tampered"
	if authz.Actions()[0] == "tampered" {
		t.Fatal("Actions must return a copy")
	}
}

func TestDefaultSessions(t *testing.T) {
	ctx := context.Background()
	d := authz.Default()
	for a, w := range want {
		for _, c := range []struct {
			name string
			s    authz.Subject
			want bool
		}{
			{"owner", authz.Subject{UserID: "u", Role: "owner"}, true},
			{"editor", authz.Subject{UserID: "u", Role: "editor"}, w.editor},
			{"no role", authz.Subject{UserID: "u"}, false},
			{"unknown role", authz.Subject{UserID: "u", Role: "admin"}, false},
			{"anonymous", authz.Subject{}, false},
			{"owner without user", authz.Subject{Role: "owner"}, false},
		} {
			got, err := d.Can(ctx, c.s, a, authz.Object{})
			if err != nil || got != c.want {
				t.Errorf("%s %s: got (%v, %v), want %v", c.name, a, got, err, c.want)
			}
		}
	}
}

// wantOrScope lists the read actions a resource's write scope also passes.
var wantOrScope = map[authz.Action]string{
	"menu.read":     "write:menus",
	"redirect.read": "write:redirects",
	"term.read":     "write:terms",
	"form.read":     "write:forms",
}

func TestDefaultKeys(t *testing.T) {
	ctx := context.Background()
	d := authz.Default()
	held := [][]auth.APIKeyScope{nil}
	for _, s := range auth.ValidScopes() {
		held = append(held, []auth.APIKeyScope{s})
	}
	for a, w := range want {
		if got := authz.TableOrScopeForTest(a); got != wantOrScope[a] {
			t.Errorf("%s orScope = %q, want %q", a, got, wantOrScope[a])
		}
		for _, h := range held {
			for _, creator := range []string{"owner", "editor", ""} {
				strs := make([]string, len(h))
				for i, s := range h {
					strs[i] = string(s)
				}
				key := &auth.APIKey{Scopes: h, CreatorRole: creator}
				or := wantOrScope[a]
				exp := (creator == "owner" || creator == "editor" && w.editor) && w.scope != "" &&
					(key.HasScope(auth.APIKeyScope(w.scope)) || or != "" && key.HasScope(auth.APIKeyScope(or)))
				s := authz.Subject{UserID: "u", KeyID: "k", Scopes: strs, CreatorRole: creator}
				got, err := d.Can(ctx, s, a, authz.Object{})
				if err != nil || got != exp {
					t.Errorf("%s scopes=%v creator=%q: got (%v, %v), want %v", a, strs, creator, got, err, exp)
				}
			}
		}
	}
}

func TestWriteScopeListsOwnResource(t *testing.T) {
	d := authz.Default()
	can := func(creator, scope string, a authz.Action) bool {
		s := authz.Subject{UserID: "u", KeyID: "k", Scopes: []string{scope}, CreatorRole: creator}
		ok, err := d.Can(context.Background(), s, a, authz.Object{})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, c := range []struct {
		creator, scope string
		a              authz.Action
		want           bool
	}{
		{"editor", "write:menus", authz.ActionMenuRead, true},
		{"editor", "write:menus", authz.ActionRedirectRead, false},
		{"editor", "write:redirects", authz.ActionRedirectRead, true},
		{"editor", "write:redirects", authz.ActionMenuRead, false},
		{"editor", "write:menus", authz.ActionTermRead, false},
		{"editor", "write:menus", authz.ActionSchemaRead, false},
		{"author", "write:menus", authz.ActionMenuManage, false},
		{"owner", "write:terms", authz.ActionTermRead, true},
		{"editor", "write:terms", authz.ActionTermRead, false},
		{"owner", "write:terms", authz.ActionMenuRead, false},
		{"owner", "write:terms", authz.ActionSchemaRead, false},
		{"owner", "write:forms", authz.ActionFormRead, true},
		{"editor", "write:forms", authz.ActionFormRead, false},
		{"owner", "write:forms", authz.ActionFormSubmissionRead, false},
		{"owner", "write:forms", authz.ActionFormSubmissionManage, false},
		{"owner", "write:forms", authz.ActionFormManage, true},
		{"owner", "write:settings", authz.ActionSettingsManage, true},
		{"editor", "write:settings", authz.ActionSettingsManage, false},
		{"editor", "*", authz.ActionSettingsManage, false},
		{"owner", "*", authz.ActionSettingsManage, true},
		{"owner", "write:settings", authz.ActionSettingsSEORead, false},
		{"owner", "write:settings", authz.ActionSettingsSEOWrite, false},
		{"owner", "write:settings", authz.ActionThemeManage, false},
		{"owner", "write:themes", authz.ActionThemeManage, true},
		{"editor", "write:themes", authz.ActionThemeManage, false},
		{"editor", "*", authz.ActionThemeManage, false},
		{"owner", "*", authz.ActionThemeManage, true},
		{"owner", "write:themes", authz.ActionSettingsManage, false},
		{"owner", "write:themes", authz.ActionThemePreview, false},
		{"owner", "write:seo", authz.ActionSettingsManage, false},
		{"owner", "write:forms", authz.ActionSettingsManage, false},
		{"editor", "write:forms", authz.ActionFormManage, false},
		{"editor", "*", authz.ActionFormManage, false},
		{"owner", "*", authz.ActionFormManage, true},
		{"owner", "write:forms", authz.ActionMenuRead, false},
	} {
		if got := can(c.creator, c.scope, c.a); got != c.want {
			t.Errorf("%s key %s %s: got %v, want %v", c.creator, c.scope, c.a, got, c.want)
		}
	}
}

func TestDefaultKeyIgnoresSessionRole(t *testing.T) {
	s := authz.Subject{UserID: "u", Role: "owner", KeyID: "k", Scopes: []string{"*"}, CreatorRole: "editor"}
	d := authz.Default()
	if ok, _ := d.Can(context.Background(), s, authz.ActionEntityUpdate, authz.Object{}); !ok {
		t.Error("editor-created wildcard key should update entities")
	}
	// Role "owner" on the subject must not unlock an owner-only scope.
	if ok, _ := d.Can(context.Background(), s, authz.ActionSettingsSEOWrite, authz.Object{}); ok {
		t.Error("Role must be ignored for key subjects")
	}
}

func TestDefaultKeyNeedsCreatorID(t *testing.T) {
	s := authz.Subject{KeyID: "k", Scopes: []string{"*"}, CreatorRole: "owner"}
	if ok, _ := authz.Default().Can(context.Background(), s, authz.ActionEntityUpdate, authz.Object{}); ok {
		t.Error("a key subject without a creator id must be denied")
	}
}

func TestDefaultKeyRoleDoesNotNarrow(t *testing.T) {
	s := authz.Subject{UserID: "u", Role: "editor", KeyID: "k", Scopes: []string{"write:seo"}, CreatorRole: "owner"}
	if ok, _ := authz.Default().Can(context.Background(), s, authz.ActionSettingsSEOWrite, authz.Object{}); !ok {
		t.Error("an owner-created key may hold owner-only scopes whatever Role says")
	}
}

func TestDefaultUnknownAction(t *testing.T) {
	ok, err := authz.Default().Can(context.Background(), authz.Subject{UserID: "u", Role: "owner"}, "no.such", authz.Object{})
	if ok || !errors.Is(err, authz.ErrUnknownAction) {
		t.Errorf("got (%v, %v), want false and ErrUnknownAction", ok, err)
	}
}
