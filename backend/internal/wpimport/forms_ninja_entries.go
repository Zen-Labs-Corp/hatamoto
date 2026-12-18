package wpimport

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ninjaEntriesRoute is the route of Ninja Forms' own submissions screen. It
// answers an administrator's application password with the stored entries of
// one form: the field values under the field keys of the form, and the time
// of each entry in the site's time zone.
const ninjaEntriesRoute = "/ninja-forms-submissions/submissions/get"

// ninjaSubmissions is one page of ninjaEntriesRoute (type=data).
type ninjaSubmissions struct {
	Data  map[string]ninjaSubmission `json:"data"`
	Count jsonNumberOrString         `json:"count"`
}

// ninjaSubmission is one stored entry.
type ninjaSubmission struct {
	ID        jsonNumberOrString `json:"submissionRecordId"`
	Timestamp string             `json:"timestamp"`
	Fields    map[string]struct {
		Value any `json:"value"`
	} `json:"submissionFieldCollection"`
}

// ninjaEntryLoader returns the loader of one Ninja Forms form's entries, read
// at run time over REST. names maps the field keys of the export to the
// Hatamoto field names; loc is the site's time zone, in which Ninja Forms
// gives each entry's time.
func ninjaEntryLoader(c *Client, formID string, names map[string]string, loc *time.Location) func(context.Context) ([]MappedEntry, error) {
	return func(ctx context.Context) ([]MappedEntry, error) {
		var out []MappedEntry
		for page := 1; len(out) < maxFormEntries; page++ {
			q := url.Values{}
			q.Set("type", "data")
			q.Set("form_ids", formID)
			q.Set("start_date", "0")
			q.Set("end_date", "0")
			q.Set("page_size", strconv.Itoa(restFormPageSize))
			q.Set("current_page", strconv.Itoa(page))
			var resp ninjaSubmissions
			if _, err := c.JSON(ctx, ninjaEntriesRoute, q, &resp); err != nil {
				return nil, err
			}
			keys := make([]string, 0, len(resp.Data))
			for k := range resp.Data {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if e, ok := ninjaEntry(resp.Data[k], names, loc); ok && len(out) < maxFormEntries {
					out = append(out, e)
				}
			}
			total, _ := strconv.Atoi(string(resp.Count))
			if len(resp.Data) == 0 || page*restFormPageSize >= total {
				break
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
		return out, nil
	}
}

// ninjaEntry reads one submission: answers of fields the form maps, by field
// key. Empty answers are left out.
func ninjaEntry(s ninjaSubmission, names map[string]string, loc *time.Location) (MappedEntry, bool) {
	e := MappedEntry{SourceID: strings.TrimSpace(string(s.ID)), Data: map[string]any{}}
	if e.SourceID == "" {
		return MappedEntry{}, false
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(s.Timestamp), loc); err == nil {
		e.CreatedAt = t.UTC()
	}
	for key, f := range s.Fields {
		if _, ok := names[key]; !ok {
			continue
		}
		switch v := f.Value.(type) {
		case string:
			if v = strings.TrimSpace(v); v != "" {
				e.Data[key] = v
			}
		case float64:
			e.Data[key] = strconv.FormatFloat(v, 'f', -1, 64)
		case []any:
			var list []any
			for _, it := range v {
				if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
					list = append(list, s)
				}
			}
			if len(list) > 0 {
				e.Data[key] = list
			}
		}
	}
	return e, true
}

// siteLoc is the time zone of the source site; UTC when it is unknown.
func siteLoc(tz string) *time.Location {
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			return l
		}
	}
	return time.UTC
}

// attachNinjaEntries gives the Ninja Forms forms of an uploaded export a way
// to their past entries, when the run reads the site with an application
// password. An export carries no entries, and one without a form id cannot be
// matched to the site's entries.
func (r *Runner) attachNinjaEntries(forms []SourceForm) {
	c := r.opts.Client
	if c == nil || !c.Authed() || !r.opts.FormEntries {
		return
	}
	loc := siteLoc(r.dump.Site.Timezone)
	for i := range forms {
		sf := &forms[i]
		if sf.Plugin != PluginNinja || sf.Via != ViaExport || sf.LoadEntries != nil || sf.NoID || !numericIDRe().MatchString(sf.ID) {
			continue
		}
		sf.LoadEntries = ninjaEntryLoader(c, sf.ID, sf.Mapped.FieldNames, loc)
	}
}
