package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

// The Events Calendar keeps an event as a post whose date, place and cost sit
// in post meta: an export file holds them, the core REST API does not, and it
// also hides the events that are over. The plugin's own REST route lists all of
// them. Hatamoto has no calendar, so the details become the first lines of the
// event's text, where visitors see them and the owner can edit them.

const (
	eventType          = "tribe_events"
	eventVenueType     = "tribe_venue"
	eventOrganizerType = "tribe_organizer"
	// eventArchiveSlug is the plugin's own address of its list of events. The
	// types route only says that there is a list, not where.
	eventArchiveSlug = "events"
	eventRoute       = "/tribe/events/v1/events"
	eventTimeLayout  = "2006-01-02 15:04:05"
	maxListedEvents  = 5
)

// EventInfo is what The Events Calendar says about an event. The times are the
// local ones, as the owner typed them.
type EventInfo struct {
	Start, End string
	AllDay     bool
	Timezone   string
	Venue      string // name and address on one line
	Cost       string
}

// eventRepeatRe matches the address of one date of a repeating event.
var eventRepeatRe = regexp.MustCompile(`/\d{4}-\d{2}-\d{2}(/\d+)?/?$`)

// restEvent is an event as the plugin's REST route gives it. The venue is an
// object, or an empty list for none.
type restEvent struct {
	ID       int            `json:"id"`
	URL      string         `json:"url"`
	Title    string         `json:"title"`
	AllDay   bool           `json:"all_day"`
	Start    string         `json:"start_date"`
	End      string         `json:"end_date"`
	Timezone string         `json:"timezone"`
	Cost     string         `json:"cost"`
	Venue    jsontext.Value `json:"venue"`
}

func (e restEvent) info() *EventInfo {
	var v struct {
		Venue         string `json:"venue"`
		Address       string `json:"address"`
		City          string `json:"city"`
		StateProvince string `json:"stateprovince"`
		Zip           string `json:"zip"`
		Country       string `json:"country"`
	}
	_ = jsonx.Unmarshal(e.Venue, &v, remoteOpts)
	return &EventInfo{Start: e.Start, End: e.End, AllDay: e.AllDay, Timezone: e.Timezone, Cost: htmlText(e.Cost),
		Venue: venueLine(v.Venue, v.Address, v.City, v.StateProvince, v.Zip, v.Country)}
}

// venueLine joins the parts of an address that are set.
func venueLine(name, address, city, state, zip, country string) string {
	var parts []string
	for _, p := range []string{name, address, city, strings.TrimSpace(state + " " + zip), country} {
		if p = strings.TrimSpace(htmlText(p)); p != "" && !slices.Contains(parts, p) {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// loadEvents reads the event details over REST and adds the events that are
// over, which the core route leaves out. add takes an item of the core route;
// q is the query the other items were read with.
func (s *RESTSource) loadEvents(ctx context.Context, d *Dump, base string, q url.Values, add func(jsontext.Value) error) {
	have := map[string]bool{}
	for _, it := range d.Items {
		if it.Type == eventType {
			have[it.ID] = true
		}
	}
	infos := map[string]*EventInfo{}
	var missing []restEvent
	repeats := 0
	// The plugin refuses 1970-01-01: it reads it as no date at all.
	eq := url.Values{"per_page": {"50"}, "start_date": {"1971-01-01"}, "end_date": {"2100-01-01"}}
	for page := 1; ; page++ {
		var res struct {
			Events []restEvent `json:"events"`
			Pages  int         `json:"total_pages"`
		}
		eq.Set("page", strconv.Itoa(page))
		if _, err := s.c.JSON(ctx, eventRoute, eq, &res); err != nil {
			var he *HTTPError
			if page == 1 && errors.As(err, &he) && he.Status == 404 && len(have) == 0 {
				return // the plugin answers 404 for a calendar without events
			}
			why := "it could not be reached"
			if he != nil || errors.As(err, &he) {
				why = fmt.Sprintf("it answered HTTP %d", he.Status)
			}
			d.Warnings = append(d.Warnings, "The Events Calendar did not give the full list of events ("+why+"): events that are over may be missing here. An export file of the old site holds all of them.")
			break
		}
		for _, e := range res.Events {
			id := strconv.Itoa(e.ID)
			if infos[id] != nil {
				continue
			}
			if !have[id] && eventRepeatRe.MatchString(pathOf(e.URL)) {
				repeats++
				continue
			}
			infos[id] = e.info()
			if !have[id] {
				missing = append(missing, e)
			}
		}
		if len(res.Events) == 0 || page >= res.Pages || page >= s.opts.MaxItems/50+1 {
			break
		}
	}
	one := cloneValues(q)
	one.Del("status")
	var failed []string
	for _, e := range missing {
		var raw jsontext.Value
		_, err := s.c.JSON(ctx, "/wp/v2/"+base+"/"+strconv.Itoa(e.ID), one, &raw)
		if err == nil {
			err = add(raw)
		}
		if err != nil {
			failed = append(failed, strconv.Quote(htmlText(e.Title)))
		}
	}
	if len(failed) > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s could not be read from the old site and %s missing here: %s",
			plural(len(failed), "event that is over", "events that are over"), pluralIsAre(len(failed)), listCapped(failed, maxListedEvents)))
	}
	if repeats > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s of repeating events not imported: each repeating event is one page with its first date", plural(repeats, "further date", "further dates")))
	}
	for i := range d.Items {
		it := &d.Items[i]
		if it.Type != eventType {
			continue
		}
		it.Event = infos[it.ID]
		if it.Event == nil && s.c.Authed() { // drafts and private events are not in the list
			var e restEvent
			if _, err := s.c.JSON(ctx, eventRoute+"/"+it.ID, nil, &e); err == nil && e.Start != "" {
				it.Event = e.info()
			}
		}
	}
}

func pluralIsAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// eventArchive says where the old site lists its events. It asks the site, as
// an owner can change the address and the types route does not name it.
func (s *RESTSource) eventArchive(ctx context.Context, d *Dump) {
	for i := range d.Detect.CustomTypes {
		ct := &d.Detect.CustomTypes[i]
		if ct.Slug != eventType || !ct.HasArchive || ct.ArchiveSlug != "" || pageAt(d.Items, "/"+eventArchiveSlug, d.Site.HomePath) {
			continue
		}
		_, _, final, err := s.c.doFinal(ctx, d.Site.URL+"/"+eventArchiveSlug+"/", 4<<20)
		if err == nil && final != nil && strings.HasSuffix(normPath(final.Path), "/"+eventArchiveSlug) {
			ct.ArchiveSlug = eventArchiveSlug
		}
	}
}

// wxrEvents reads the event details of an export file from post meta. Call it
// while the venues are still among the items.
func wxrEvents(d *Dump) {
	venues := map[string]string{}
	for _, it := range d.Items {
		if m := it.Meta; it.Type == eventVenueType {
			venues[it.ID] = venueLine(it.Title, m["_VenueAddress"], m["_VenueCity"],
				firstNonEmpty(m["_VenueStateProvince"], m["_VenueState"], m["_VenueProvince"]), m["_VenueZip"], m["_VenueCountry"])
		}
	}
	lostVenue := 0
	for i := range d.Items {
		it := &d.Items[i]
		if it.Type != eventType || it.Meta["_EventStartDate"] == "" {
			continue
		}
		m := it.Meta
		it.Event = &EventInfo{Start: m["_EventStartDate"], End: m["_EventEndDate"], AllDay: m["_EventAllDay"] == "yes" || m["_EventAllDay"] == "1",
			Timezone: m["_EventTimezone"], Cost: eventCost(m)}
		if id := m["_EventVenueID"]; id != "" && id != "0" {
			if it.Event.Venue = venues[id]; it.Event.Venue == "" {
				lostVenue++
			}
		}
	}
	if lostVenue > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s here without its place: the venue is not in the export file. Export all content, or add the place by hand", plural(lostVenue, "event is", "events are")))
	}
	for i := range d.Detect.CustomTypes {
		ct := &d.Detect.CustomTypes[i]
		if ct.Slug != eventType {
			continue
		}
		ct.Name = "Events"
		// The file does not say where the list is. Events at the plugin's own
		// address, /event/<slug>, mean that its settings were left alone.
		if itemsShare(d.Items, eventType, "/event", d.Site.HomePath) && !pageAt(d.Items, "/"+eventArchiveSlug, d.Site.HomePath) {
			ct.HasArchive, ct.ArchiveGuess, ct.ArchiveSlug = true, false, eventArchiveSlug
		}
	}
}

// eventCost is the cost as the plugin shows it: the currency symbol goes with a
// number, not with words such as "Free".
func eventCost(m map[string]string) string {
	cost := strings.TrimSpace(htmlText(m["_EventCost"]))
	sym := strings.TrimSpace(htmlText(m["_EventCurrencySymbol"]))
	if cost == "" || sym == "" || strings.Contains(cost, sym) {
		return cost
	}
	if _, err := strconv.ParseFloat(strings.ReplaceAll(cost, ",", ""), 64); err != nil {
		return cost
	}
	if m["_EventCurrencyPosition"] == "suffix" {
		return cost + sym
	}
	return sym + cost
}

