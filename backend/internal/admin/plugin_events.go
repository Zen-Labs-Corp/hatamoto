package admin

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/pluginevents"
)

// mountPluginEvents registers the Events tab of a plugin and its two actions.
func (a *Admin) mountPluginEvents(owner *httpx.Group) {
	owner.HandleFunc("GET /plugins/{name}/events", a.handlePluginEvents)
	owner.HandleFunc("POST /plugins/{name}/events/link", a.handlePluginEventLink)
	owner.HandleFunc("POST /plugins/{name}/events/retry", a.handlePluginEventRetry)
}

// eventLink is one emitter-to-subscriber link and the events it carries.
type eventLink struct {
	ID                  string
	Emitter, Subscriber string
	Events              []string
	On                  bool
	Label               string
}

type pluginEventsData struct {
	pluginHead
	Sends        []string
	SendsTo      []eventLink
	ReceivesFrom []eventLink
	// Receives is set when the plugin listens to events: the delivery counts
	// and the retry button belong to it.
	Receives    bool
	Counts      pluginevents.Counts
	LinkAction  string
	RetryAction string
}

// eventEmitter is the plugin part of an event name ("<plugin>.<event>").
func eventEmitter(event string) string {
	emitter, _, _ := strings.Cut(event, ".")
	return emitter
}

// eventPlugin finds the plugin of an Events request; it answers the error page
// itself when the plugin is missing or neither emits nor listens.
func (a *Admin) eventPlugin(w http.ResponseWriter, r *http.Request) (PluginAdmin, PluginInfo, bool) {
	pa, ok := a.pluginAdmin(w, r)
	if !ok {
		return nil, PluginInfo{}, false
	}
	if a.deps.Growth.PluginEvents == nil {
		a.unavailable(w, r, "Events")
		return nil, PluginInfo{}, false
	}
	p, found := a.findPlugin(pa, r.PathValue("name"))
	if !found || len(p.Emits)+len(p.Subscribes) == 0 {
		a.ErrorBack(w, r, http.StatusNotFound, "Plugin not found", "That plugin is not installed, or it sends and receives no events.", a.adminPath+"/plugins", "Back to plugins")
		return nil, PluginInfo{}, false
	}
	return pa, p, true
}

// eventLinks lists the links of p: the installed plugins that listen to its
// events and the installed plugins whose events it listens to.
func eventLinks(p PluginInfo, all []PluginInfo, off map[[2]string]bool) (sendsTo, receivesFrom []eventLink) {
	for _, q := range all {
		if q.Name == p.Name {
			continue
		}
		if evs := eventsOf(q.Subscribes, p.Name); len(evs) > 0 {
			sendsTo = append(sendsTo, newEventLink(p.Name, q.Name, evs, off))
		}
		if evs := eventsOf(p.Subscribes, q.Name); len(evs) > 0 {
			receivesFrom = append(receivesFrom, newEventLink(q.Name, p.Name, evs, off))
		}
	}
	return sendsTo, receivesFrom
}

// eventsOf is the part of names whose emitter is the given plugin.
func eventsOf(names []string, emitter string) []string {
	var out []string
	for _, n := range names {
		if eventEmitter(n) == emitter {
			out = append(out, n)
		}
	}
	return out
}

func newEventLink(emitter, subscriber string, events []string, off map[[2]string]bool) eventLink {
	return eventLink{Emitter: emitter, Subscriber: subscriber, Events: events, On: !off[[2]string{emitter, subscriber}]}
}

func (a *Admin) handlePluginEvents(w http.ResponseWriter, r *http.Request) {
	pa, p, ok := a.eventPlugin(w, r)
	if !ok {
		return
	}
	store := a.deps.Growth.PluginEvents
	off, err := store.LinksOff(r.Context(), p.Name)
	if err != nil {
		a.serverError(w, r, "The event links could not be loaded", err)
		return
	}
	d := pluginEventsData{pluginHead: a.newPluginHead(r, p, "events", true), Sends: p.Emits, Receives: len(p.Subscribes) > 0,
		LinkAction: a.pluginURL(p.Name, "events/link"), RetryAction: a.pluginURL(p.Name, "events/retry")}
	d.SendsTo, d.ReceivesFrom = eventLinks(p, pa.Plugins(), off)
	for i := range d.SendsTo {
		d.SendsTo[i].ID, d.SendsTo[i].Label = "send-"+strconv.Itoa(i), "Send to "+d.SendsTo[i].Subscriber
	}
	for i := range d.ReceivesFrom {
		d.ReceivesFrom[i].ID, d.ReceivesFrom[i].Label = "receive-"+strconv.Itoa(i), "Receive from "+d.ReceivesFrom[i].Emitter
	}
	if d.Receives {
		if d.Counts, err = store.Counts(r.Context(), p.Name); err != nil {
			a.serverError(w, r, "The delivery counts could not be loaded", err)
			return
		}
	}
	v := a.NewView(w, r, p.Name+" events")
	v.Width = "narrow"
	v.Crumbs = []Crumb{{Label: "Plugins", Href: a.adminPath + "/plugins"}, {Label: p.Name, Href: a.pluginURL(p.Name, "settings")}, {Label: "Events"}}
	v.Data = d
	a.Render(w, r, http.StatusOK, "plugins/events", v)
}

// handlePluginEventLink switches one link on or off. One side of the link is
// the plugin of the page; both sides must be installed.
func (a *Admin) handlePluginEventLink(w http.ResponseWriter, r *http.Request) {
	pa, p, ok := a.eventPlugin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	emitter, subscriber := r.PostForm.Get("emitter"), r.PostForm.Get("subscriber")
	on := r.PostForm.Get("on") == "true"
	sendsTo, receivesFrom := eventLinks(p, pa.Plugins(), nil)
	if !slices.ContainsFunc(append(sendsTo, receivesFrom...), func(l eventLink) bool {
		return l.Emitter == emitter && l.Subscriber == subscriber
	}) {
		a.ErrorBack(w, r, http.StatusNotFound, "Link not found", "No installed plugins are linked that way.", a.pluginURL(p.Name, "events"), "Back to events")
		return
	}
	if err := a.deps.Growth.PluginEvents.SetLink(r.Context(), emitter, subscriber, on); err != nil {
		a.serverError(w, r, "The event link could not be saved", err)
		return
	}
	a.audit(r, "plugin.event_link", "plugin:"+p.Name, map[string]any{"emitter": emitter, "subscriber": subscriber, "on": on})
	state := "off"
	if on {
		state = "on"
	}
	a.SetFlash(w, r, "success", "Events from "+emitter+" to "+subscriber+" are "+state+".")
	http.Redirect(w, r, a.pluginURL(p.Name, "events"), http.StatusSeeOther)
}

// handlePluginEventRetry puts the plugin's failed deliveries back in the queue.
func (a *Admin) handlePluginEventRetry(w http.ResponseWriter, r *http.Request) {
	_, p, ok := a.eventPlugin(w, r)
	if !ok {
		return
	}
	n, err := a.deps.Growth.PluginEvents.RetryDead(r.Context(), p.Name)
	if err != nil {
		a.serverError(w, r, "The failed events could not be retried", err)
		return
	}
	a.audit(r, "plugin.event_retry", "plugin:"+p.Name, map[string]any{"count": n})
	a.SetFlash(w, r, "success", strconv.Itoa(n)+" failed events are waiting to be delivered again.")
	http.Redirect(w, r, a.pluginURL(p.Name, "events"), http.StatusSeeOther)
}
