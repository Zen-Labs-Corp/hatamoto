package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestOpIDCoversEveryOp(t *testing.T) {
	t.Parallel()

	for op, want := range map[string]string{
		builder.DiffAdded: "Added", builder.DiffRemoved: "Removed", builder.DiffMoved: "Moved",
		builder.DiffChanged: "Changed", "": "Changed", "unknown": "Changed",
	} {
		id := opID(op)
		if got := adminEnglish().T(id); got == id || got != want {
			t.Errorf("opID(%q) = %q reads %q, want %q", op, id, got, want)
		}
	}
}

// badgeDot opens the text of every hm/badge.
const badgeDot = `<span class="hm-badge__dot" aria-hidden="true"></span>`

func TestOpBadgesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	r := newVersionsRig(t)
	pseudoDefault(t, r.rig)
	body := r.compare(t, "2", "0")
	removed := i18n.Format(i18ntest.Pseudo("Removed ({n} nodes)"), i18n.N(3))
	if !strings.Contains(body, `hm-badge--danger">`+badgeDot+removed+"</span>") {
		t.Errorf("missing the removed subtree badge %q", removed)
	}
	for op, en := range map[string]string{"success": "Added", "info": "Moved", "warning": "Changed"} {
		wantAt(t, body, `hm-badge--`+op+`">`+badgeDot, en, "</span>")
	}
}

func TestOpBadgesOnTheFieldTable(t *testing.T) {
	t.Parallel()

	c, _ := pseudoEditorRig(t, nil)
	id := fid(11).String()
	c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {"Second"}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
	body := c.do("GET", "/admin/entities/"+id+"/versions/compare?from=1&to=0", "owner-token", nil, nil).Body.String()
	wantAt(t, body, `hm-badge--warning">`+badgeDot, "Changed", "</span>")
}

func TestBranchChangeBadgesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	view := &View{loc: pseudoL(t)}
	out, err := newPartialAdmin(t).RenderPartial("hm/branchchange", map[string]any{
		"V": view,
		"C": &branchItemView{Label: "Home", Mark: &ui.Badge{Label: "Edited"}, Open: true, Diff: &branchDiff{Rows: []diffRow{{Path: "title", Kind: "added"}, {Path: "body", Kind: "removed"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, en := range []string{"Added", "Removed"} {
		if !strings.Contains(s, badgeDot+i18ntest.Pseudo(en)+"</span>") {
			t.Errorf("missing pseudo %q badge in %s", en, s)
		}
	}
}

func TestVersionsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	two := 2
	c, control := pseudoEditorRig(t, func(c *contentRig) {
		c.a.deps.VersionRetention = &fakeVersionRetention{keep: 50, years: &two}
	})
	id := fid(11).String()
	for _, s := range []string{"Second summary", "Third summary"} {
		c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {s}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
	}
	body := c.do("GET", "/admin/entities/"+id+"/versions", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Versions, oldest first", "Compare versions", "Live content", "Compare with current", "Back to details", "Summary", "Change this in")
	for en, args := range map[string][]i18n.Arg{
		"Versions of {name}":   {i18n.A("name", "Alpha service")},
		"v{version} (current)": {i18n.A("version", "3")},
		"The content becomes version {version} again. The current content is kept as a new version, so nothing is lost.": {i18n.A("version", "1")},
		"Settings {sep} Publishing": {i18n.A("sep", ">")},
		"version {version}":         {i18n.A("version", "2")},
	} {
		if want := strings.ReplaceAll(i18n.Format(i18ntest.Pseudo(en), args...), ">", "&gt;"); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if want := i18n.Format(i18ntest.Pseudo("Keeps the last {n} draft versions of each item."), i18n.N(50)); !strings.Contains(body, want) {
		t.Errorf("missing the rule %q", want)
	}
	// the crumb and the words other pages share are anchored to their markup
	wantAt(t, body, `<li><a href="/admin/entities">`, "Content", `</a></li><li><a href="/admin/entities/`+id+`">`)
	if want := `<option value="0">` + i18n.Format(i18ntest.Pseudo("v{version} (current)"), i18n.A("version", "3")) + "</option>"; !strings.Contains(body, want) {
		t.Errorf("missing the compare option %q", want)
	}
}

func TestVersionsRuleFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	l := pseudoL(t)
	one, many := 1, 2
	keep := func(n int) string {
		return i18n.Format(i18ntest.Pseudo("Keeps the last {n} draft versions of each item."), i18n.N(n))
	}
	for _, c := range []struct {
		keep  int
		years *int
		want  string
	}{
		{1, &one, keep(1) + " " + i18n.Format(i18ntest.Pseudo("Versions that were live are kept for {n} year."), i18n.N(1))},
		{50, &many, keep(50) + " " + i18n.Format(i18ntest.Pseudo("Versions that were live are kept for {n} years."), i18n.N(2))},
		{50, nil, keep(50) + " " + i18ntest.Pseudo("Versions that were live are kept forever.")},
	} {
		if got := versionsRule(l, c.keep, c.years); got != c.want {
			t.Errorf("versionsRule(%d, %v) = %q, want %q", c.keep, c.years, got, c.want)
		}
	}
}

func TestVersionCompareFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	id := fid(11).String()
	edit := func(c *contentRig) {
		for _, s := range []string{"Second summary", "Third summary"} {
			c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {s}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
		}
	}
	en := newContentRig(t)
	edit(en)
	english := en.do("GET", "/admin/entities/"+id+"/versions/compare?from=1&to=0", "owner-token", nil, nil).Body.String()
	m := regexp.MustCompile(`(\d+) unchanged fields? (?:is|are) not shown`).FindStringSubmatch(english)
	if m == nil {
		t.Fatal("the English page has no unchanged line")
	}
	same, _ := strconv.Atoi(m[1])

	c, control := pseudoEditorRig(t, nil)
	edit(c)
	body := c.do("GET", "/admin/entities/"+id+"/versions/compare?from=1&to=0", "owner-token", nil, nil).Body.String()
	v1 := i18n.Format(i18ntest.Pseudo("v{version}"), i18n.A("version", "1"))
	v3 := i18n.Format(i18ntest.Pseudo("v{version} (current)"), i18n.A("version", "3"))
	unchanged := "{n} unchanged fields are not shown."
	if same == 1 {
		unchanged = "{n} unchanged field is not shown."
	}
	for want, name := range map[string]string{
		i18n.Format(i18ntest.Pseudo("Comparing {from} → {to}"), i18n.A("from", v1), i18n.A("to", v3)):             "the title",
		i18n.Format(i18ntest.Pseudo("Compare {from} and {to}"), i18n.A("from", v1), i18n.A("to", v3)):             "the page title",
		i18n.Format(i18ntest.Pseudo("Differences between {from} and {to}"), i18n.A("from", v1), i18n.A("to", v3)): "the caption",
		i18n.Format(i18ntest.Pseudo(unchanged), i18n.N(same)):                                                     "the unchanged line",
		i18ntest.Pseudo("Restore this version"):                                                                   "the restore button",
		i18ntest.Pseudo("Back to versions"):                                                                       "the back button",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s %q", name, want)
		}
	}
	wantOwn(t, body, control, "Differences")
	wantAt(t, body, `<th scope="col">`, "Field", "</th>")

	body = c.do("GET", "/admin/entities/"+id+"/versions/1", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Content of this version", "Back to versions", "Compare with current")
	if want := i18n.Format(i18ntest.Pseudo("Version {label}"), i18n.A("label", v1)); !strings.Contains(body, want) {
		t.Errorf("missing the heading %q", want)
	}
	if want := i18n.Format(i18ntest.Pseudo("Version {label} of {name}"), i18n.A("label", v1), i18n.A("name", "Alpha service")); !strings.Contains(body, want) {
		t.Errorf("missing the page title %q", want)
	}
	wantAt(t, body, `<th scope="col">`, "Value", "</th>")

	missing := c.do("GET", "/admin/entities/"+id+"/versions/42", "owner-token", nil, nil).Body.String()
	wantAll(t, missing, "Version not found", "That version no longer exists.", "Back to versions")
}

func TestCompareLayoutFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	r := newVersionsRig(t)
	pseudoDefault(t, r.rig)
	body := r.compare(t, "2", "0")
	v2 := i18n.Format(i18ntest.Pseudo("v{version}"), i18n.A("version", "2"))
	v3 := i18n.Format(i18ntest.Pseudo("v{version} (current)"), i18n.A("version", "3"))
	pos := func(n string) i18n.Arg { return i18n.A("pos", n) }
	for name, want := range map[string]string{
		"the caption":      i18n.Format(i18ntest.Pseudo("Layout changes between {from} and {to}"), i18n.A("from", v2), i18n.A("to", v3)),
		"moved":            i18n.Format(i18ntest.Pseudo("to the top level, position {pos}"), pos("1")),
		"added":            i18n.Format(i18ntest.Pseudo("in the top level, position {pos}"), pos("3")),
		"removed":          i18n.Format(i18ntest.Pseudo("from the top level, position {pos}"), pos("2")),
		"a detail":         i18n.Format(i18ntest.Pseudo("{name}: “{old}” → “{new}”"), i18n.A("name", "text"), i18n.A("old", "Welcome"), i18n.A("new", "Hello")),
		"the node restore": i18n.Format(i18ntest.Pseudo("Restore this node from v{version}"), i18n.A("version", "2")),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s %q", name, want)
		}
	}
	wantAt(t, body, `<th scope="col">`, "Layout changes", "</th>")
	wantAt(t, body, `<th scope="col">`, "Details", "</th>")
	if strings.Contains(body, "position 1") || strings.Contains(body, "Restore this node") {
		t.Error("English layout text leaked under a pack")
	}
}

func TestCompareMoreFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	for _, extra := range []int{1, 3} {
		r := newVersionsRig(t)
		pseudoDefault(t, r.rig)
		var nodes []string
		for i := 0; i < 200+extra; i++ {
			nodes = append(nodes, `{"id":"n-`+string(rune('a'+i/26))+string(rune('a'+i%26))+`","t":"text","p":{"text":"t"}}`)
		}
		r.setDoc(t, `{"v":2,"nodes":[`+strings.Join(nodes, ",")+`]}`)
		r.setDoc(t, `{"v":2,"nodes":[]}`)
		body := r.compare(t, "4", "0")
		want := i18n.Format(i18ntest.Pseudo("and {n} more change"+map[bool]string{true: "", false: "s"}[extra == 1]+"."), i18n.N(extra))
		if !strings.Contains(body, want) {
			t.Errorf("more=%d: missing %q", extra, want)
		}
	}
}

func TestLayoutDetailsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	l := pseudoL(t)
	got := fieldDetails(l, builder.NodeChange{TypeFrom: "text", T: "heading",
		Props:  []builder.FieldChange{{Key: "a", Kind: builder.DiffAdded, New: "1"}, {Key: "b", Kind: builder.DiffRemoved, Old: "2"}},
		Binds:  []builder.FieldChange{{Key: "k", Kind: builder.DiffChanged, Old: "x", New: "y"}},
		Styles: []builder.FieldChange{{Key: "color", Kind: builder.DiffAdded, New: "red"}}})
	data := i18n.Format(i18ntest.Pseudo("data {key}"), i18n.A("key", "k"))
	style := i18n.Format(i18ntest.Pseudo("style {key}"), i18n.A("key", styleKeyTitle("color")))
	want := []string{
		i18n.Format(i18ntest.Pseudo("Type: {from} → {to}"), i18n.A("from", "text"), i18n.A("to", "heading")),
		i18n.Format(i18ntest.Pseudo("{name}: set to “{value}”"), i18n.A("name", "a"), i18n.A("value", "1")),
		i18n.Format(i18ntest.Pseudo("{name}: cleared (was “{value}”)"), i18n.A("name", "b"), i18n.A("value", "2")),
		i18n.Format(i18ntest.Pseudo("{name}: set to “{value}”"), i18n.A("name", style), i18n.A("value", "red")),
		i18n.Format(i18ntest.Pseudo("{name}: “{old}” → “{new}”"), i18n.A("name", data), i18n.A("old", "x"), i18n.A("new", "y")),
	}
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Errorf("detail %d = %v, want %q", i, got, w)
		}
	}
}