// placeEvents writes the details into the text of each event and tells the
// owner what comes across and what does not.
func placeEvents(d *Dump) {
	zones := map[string]int{}
	total := 0
	for _, it := range d.Items {
		if it.Type == eventType && it.Status != wpTrash {
			total++
			if it.Event != nil {
				zones[it.Event.Timezone]++
			}
		}
	}
	if total == 0 {
		return
	}
	home := d.Site.Timezone
	if home == "" { // an export file does not say: the zone most events are in
		for _, z := range sortedKeys(zones) {
			if zones[z] > zones[home] {
				home = z
			}
		}
	}
	var undated []string
	for i := range d.Items {
		it := &d.Items[i]
		if it.Type != eventType || it.Status == wpTrash {
			continue
		}
		when := ""
		if it.Event != nil {
			when = eventWhen(*it.Event, d.Site.Language)
		}
		if when == "" {
			undated = append(undated, strconv.Quote(firstNonEmpty(it.Title, it.Slug, it.ID)))
			continue
		}
		if z := it.Event.Timezone; z != "" && home != "" && z != home && !it.Event.AllDay {
			when += " (" + z + ")"
		}
		// An event made of the plugin's blocks shows its date in the text already.
		if !strings.Contains(it.Content, "tribe-events-schedule__datetime") {
			lines := []string{"<strong>" + html.EscapeString(when) + "</strong>"}
			for _, l := range []string{it.Event.Venue, it.Event.Cost} {
				if l != "" {
					lines = append(lines, html.EscapeString(l))
				}
			}
			it.Content = "<p>" + strings.Join(lines, "<br>") + "</p>\n\n" + it.Content
		}
		if strings.TrimSpace(it.Excerpt) == "" {
			it.Excerpt = when // what a list of events shows of each
		}
	}
	gone := map[string]bool{}
	for _, it := range d.Items {
		if (it.Type == eventVenueType || it.Type == eventOrganizerType) && it.Link != "" {
			gone[urlKey(it.Link)] = true
		}
	}
	d.OldURLs = slices.DeleteFunc(d.OldURLs, func(u string) bool { return gone[urlKey(u)] })

	line := fmt.Sprintf("The Events Calendar: %s across as %s, with the date, time, place and cost at the top of the text.",
		plural(total, "event comes", "events come"), pluralWordOf(total, "a page", "pages"))
	if list := eventList(d); list != "" {
		line += " " + list + " lists them, newest page first, not by event date."
	} else {
		line += " The old list of events has no page here."
	}
	line += " The calendar views, repeating dates, tickets, maps and Add to calendar buttons stay behind. Venues and organizers get no page of their own unless you choose them in the import options."
	d.Warnings = append(d.Warnings, line)
	if len(undated) > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s without a date here, as the old site gave none that can be read: %s. Add the date to the text",
			plural(len(undated), "event is", "events are"), listCapped(undated, maxListedEvents)))
	}
}

func pluralWordOf(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// eventList is the address the events are listed at after the import.
func eventList(d *Dump) string {
	for _, ct := range d.Detect.CustomTypes {
		if ct.Slug == eventType {
			set, _ := customTypeSettings(ct, eventType, d.Items, d.Site.HomePath)
			p, _ := set["archive_path"].(string)
			return p
		}
	}
	return ""
}

// eventWhen writes the date and time of an event, "" when the start cannot be
// read. An end that cannot be read, or is before the start, is left out.
func eventWhen(e EventInfo, lang string) string {
	start, err := time.Parse(eventTimeLayout, strings.TrimSpace(e.Start))
	if err != nil || start.Year() < 1970 {
		return ""
	}
	end, err := time.Parse(eventTimeLayout, strings.TrimSpace(e.End))
	if err != nil || end.Before(start) {
		end = start
	}
	lang = strings.ToLower(strings.ReplaceAll(lang, "_", "-"))
	// Month names are written in English only; other sites get the ISO date.
	day, clock, to := "2006-01-02", "15:04", " - "
	switch {
	case lang == "en-us":
		day, clock, to = "January 2, 2006", "3:04 pm", " to "
	case lang == "" || lang == "en" || strings.HasPrefix(lang, "en-"):
		day, clock, to = "2 January 2006", "3:04 pm", " to "
	}
	sameDay := start.Format(time.DateOnly) == end.Format(time.DateOnly)
	switch {
	case e.AllDay && sameDay:
		return start.Format(day)
	case e.AllDay:
		return start.Format(day) + to + end.Format(day)
	case start.Equal(end):
		return start.Format(day + ", " + clock)
	case sameDay:
		return start.Format(day+", "+clock) + to + end.Format(clock)
	}
	return start.Format(day+", "+clock) + to + end.Format(day+", "+clock)
}
