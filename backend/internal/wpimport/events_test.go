package wpimport

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func eventByID(t *testing.T, d *Dump, id string) Item {
	t.Helper()
	for _, it := range d.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("item %s is missing", id)
	return Item{}
}

func wantWarning(t *testing.T, d *Dump, part string) {
	t.Helper()
	for _, w := range d.Warnings {
		if strings.Contains(w, part) {
			return
		}
	}
	t.Errorf("no warning with %q in %q", part, d.Warnings)
}

func wxrEventItem(id, typ, slug, status, body string, meta ...string) string {
	var b strings.Builder
	link := "https://shed.test/event/" + slug + "/"
	if typ != eventType {
		link = "https://shed.test/" + strings.TrimPrefix(typ, "tribe_") + "/" + slug + "/"
	}
	fmt.Fprintf(&b, `<item><title>%s</title><link>%s</link><content:encoded><![CDATA[%s]]></content:encoded><wp:post_id>%s</wp:post_id><wp:post_date_gmt>2026-01-02 03:04:05</wp:post_date_gmt><wp:post_name>%s</wp:post_name><wp:status>%s</wp:status><wp:post_type>%s</wp:post_type>`, slug, link, body, id, slug, status, typ)
	for i := 0; i < len(meta); i += 2 {
		fmt.Fprintf(&b, `<wp:postmeta><wp:meta_key>%s</wp:meta_key><wp:meta_value><![CDATA[%s]]></wp:meta_value></wp:postmeta>`, meta[i], meta[i+1])
	}
	return b.String() + "</item>"
}