// flashOfRedirect is the message the redirect rec sets as a flash.
func flashOfRedirect(t *testing.T, a *Admin, rec *httptest.ResponseRecorder) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	f := a.takeFlash(httptest.NewRecorder(), req)
	if f == nil {
		t.Fatalf("no flash after %d", rec.Code)
	}
	return f.Message
}

func TestVersionRestoreFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	id := fid(11).String()
	c, control := pseudoEditorRig(t, nil)
	for _, s := range []string{"Second summary", "Third summary"} {
		c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {s}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
	}
	body := c.do("GET", "/admin/entities/"+id+"/versions/1/restore", "owner-token", nil, nil).Body.String()
	if want := i18n.Format(i18ntest.Pseudo("Restore version {version} of “{name}”?"), i18n.A("version", "1"), i18n.A("name", "Alpha service")); !strings.Contains(body, want) {
		t.Errorf("missing the confirm title %q", want)
	}
	wantOwn(t, body, control, "The content becomes this version again. The current content is kept as a new version, so nothing is lost.")
	rec := c.post("/admin/entities/"+id+"/versions/1/restore", url.Values{})
	if rec.Code != 303 {
		t.Fatalf("restore = %d", rec.Code)
	}
	if got, want := flashOfRedirect(t, c.a, rec), i18n.Format(i18ntest.Pseudo("Restored version {version}."), i18n.A("version", "1")); got != want {
		t.Errorf("flash = %q, want %q", got, want)
	}
	rec = c.post("/admin/entities/"+id+"/versions/99/restore", url.Values{})
	wantAll(t, rec.Body.String(), "Version not found", "That version no longer exists.", "Back to versions")
}

func TestVersionRestoreNodeFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	// a stale comparison
	r := newVersionsRig(t)
	pseudoDefault(t, r.rig)
	code, body := r.restore("owner-token", "2", "stats", baseForm("1"), nil)
	if code != 409 {
		t.Fatalf("stale = %d", code)
	}
	wantAll(t, body, "This page changed since you opened the comparison", "Nothing was restored. Open the comparison again to see the current page.", "Back to versions")
	code, body = r.restore("owner-token", "2", "nope", baseForm("3"), nil)
	if code != 404 {
		t.Fatalf("missing node = %d", code)
	}
	wantAll(t, body, "Node not found")
	if want := i18n.Format(i18ntest.Pseudo("That node is not in version {version}."), i18n.A("version", "2")); !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}

	// the node comes back
	rec := r.do("POST", r.url(r.page, "/versions/2/nodes/stats/restore"), "owner-token", baseForm("3"), nil)
	want := i18n.Format(i18ntest.Pseudo("Restored “{name}” from version {version}."), i18n.A("name", "stats"), i18n.A("version", "2"))
	if rec.Code != 303 {
		t.Fatalf("restore = %d", rec.Code)
	}
	if got := flashOfRedirect(t, r.a, rec); got != want {
		t.Errorf("flash = %q, want %q", got, want)
	}

	// the old parent is gone: the moved sentence, not the plain one
	r = newVersionsRig(t)
	pseudoDefault(t, r.rig)
	r.setDoc(t, `{"v":2,"nodes":[{"id":"p","t":"container","c":[{"id":"x","t":"text","p":{"text":"Ex"}}]}]}`)
	r.setDoc(t, `{"v":2,"nodes":[{"id":"a","t":"text","p":{"text":"a"}}]}`)
	rec = r.do("POST", r.url(r.page, "/versions/4/nodes/x/restore"), "owner-token", baseForm("5"), nil)
	if rec.Code != 303 {
		t.Fatalf("moved restore = %d", rec.Code)
	}
	moved := i18n.Format(i18ntest.Pseudo("Restored “{name}” from version {version}. Its old parent is gone, so it was put at the end of the top level."), i18n.A("name", "Ex"), i18n.A("version", "4"))
	if got := flashOfRedirect(t, r.a, rec); got != moved {
		t.Errorf("flash = %q, want %q", got, moved)
	}

	// an id collision
	r = newVersionsRig(t)
	pseudoDefault(t, r.rig)
	r.setDoc(t, `{"v":2,"nodes":[{"id":"hero","t":"container","c":[{"id":"s2","t":"text","p":{"text":"other"}}]}]}`)
	rec = r.do("POST", r.url(r.page, "/versions/2/nodes/stats/restore"), "owner-token", baseForm("4"), nil)
	collide := i18n.Format(i18ntest.Pseudo("That node cannot be restored: an id of the restored node is used by a different node ({id}). Nothing was changed."), i18n.A("id", "s2"))
	if got := flashOfRedirect(t, r.a, rec); got != collide {
		t.Errorf("flash = %q, want %q", got, collide)
	}
}
