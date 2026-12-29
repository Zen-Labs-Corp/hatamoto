package tags

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// TagManagerID is the Google Tag Manager row: the one row that cannot run
// through Tag Manager.
const TagManagerID = "gtm"

// ViaGTMAllowed reports whether row id can run Through Tag Manager (every
// built-in and pack row except Tag Manager itself).
func ViaGTMAllowed(id string) bool { return id != TagManagerID }

// VendorState is the owner's choice for one vendor.
type VendorState struct {
	Enabled bool   `json:"enabled"`
	ID      string `json:"id"`
	Aux     string `json:"aux,omitempty"`
	// ViaGTM: the site's Tag Manager container loads this tag. Hatamoto only
	// adds the row's hosts to the page policy and loads nothing for it; the ID
	// is optional.
	ViaGTM bool `json:"via_gtm,omitzero"`
	// CustomHTML and CustomJS are switches of the Tag Manager row only. While
	// that row is on, CustomHTML adds 'unsafe-inline' to script-src (Custom
	// HTML tags, also on themes with strict scripts) and CustomJS adds
	// 'unsafe-eval' (Custom JavaScript variables).
	CustomHTML bool `json:"custom_html,omitzero"`
	CustomJS   bool `json:"custom_js,omitzero"`
}

// MaxExtraHosts is the most extra hosts the Tracking page keeps.
const MaxExtraHosts = 20

// Script-src keywords the Tag Manager switches add.
const (
	KeywordUnsafeInline = "'unsafe-inline'"
	KeywordUnsafeEval   = "'unsafe-eval'"
)

// Settings is the owner's tracking configuration.
type Settings struct {
	ExcludeSignedIn bool                   `json:"exclude_signed_in"`
	Vendors         map[string]VendorState `json:"vendors"`
	// MovedFrom lists the plugins whose settings were folded into this page.
	MovedFrom       []string `json:"moved_from,omitempty"`
	NoticeDismissed bool     `json:"notice_dismissed,omitzero"`
	// ExtraHosts are bare hosts ("widget.example.com" or "*.example.com") the
	// page policy allows for scripts and connections while Tag Manager is on:
	// the hosts of tags its container loads that have no row of their own.
	ExtraHosts []string `json:"extra_hosts,omitempty"`
}

// FieldError names a field ("<vendor>" or "<vendor>.aux") and what is wrong.
type FieldError struct {
	Field   string
	Message string
}

// EnabledVendor is an enabled vendor with its normalized ids.
type EnabledVendor struct {
	Vendor
	ValueID string
	AuxID   string
}

// Defaults is what a site gets before anyone saves the page: nothing on,
// tags skipped for signed-in users.
func Defaults() Settings {
	return Settings{ExcludeSignedIn: true, Vendors: map[string]VendorState{}}
}

// Decode parses a stored document. Missing keys keep their defaults.
func Decode(raw []byte) (Settings, error) {
	s := Defaults()
	if len(raw) == 0 {
		return s, nil
	}
	if err := jsonx.Unmarshal(raw, &s, jsonx.StoredLoose); err != nil {
		return Defaults(), fmt.Errorf("decode tracking settings: %w", err)
	}
	if s.Vendors == nil {
		s.Vendors = map[string]VendorState{}
	}
	return s, nil
}

// Normalize returns a copy with every known vendor's ids trimmed and, where
// the vendor is case-insensitive, upper-cased. Unknown keys are kept. A pack
// key whose pack is not live (off, blocked, unreadable, not yet reconciled)
// keeps its state untouched; only uninstalling the pack removes it (see
// Store.DropPack).
func (s Settings) Normalize() Settings {
	out := s
	out.Vendors = make(map[string]VendorState, len(s.Vendors))
	for k, st := range s.Vendors {
		if v, ok := ByID(k); ok {
			st.ID = v.NormalizeID(st.ID)
			st.Aux = strings.TrimSpace(st.Aux)
			if !ViaGTMAllowed(k) {
				st.ViaGTM = false
			} else {
				st.CustomHTML, st.CustomJS = false, false
			}
		}
		out.Vendors[k] = st
	}
	out.ExtraHosts = NormalizeHosts(s.ExtraHosts)
	return out
}

