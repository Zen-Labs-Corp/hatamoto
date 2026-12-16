package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/pluginevents"
)

type fakeEventStore struct {
	off    map[[2]string]bool
	counts pluginevents.Counts
	set    [][3]string // emitter, subscriber, on
	retry  []string
}

func (f *fakeEventStore) LinksOff(context.Context, string) (map[[2]string]bool, error) {
	return f.off, nil
}
func (f *fakeEventStore) SetLink(_ context.Context, emitter, subscriber string, on bool) error {
	f.set = append(f.set, [3]string{emitter, subscriber, map[bool]string{true: "on", false: "off"}[on]})
	return nil
}
func (f *fakeEventStore) Counts(context.Context, string) (pluginevents.Counts, error) {
	return f.counts, nil
}
func (f *fakeEventStore) RetryDead(_ context.Context, subscriber string) (int, error) {
	f.retry = append(f.retry, subscriber)
	return f.counts.Failed, nil
}

var eventPlugins = []PluginInfo{
	{Name: "emitter", Version: "1.0.0", Loaded: true, Emits: []string{"emitter.created"}},
	{Name: "receiver", Version: "1.0.0", Loaded: true, Subscribes: []string{"emitter.created", "missing.gone"}},
	{Name: "quiet", Version: "1.0.0", Loaded: true},
}

func newEventsRig(t *testing.T, fs *fakeEventStore) *rig {
	t.Helper()
	return newRig(t, func(d *Deps) {
		d.Growth.Plugins = &fakePlugins{settings: map[string]map[string]any{}, list: eventPlugins}
		d.Growth.PluginEvents = fs
	})
}

func TestPluginEventsTab(t *testing.T) {
	t.Parallel()

	fs := &fakeEventStore{off: map[[2]string]bool{{"emitter", "receiver"}: true}, counts: pluginevents.Counts{Delivered: 5, Waiting: 2, Failed: 3}}
	g := newEventsRig(t, fs)

	rec := g.do("GET", "/admin/plugins/receiver/events", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("receiver tab: %d", rec.Code)
	}
	for _, want := range []string{
		`aria-current="page">Events`, "Receive from emitter", "emitter.created", `name="emitter" value="emitter"`, `name="subscriber" value="receiver"`,
		`action="/admin/plugins/receiver/events/link"`, "Delivered", "Failed (dead letter)", "Retry failed", `action="/admin/plugins/receiver/events/retry"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("receiver tab lacks %q", want)
		}
	}
	if strings.Contains(body, "missing") {
		t.Error("an event of a plugin that is not installed is listed")
	}
	if strings.Contains(body, "checked") {
		t.Error("the link is off, the switch must not be checked")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}

	body = g.do("GET", "/admin/plugins/emitter/events", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Send to receiver", "<code>emitter.created</code>"} {
		if !strings.Contains(body, want) {
			t.Errorf("emitter tab lacks %q", want)
		}
	}
	if strings.Contains(body, "checked") {
		t.Error("the same link is off on the emitter page too")
	}
	if strings.Contains(body, "Retry failed") {
		t.Error("a plugin that listens to nothing has no delivery card")
	}
}

func TestPluginEventsTabHidden(t *testing.T) {
	t.Parallel()

	g := newEventsRig(t, &fakeEventStore{})
	if body := g.do("GET", "/admin/plugins/quiet/settings", "owner-token", nil, nil).Body.String(); strings.Contains(body, "/plugins/quiet/events") {
		t.Error("a plugin without events has an Events tab")
	}
	if body := g.do("GET", "/admin/plugins/emitter/settings", "owner-token", nil, nil).Body.String(); !strings.Contains(body, "/plugins/emitter/events") {
		t.Error("a plugin that emits has no Events tab")
	}
	if rec := g.do("GET", "/admin/plugins/quiet/events", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("quiet events: %d", rec.Code)
	}
}

func TestPluginEventLinkSwitch(t *testing.T) {
	t.Parallel()

	fs := &fakeEventStore{}
	g := newEventsRig(t, fs)
	form := func(emitter, subscriber, on string) url.Values {
		return url.Values{"emitter": {emitter}, "subscriber": {subscriber}, "on": {on}}
	}
	if rec := g.do("POST", "/admin/plugins/receiver/events/link", "editor-token", form("emitter", "receiver", "false"), nil); rec.Code != 403 || len(fs.set) != 0 {
		t.Fatalf("editor: %d %v", rec.Code, fs.set)
	}
	rec := g.do("POST", "/admin/plugins/receiver/events/link", "owner-token", form("emitter", "receiver", "false"), nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/plugins/receiver/events" {
		t.Fatalf("switch off: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(fs.set) != 1 || fs.set[0] != [3]string{"emitter", "receiver", "off"} {
		t.Fatalf("set = %v", fs.set)
	}
	// The same link from the emitter's page, switched on again.
	g.do("POST", "/admin/plugins/emitter/events/link", "owner-token", form("emitter", "receiver", "true"), nil)
	if len(fs.set) != 2 || fs.set[1] != [3]string{"emitter", "receiver", "on"} {
		t.Fatalf("set = %v", fs.set)
	}
	// A pair that does not include the page's plugin, or is not linked, is refused.
	for _, f := range []url.Values{form("emitter", "receiver", "false"), form("emitter", "quiet", "false"), form("missing", "receiver", "false")} {
		path := "/admin/plugins/quiet/events/link"
		if rec := g.do("POST", path, "owner-token", f, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%v on quiet: %d", f, rec.Code)
		}
	}
	if rec := g.do("POST", "/admin/plugins/receiver/events/link", "owner-token", form("missing", "receiver", "false"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("not installed emitter: %d", rec.Code)
	}
	if len(fs.set) != 2 {
		t.Errorf("a refused link was stored: %v", fs.set)
	}
}

func TestPluginEventRetry(t *testing.T) {
	t.Parallel()

	fs := &fakeEventStore{counts: pluginevents.Counts{Failed: 3}}
	g := newEventsRig(t, fs)
	if rec := g.do("POST", "/admin/plugins/receiver/events/retry", "editor-token", url.Values{}, nil); rec.Code != 403 || len(fs.retry) != 0 {
		t.Fatalf("editor: %d %v", rec.Code, fs.retry)
	}
	rec := g.do("POST", "/admin/plugins/receiver/events/retry", "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || len(fs.retry) != 1 || fs.retry[0] != "receiver" {
		t.Fatalf("retry: %d %v", rec.Code, fs.retry)
	}
}