func eventsWXR(t *testing.T, items ...string) *Dump {
	t.Helper()
	d, err := ParseWXR(strings.NewReader(`<?xml version="1.0"?><rss xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>Shed</title><link>https://shed.test</link><language>en-AU</language><wp:base_site_url>https://shed.test</wp:base_site_url><wp:base_blog_url>https://shed.test</wp:base_blog_url>`+
		strings.Join(items, "")+`</channel></rss>`), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEventsFromExportFile(t *testing.T) {
	d := eventsWXR(t,
		wxrEventItem("10", eventVenueType, "boat-shed", "publish", "", "_VenueAddress", "4 Slip Lane", "_VenueCity", "Kettering", "_VenueStateProvince", "TAS", "_VenueZip", "7155", "_VenueCountry", "Australia"),
		wxrEventItem("11", eventOrganizerType, "our-crew", "publish", ""),
		wxrEventItem("20", eventType, "pour", "publish", "<p>Tea.</p>", "_EventStartDate", "2027-02-06 10:00:00", "_EventEndDate", "2027-02-06 12:00:00", "_EventTimezone", "Australia/Hobart", "_EventVenueID", "10", "_EventCost", "15", "_EventCurrencySymbol", "$"),
		wxrEventItem("21", eventType, "fair", "publish", "<p>Fair.</p>", "_EventStartDate", "2026-07-03 00:00:00", "_EventEndDate", "2026-07-05 23:59:59", "_EventAllDay", "yes", "_EventTimezone", "Australia/Hobart"),
		wxrEventItem("22", eventType, "talk", "publish", "<p>Talk.</p>", "_EventStartDate", "2027-03-12 21:00:00", "_EventEndDate", "2027-03-13 01:00:00", "_EventTimezone", "Europe/London", "_EventCost", "Free", "_EventCurrencySymbol", "$", "_EventVenueID", "99"),
		wxrEventItem("23", eventType, "lost", "publish", "<p>Lost.</p>"),
		wxrEventItem("24", eventType, "bad", "publish", "<p>Bad.</p>", "_EventStartDate", "soon"),
	)
	for id, want := range map[string]string{
		"20": "<p><strong>6 February 2027, 10:00 am to 12:00 pm</strong><br>boat-shed, 4 Slip Lane, Kettering, TAS 7155, Australia<br>$15</p>\n\n<p>Tea.</p>",
		"21": "<p><strong>3 July 2026 to 5 July 2026</strong></p>\n\n<p>Fair.</p>",
		"22": "<p><strong>12 March 2027, 9:00 pm to 13 March 2027, 1:00 am (Europe/London)</strong><br>Free</p>\n\n<p>Talk.</p>",
		"23": "<p>Lost.</p>",
		"24": "<p>Bad.</p>",
	} {
		if got := eventByID(t, d, id).Content; got != want {
			t.Errorf("event %s:\n got %q\nwant %q", id, got, want)
		}
	}
	if got := eventByID(t, d, "20").Excerpt; got != "6 February 2027, 10:00 am to 12:00 pm" {
		t.Errorf("excerpt = %q", got)
	}
	if got := eventList(d); got != "/events" {
		t.Errorf("the events are listed at %q, want /events", got)
	}
	wantWarning(t, d, "The Events Calendar: 5 events come across as pages, with the date, time, place and cost at the top of the text. /events lists them")
	wantWarning(t, d, `2 events are without a date here, as the old site gave none that can be read: "lost", "bad"`)
	wantWarning(t, d, "1 event is here without its place")
	for _, u := range d.OldURLs {
		if strings.Contains(u, "/venue/") || strings.Contains(u, "/organizer/") {
			t.Errorf("%s is no page of the old site", u)
		}
	}
	if !DefaultOffType(eventVenueType) || !DefaultOffType(eventOrganizerType) {
		t.Error("venues and organizers would become pages")
	}
}

// An owner's page at /events, or an address the owner changed, is not taken over.
func TestEventListAddressFromExportFile(t *testing.T) {
	ev := wxrEventItem("20", eventType, "pour", "publish", "x", "_EventStartDate", "2027-02-06 10:00:00")
	page := strings.Replace(wxrEventItem("5", "page", "events", "publish", "Ours"), "https://shed.test/page/events/", "https://shed.test/events/", 1)
	if got := eventList(eventsWXR(t, page, ev)); got == "/events" {
		t.Error("the list took the address of the owner's page")
	}
	if got := eventList(eventsWXR(t, strings.Replace(ev, "/event/pour/", "/kurs/pour/", 1))); got != "/kurs" {
		t.Errorf("list at %q, want the guess from the item addresses", got)
	}
}

func TestEventWhen(t *testing.T) {
	day := EventInfo{Start: "2027-02-06 00:00:00", End: "2027-02-06 23:59:59", AllDay: true}
	span := EventInfo{Start: "2027-02-06 10:00:00", End: "2027-02-07 12:30:00"}
	for _, tt := range []struct {
		e          EventInfo
		lang, want string
	}{
		{day, "en-AU", "6 February 2027"},
		{day, "en_US", "February 6, 2027"},
		{day, "de-DE", "2027-02-06"},
		{span, "", "6 February 2027, 10:00 am to 7 February 2027, 12:30 pm"},
		{span, "fr", "2027-02-06, 10:00 - 2027-02-07, 12:30"},
		{EventInfo{Start: "2027-02-06 10:00:00"}, "en", "6 February 2027, 10:00 am"},
		{EventInfo{Start: "2027-02-06 10:00:00", End: "2020-01-01 00:00:00"}, "en", "6 February 2027, 10:00 am"},
		{EventInfo{Start: "0000-00-00 00:00:00"}, "en", ""},
		{EventInfo{}, "en", ""},
	} {
		if got := eventWhen(tt.e, tt.lang); got != tt.want {
			t.Errorf("eventWhen(%+v, %q) = %q, want %q", tt.e, tt.lang, got, tt.want)
		}
	}
}

// eventsSite is a WordPress with The Events Calendar: the core route hides the
// event that is over, the plugin's route lists it. calendar false refuses the
// plugin's route.
func eventsSite(t *testing.T, calendar bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	post := func(id, slug, body string) string {
		return fmt.Sprintf(`{"id":%s,"slug":%q,"status":"publish","link":"%s/event/%s/","title":{"rendered":%q},"content":{"rendered":%q}}`, id, slug, srv.URL, slug, slug, body)
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events/" {
			fmt.Fprint(w, "<html><title>Events</title></html>")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route := strings.TrimPrefix(r.URL.Path, "/wp-json"); {
		case route == "/" || route == "":
			fmt.Fprintf(w, `{"name":"Shed","url":%q,"home":%q,"timezone_string":"Australia/Hobart","namespaces":["wp/v2","tribe/events/v1","tec/v1"]}`, srv.URL, srv.URL)
		case route == "/wp/v2/types":
			fmt.Fprint(w, `{"tribe_events":{"slug":"tribe_events","name":"Events","rest_base":"tribe_events","has_archive":true},"tribe_venue":{"slug":"tribe_venue","name":"Venues","rest_base":"tribe_venue","has_archive":false}}`)
		case route == "/wp/v2/tribe_events":
			fmt.Fprint(w, "["+post("1", "pour", "<p>Tea.</p>")+","+post("4", "blocky", `<h2 class="tribe-events-schedule__datetime">May 1</h2>`)+"]")
		case route == "/wp/v2/tribe_events/2":
			fmt.Fprint(w, post("2", "fair", "<p>Fair.</p>"))
		case route == "/wp/v2/tribe_venue":
			fmt.Fprintf(w, `[{"id":9,"slug":"shed","status":"publish","link":"%s/venue/shed/","title":{"rendered":"Shed"},"content":{"rendered":""}}]`, srv.URL)
		case calendar && route == eventRoute && r.URL.Query().Get("start_date") <= "1970-01-01": // as the plugin does
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"code":"rest_invalid_param"}`)
		case calendar && route == eventRoute && r.URL.Query().Get("page") == "1":
			fmt.Fprintf(w, `{"events":[
				{"id":2,"url":"%[1]s/event/fair/","title":"fair","all_day":true,"start_date":"2025-07-03 00:00:00","end_date":"2025-07-05 23:59:59","timezone":"Australia/Hobart","cost":"$15","venue":{"venue":"Boat Shed","address":"4 Slip Lane","city":"Kettering","stateprovince":"TAS","zip":"7155","country":"Australia"}},
				{"id":3,"url":"%[1]s/event/gone/","title":"Gone &amp; lost","all_day":false,"start_date":"2025-08-01 10:00:00","end_date":"2025-08-01 11:00:00","timezone":"Australia/Hobart","cost":"","venue":[]},
				{"id":10000007,"url":"%[1]s/event/pour/2027-03-06/","title":"pour","all_day":false,"start_date":"2027-03-06 10:00:00","end_date":"2027-03-06 12:00:00","timezone":"Australia/Hobart","cost":"","venue":[]}],"total":5,"total_pages":2}`, srv.URL)
		case calendar && route == eventRoute:
			fmt.Fprintf(w, `{"events":[
				{"id":1,"url":"%[1]s/event/pour/","title":"pour","all_day":false,"start_date":"2027-02-06 10:00:00","end_date":"2027-02-06 12:00:00","timezone":"Australia/Hobart","cost":"","venue":[]},
				{"id":4,"url":"%[1]s/event/blocky/","title":"blocky","all_day":true,"start_date":"2027-05-01 00:00:00","end_date":"2027-05-01 23:59:59","timezone":"Australia/Hobart","cost":"","venue":[]}],"total":5,"total_pages":2}`, srv.URL)
		case strings.HasPrefix(route, "/wp/v2/") && strings.Count(route, "/") == 3 && !strings.Contains(route, "types"):
			fmt.Fprint(w, "[]")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"code":"rest_no_route"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEventsOverREST(t *testing.T) {
	d := loadPlain(t, eventsSite(t, true))
	if got, want := eventByID(t, d, "1").Content, "<p><strong>6 February 2027, 10:00 am to 12:00 pm</strong></p>\n\n<p>Tea.</p>"; got != want {
		t.Errorf("coming event:\n got %q\nwant %q", got, want)
	}
	past := eventByID(t, d, "2") // the core route does not list it
	if want := "<p><strong>3 July 2025 to 5 July 2025</strong><br>Boat Shed, 4 Slip Lane, Kettering, TAS 7155, Australia<br>$15</p>\n\n<p>Fair.</p>"; past.Content != want {
		t.Errorf("event that is over:\n got %q\nwant %q", past.Content, want)
	}
	if got := eventByID(t, d, "4"); strings.Contains(got.Content, "<strong>") || got.Excerpt != "1 May 2027" {
		t.Errorf("an event of blocks shows its date twice: %+v", got)
	}
	if got := eventList(d); got != "/events" {
		t.Errorf("the events are listed at %q, want /events", got)
	}
	wantWarning(t, d, `1 event that is over could not be read from the old site and is missing here: "Gone & lost"`)
	wantWarning(t, d, "1 further date of repeating events not imported")
	wantWarning(t, d, "The Events Calendar: 3 events come across as pages")
	if got := strings.Join(Scan(d, "rest").UnsupportedPlugins, ","); strings.Contains(got, "tec") {
		t.Errorf("unsupported plugins = %q", got)
	}
}

func TestEventsOverRESTWithoutTheirDates(t *testing.T) {
	d := loadPlain(t, eventsSite(t, false))
	wantWarning(t, d, "did not give the full list of events (it answered HTTP 404)")
	wantWarning(t, d, "An export file of the old site holds all of them.")
	wantWarning(t, d, `2 events are without a date here, as the old site gave none that can be read: "pour", "blocky"`)
}