// NormalizeHosts trims and lower-cases each host, drops an https:// prefix,
// a trailing slash, blanks and repeats. Invalid hosts are kept for Validate.
func NormalizeHosts(in []string) []string {
	var out []string
	for _, h := range in {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimSuffix(strings.TrimPrefix(h, "https://"), "/")
		if h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// Validate checks every vendor entry and returns one error per problem, in
// table order. An enabled vendor needs an id unless it runs Through Tag
// Manager; any id present must match.
func (s Settings) Validate() []FieldError {
	n := s.Normalize()
	var errs []FieldError
	for _, v := range All() {
		st, ok := n.Vendors[v.ID]
		if !ok {
			continue
		}
		switch {
		case st.ID == "" && st.Enabled && !st.ViaGTM:
			msg := "Enter the " + strings.ToLower(v.IDLabel) + " to turn this tag on."
			if ViaGTMAllowed(v.ID) {
				msg += " Or tick it under Google Tag Manager if your container runs it."
			}
			errs = append(errs, FieldError{v.ID, msg})
		case st.ID != "" && !v.ValidID(st.ID):
			errs = append(errs, FieldError{v.ID, "This is not a valid " + strings.ToLower(v.IDLabel) + ". " + v.Help})
		}
		if st.Aux != "" {
			if v.Aux == nil {
				errs = append(errs, FieldError{v.ID + ".aux", "This tag has no second field."})
			} else if !v.Aux.Pattern.MatchString(st.Aux) {
				errs = append(errs, FieldError{v.ID + ".aux", "This is not a valid " + strings.ToLower(v.Aux.Label) + "."})
			}
		}
	}
	if len(n.ExtraHosts) > MaxExtraHosts {
		errs = append(errs, FieldError{ExtraHostsField, fmt.Sprintf("List at most %d hosts.", MaxExtraHosts)})
	}
	for _, h := range n.ExtraHosts {
		if !ValidHost(h) {
			errs = append(errs, FieldError{ExtraHostsField, fmt.Sprintf("%q is not a host. Enter one per line, like widget.example.com or *.example.com.", h)})
			break
		}
	}
	var unknown []string
	for k := range n.Vendors {
		if _, ok := ByID(k); !ok && !IsPackKey(k) {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		errs = append(errs, FieldError{k, "Unknown tag."})
	}
	return errs
}

// Enabled lists the vendors Hatamoto loads (script, boot entry, noscript) in
// table order with normalized ids. Rows Through Tag Manager, and rows without
// an id or with one the vendor's pattern refuses (a stored id is never trusted
// over the live declaration), are skipped.
func (s Settings) Enabled() []EnabledVendor {
	n := s.Normalize()
	var out []EnabledVendor
	for _, v := range All() {
		st := n.Vendors[v.ID]
		if st.Enabled && !st.ViaGTM && st.ID != "" && v.ValidID(st.ID) {
			out = append(out, EnabledVendor{Vendor: v, ValueID: st.ID, AuxID: st.Aux})
		}
	}
	return out
}

// active lists the vendors that are on: the ones Hatamoto loads plus, while
// Tag Manager is on, those Through Tag Manager (their id is not used and may
// be blank).
func (s Settings) active() []Vendor {
	n := s.Normalize()
	gtm := n.TagManagerOn()
	var out []Vendor
	for _, v := range All() {
		st := n.Vendors[v.ID]
		if !st.Enabled {
			continue
		}
		if st.ViaGTM && gtm || !st.ViaGTM && st.ID != "" && v.ValidID(st.ID) {
			out = append(out, v)
		}
	}
	return out
}

// TagManagerOn reports whether the Google Tag Manager row is on with a valid
// container id: only then do the rows Through Tag Manager, the Tag Manager
// switches and the extra hosts reach the page policy.
func (s Settings) TagManagerOn() bool {
	st := s.Vendors[TagManagerID]
	v, ok := ByID(TagManagerID)
	return ok && st.Enabled && st.ID != "" && v.ValidID(v.NormalizeID(st.ID))
}

// ExtraHostsField is the validation field of the extra hosts list.
const ExtraHostsField = "extra_hosts"

// Hosts merges the CSP hosts of every vendor that is on, de-duplicated and
// sorted. Rows Through Tag Manager, the extra hosts and the keywords of the
// Tag Manager switches count only while that row is on.
func (s Settings) Hosts() Hosts {
	n := s.Normalize()
	var script, connect, style, font, keywords []string
	for _, v := range n.active() {
		script = append(script, v.Script...)
		connect = append(connect, v.Connect...)
		style = append(style, v.Style...)
		font = append(font, v.Font...)
		if v.ID == TagManagerID {
			keywords = n.Vendors[TagManagerID].Keywords()
		}
	}
	for _, h := range n.ExtraHosts {
		if n.TagManagerOn() && ValidHost(h) {
			script = append(script, "https://"+h)
			connect = append(connect, "https://"+h)
		}
	}
	return Hosts{Script: uniq(script), Connect: uniq(connect), Style: uniq(style), Font: uniq(font), ScriptKeywords: keywords}
}

// Keywords are the script-src keywords the Tag Manager switches of st add.
func (st VendorState) Keywords() []string {
	var out []string
	if st.CustomHTML {
		out = append(out, KeywordUnsafeInline)
	}
	if st.CustomJS {
		out = append(out, KeywordUnsafeEval)
	}
	return out
}

func uniq(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	sort.Strings(in)
	out := in[:1]
	for _, x := range in[1:] {
		if x != out[len(out)-1] {
			out = append(out, x)
		}
	}
	return out
}

// Diff names, by vendor id only, what a save turned on, turned off and changed
// (an id, second id or a switch edited on a vendor that is on before and after).
// The admin page and the REST API audit saves with it.
func Diff(before, after Settings) (enabled, disabled, changed []string) {
	enabled, disabled, changed = []string{}, []string{}, []string{}
	for _, v := range All() {
		b, a := before.Vendors[v.ID], after.Vendors[v.ID]
		switch {
		case a.Enabled && !b.Enabled:
			enabled = append(enabled, v.ID)
		case !a.Enabled && b.Enabled:
			disabled = append(disabled, v.ID)
		case a.Enabled && (a.ID != b.ID || a.Aux != b.Aux || a.ViaGTM != b.ViaGTM || a.CustomHTML != b.CustomHTML || a.CustomJS != b.CustomJS):
			changed = append(changed, v.ID)
		}
	}
	return enabled, disabled, changed
}
