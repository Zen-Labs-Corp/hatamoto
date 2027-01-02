package admin

import (
	"encoding/json/jsontext"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// businessEnumLabels labels the options of the business selects in l's language;
// business types by businessTypeIDs (a code without a row keeps bizprofile.TypeLabel),
// yes/no and ratings/reviews by their words.
func businessEnumLabels(l i18n.Localizer) map[string]func(string) string {
	words := map[string]string{"yes": l.T(msgBizOptionYes), "no": l.T(msgBizOptionNo), "ratings": l.T(msgBizOptionRatings), "reviews": l.T(msgBizOptionReviews)}
	word := func(v string) string { return words[v] }
	types := make(map[string]string, len(businessTypeIDs))
	for v, id := range businessTypeIDs {
		types[v] = l.T(id)
	}
	typeWord := func(v string) string {
		if s, ok := types[v]; ok {
			return s
		}
		return bizprofile.TypeLabel(v)
	}
	m := map[string]func(string) string{"business_type": typeWord, "rating.count_type": word}
	for _, p := range triPaths {
		m[strings.Join(p, ".")] = word
	}
	return m
}

// businessSchemaTpl describes one business profile as a form. Property names
// are the JSON keys of bizprofile.Profile, so a decoded form parses straight
// into it. %[1]s and %[2]s are the business type and weekday enums, %[3]s the
// address properties only a locale card has.
const businessSchemaTpl = `{"type":"object","properties":{
"name":{"type":"string","title":"Legal name","x-hm-group":"Organisation"},
"alternate_name":{"type":"string","title":"Alternate name","x-hm-group":"Organisation"},
"business_type":{"type":"string","title":"Business type","enum":%[1]s,"x-hm-group":"Organisation"},
"description":{"type":"string","title":"Description","format":"textarea","x-hm-group":"Organisation"},
"slogan":{"type":"string","title":"Slogan","x-hm-group":"Organisation"},
"founding_date":{"type":"string","title":"Founding date","x-hm-group":"Organisation"},
"employees_min":{"type":"integer","title":"Employees from","minimum":0,"x-hm-group":"Organisation"},
"employees_max":{"type":"integer","title":"Employees to","minimum":0,"x-hm-group":"Organisation"},
"tax_id":{"type":"string","title":"Tax ID","x-hm-group":"Organisation"},
"vat_id":{"type":"string","title":"VAT ID","x-hm-group":"Organisation"},
"country_name":{"type":"string","title":"Country name","x-hm-group":"Organisation"},
"image":{"type":"string","title":"Image","format":"uri","x-hm-group":"Organisation"},
"logo_object":{"type":"boolean","title":"Print the logo with its width and height","default":false,"x-hm-group":"Organisation"},
"no_office":{"type":"boolean","title":"No office in this locale","default":false,"x-hm-group":"Organisation"},
"office":{"type":"boolean","title":"This locale has an office","default":false,"x-hm-group":"Address"},
"naics":{"type":"string","title":"NAICS code","x-hm-group":"Organisation"},
"isic":{"type":"string","title":"ISIC code","x-hm-group":"Organisation"},
"duns":{"type":"string","title":"D-U-N-S number","x-hm-group":"Organisation"},
"lei":{"type":"string","title":"LEI","x-hm-group":"Organisation"},
"gln":{"type":"string","title":"GLN","x-hm-group":"Organisation"},
"founders":{"type":"array","x-hm-item-label":"founder","maxItems":50,"title":"Founders","x-hm-group":"Organisation","items":{"type":"object","properties":{
 "name":{"type":"string","title":"Name"},
 "url":{"type":"string","title":"Web address","format":"uri"}}}},
"parent_organisation":{"type":"object","title":"Parent organisation","x-hm-group":"Organisation","properties":{
 "name":{"type":"string","title":"Name"},
 "url":{"type":"string","title":"Web address","format":"uri"}}},
"brands":{"type":"array","x-hm-item-label":"brand","maxItems":50,"title":"Brands","x-hm-group":"Organisation","items":{"type":"string"}},
"address":{"type":"object","title":"Postal address","x-hm-group":"Address","properties":{
 "street":{"type":"string","title":"Street"},
 "city":{"type":"string","title":"City"},
 "state":{"type":"string","title":"State or region"},
 "postal_code":{"type":"string","title":"Postal code"},
 "country":{"type":"string","title":"Country"},
 "po_box":{"type":"string","title":"PO box"},%[3]s
 "gbp_url":{"type":"string","title":"Business profile address","format":"uri"}}},
"phone":{"type":"string","title":"Phone","x-hm-group":"Reach"},
"fax":{"type":"string","title":"Fax","x-hm-group":"Reach"},
"email":{"type":"string","title":"Email","format":"email","x-hm-group":"Reach"},
"contact_points":{"type":"array","x-hm-item-label":"contact point","title":"Contact points","x-hm-group":"Reach","items":{"type":"object","properties":{
 "type":{"type":"string","title":"Type"},
 "name":{"type":"string","title":"Name"},
 "phone":{"type":"string","title":"Phone"},
 "email":{"type":"string","title":"Email","format":"email"},
 "area_served":{"type":"string","title":"Area served"},
 "available_language":{"type":"string","title":"Languages"}}}},
"hours_note":{"type":"string","title":"Hours note","x-hm-group":"Opening hours"},
"opening_hours":{"type":"array","x-hm-item-label":"opening hours","title":"Opening hours","x-hm-group":"Opening hours","items":{"type":"object","properties":{
 "days":{"type":"array","title":"Days","items":{"type":"string","enum":%[2]s}},
 "opens":{"type":"string","title":"Opens","format":"time"},
 "closes":{"type":"string","title":"Closes","format":"time"}}}},
"special_hours":{"type":"array","x-hm-item-label":"special opening hours","title":"Special opening hours","x-hm-group":"Opening hours","items":{"type":"object","properties":{
 "from":{"type":"string","title":"From","format":"date"},
 "to":{"type":"string","title":"To","format":"date"},
 "closed":{"type":"boolean","title":"Closed","default":false},
 "opens":{"type":"string","title":"Opens","format":"time"},
 "closes":{"type":"string","title":"Closes","format":"time"}}}},
"currency":{"type":"string","title":"Currency","x-hm-group":"Commerce"},
"price_range":{"type":"string","title":"Price range","x-hm-group":"Commerce"},
"area_served":{"type":"array","x-hm-item-label":"area","title":"Area served","x-hm-group":"Commerce","items":{"type":"string"}},
"geo_region":{"type":"string","title":"Geo region","x-hm-group":"Commerce"},
"service_radius_km":{"type":"string","title":"Service radius (km)","x-hm-group":"Commerce"},
"payment_methods":{"type":"array","x-hm-item-label":"payment method","maxItems":50,"title":"Payment methods","x-hm-group":"Commerce","items":{"type":"string"}},
"accepts_reservations":{"type":"string","enum":["yes","no"],"title":"Accepts reservations","x-hm-group":"Commerce"},
"booking_url":{"type":"string","title":"Booking address","format":"uri","x-hm-group":"Commerce"},
"order_url":{"type":"string","title":"Online ordering address","format":"uri","x-hm-group":"Commerce"},
"menu_url":{"type":"string","title":"Menu address","format":"uri","x-hm-group":"Commerce"},
"catalog_name":{"type":"string","title":"Catalogue name","x-hm-group":"Services"},
"service_provider":{"type":"string","enum":["yes","no"],"title":"Show the organisation as each service's provider","x-hm-group":"Services"},
"services":{"type":"array","x-hm-item-label":"service","maxItems":50,"title":"Services","x-hm-group":"Services","items":{"type":"object","properties":{
 "name":{"type":"string","title":"Name"},
 "description":{"type":"string","title":"Description","format":"textarea"},
 "url":{"type":"string","title":"Web address"},
 "price":{"type":"string","title":"Price"},
 "price_min":{"type":"string","title":"Price from"},
 "price_max":{"type":"string","title":"Price to"},
 "unit_text":{"type":"string","title":"Unit"}}}},
"additional_properties":{"type":"array","x-hm-item-label":"property","maxItems":50,"title":"Additional properties","x-hm-group":"Additional properties","items":{"type":"object","properties":{
 "name":{"type":"string","title":"Name"},
 "value":{"type":"string","title":"Value"},
 "min_value":{"type":"string","title":"Lowest"},
 "max_value":{"type":"string","title":"Highest"},
 "unit_text":{"type":"string","title":"Unit"}}}},
"knows_about":{"type":"array","maxItems":50,"title":"Knows about","x-hm-field":"lines","x-hm-group":"Expertise & amenities","items":{"type":"string"}},
"awards":{"type":"array","maxItems":50,"title":"Awards","x-hm-field":"lines","x-hm-group":"Expertise & amenities","items":{"type":"string"}},
"memberships":{"type":"array","x-hm-item-label":"membership","maxItems":50,"title":"Memberships","x-hm-group":"Expertise & amenities","items":{"type":"object","properties":{
 "name":{"type":"string","title":"Name"},
 "url":{"type":"string","title":"Web address","format":"uri"}}}},
"amenity_presets":{"type":"object","title":"Amenities","x-hm-group":"Expertise & amenities","properties":{
 "parking":{"type":"string","enum":["yes","no"],"title":"Parking"},
 "wheelchair_access":{"type":"string","enum":["yes","no"],"title":"Wheelchair access"},
 "wifi":{"type":"string","enum":["yes","no"],"title":"Wifi"},
 "toilets":{"type":"string","enum":["yes","no"],"title":"Toilets"},
 "air_conditioning":{"type":"string","enum":["yes","no"],"title":"Air conditioning"}}},
"amenities":{"type":"array","x-hm-item-label":"amenity","maxItems":50,"title":"Other amenities","x-hm-group":"Expertise & amenities","items":{"type":"object","properties":{
 "name":{"type":"string","title":"Name"},
 "value":{"type":"boolean","title":"Available"}}}},
"public_access":{"type":"string","enum":["yes","no"],"title":"Open to the public","x-hm-group":"Expertise & amenities"},
"free_entry":{"type":"string","enum":["yes","no"],"title":"Free entry","x-hm-group":"Expertise & amenities"},
"sameas":{"type":"array","x-hm-item-label":"profile address","title":"Profile addresses","x-hm-group":"Profiles & rating","items":{"type":"string","format":"uri"}},
"rating":{"type":"object","title":"Aggregate rating","x-hm-group":"Profiles & rating","properties":{
 "value":{"type":"string","title":"Rating value"},
 "best":{"type":"string","title":"Best rating"},
 "worst":{"type":"string","title":"Worst rating"},
 "count":{"type":"string","title":"Number of ratings"},
 "count_type":{"type":"string","title":"Count is","enum":["ratings","reviews"]}}}}}`

// localeAddressProps are the address properties of a locale card. The site-wide
// form leaves them out: coordinates and the map address describe one place.
const localeAddressProps = `
 "lat":{"type":"string","title":"Latitude"},
 "lng":{"type":"string","title":"Longitude"},
 "map_url":{"type":"string","title":"Map address","format":"uri"},`

// site-only property names, dropped from a locale card.
var siteOnlyProps = []string{"alternate_name", "slogan", "founding_date", "employees_min", "employees_max", "logo_object", "parent_organisation"}

// defaultOnlyProps are the properties only the default card has: the default
// business is the organisation, and this switch decides whether the default
// locale's pages also print a local business.
var defaultOnlyProps = []string{"office"}

// triPaths are the tri-state fields (*bool in the profile). The form edits them
// as selects: empty is unset, "yes" is true, "no" is false.
var triPaths = [][]string{
	{"accepts_reservations"}, {"service_provider"}, {"public_access"}, {"free_entry"},
	{"amenity_presets", "parking"}, {"amenity_presets", "wheelchair_access"}, {"amenity_presets", "wifi"},
	{"amenity_presets", "toilets"}, {"amenity_presets", "air_conditioning"},
}

// triToForm and triFromForm convert the tri-state values of a profile map
// between the stored booleans and the select choices.
func triToForm(vals map[string]any) {
	triConvert(vals, func(b bool) any { return map[bool]string{true: "yes", false: "no"}[b] })
}
func triFromForm(vals map[string]any) { triConvert(vals, nil) }

func triConvert(vals map[string]any, toForm func(bool) any) {
	for _, path := range triPaths {
		m := vals
		for _, k := range path[:len(path)-1] {
			m, _ = m[k].(map[string]any)
		}
		if m == nil {
			continue
		}
		last := path[len(path)-1]
		switch v := m[last].(type) {
		case bool:
			if toForm != nil {
				m[last] = toForm(v)
			}
		case string:
			if toForm == nil {
				m[last] = v == "yes"
			}
		}
	}
}

// businessUI holds the help text of the fields that need one, in l's language,
// and the "Not stated" empty choice of the tri-state selects. It is a hint map
// rather than schema descriptions because a text field shows its description
// as the placeholder.
func businessUI(l i18n.Localizer) map[string]schemaform.UIHint {
	notStated := l.T(msgBizNotStated)
	choice := i18n.A("choice", notStated)
	h := make(map[string]schemaform.UIHint, len(businessHelps)+len(triPaths))
	for k, id := range businessHelps {
		h[k] = schemaform.UIHint{Help: l.T(id, choice)} // choice is ignored by texts without it
	}
	for _, p := range triPaths {
		k := strings.Join(p, ".")
		hint := h[k]
		hint.Placeholder = notStated
		h[k] = hint
	}
	return h
}

// plusIcon is the glyph of the Add buttons in the business forms.
func plusIcon() template.HTML {
	svg, _ := iconSVG("plus") // a constant name; TestIconsAllNamesPresent covers it
	return svg
}

// businessSchema is the form of a non-default locale card: the site-only and
// default-only properties are left out.
func businessSchema() jsontext.Value {
	s, err := schemaform.WithoutProperties(businessSchemaWith(localeAddressProps), append(slices.Clone(siteOnlyProps), defaultOnlyProps...)...)
	if err != nil {
		return businessSchemaWith(localeAddressProps)
	}
	return s
}

// defaultSchema is the form of the default locale's card: every property but
// no_office, since the default business is the organisation itself.
func defaultSchema() jsontext.Value {
	s, err := schemaform.WithoutProperties(businessSchemaWith(localeAddressProps), "no_office")
	if err != nil {
		return businessSchemaWith(localeAddressProps)
	}
	return s
}

func businessSchemaWith(addressProps string) jsontext.Value {
	types, _ := jsonx.Marshal(bizprofile.Types)
	days, _ := jsonx.Marshal(bizprofile.Days)
	return jsontext.Value(fmt.Sprintf(businessSchemaTpl, types, days, addressProps))
}

// defaultUI is businessUI plus the help the default card needs: the fields a
// locale card describes as inheriting are plain fields here, and the office
// switch only exists on this card.
func defaultUI(l i18n.Localizer) map[string]schemaform.UIHint {
	h := businessUI(l)
	h["business_type"] = schemaform.UIHint{Help: l.T(msgLocalesHelpBusinessType, i18n.A("type", bizprofile.DefaultType))}
	h["office"] = schemaform.UIHint{Help: l.T(msgBizHelpOffice)}
	h["name"] = schemaform.UIHint{Help: l.T(msgBizHelpDefaultName)}
	h["country_name"] = schemaform.UIHint{Help: l.T(msgLocalesHelpCountryName)}
	h["service_radius_km"] = schemaform.UIHint{Help: l.T(msgBizHelpDefaultRadius)}
	h["image"] = schemaform.UIHint{Help: l.T(msgBizHelpDefaultImage)}
	return h
}

// businessLabels are the business form's field labels in l's language, by
// dotted path without indices (schemaform.Options.Labels).
func businessLabels(l i18n.Localizer) map[string]string {
	out := make(map[string]string, len(businessTitles))
	for path, id := range businessTitles {
		out[path] = l.T(id)
	}
	return out
}

// businessGroups are the business form's section headings in l's language,
// by their schema text (schemaform.Options.Groups).
func businessGroups(l i18n.Localizer) map[string]string {
	out := make(map[string]string, len(businessGroupIDs))
	for heading, id := range businessGroupIDs {
		out[heading] = l.T(id)
	}
	return out
}

// businessItemLabels are what the business lists' Add buttons add, in l's
// language, by dotted path (schemaform.Options.ItemLabels).
func businessItemLabels(l i18n.Localizer) map[string]string {
	out := make(map[string]string, len(businessItemIDs))
	for path, id := range businessItemIDs {
		out[path] = l.T(id)
	}
	return out
}

// localeDisplayName is the English name of a BCP 47 tag ("French (Canada)"), or
// the raw tag when it cannot be parsed or has no name.
func localeDisplayName(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return tag
	}
	if name := display.English.Tags().Name(t); name != "" {
		return name
	}
	return tag
}

// formErrors turns schemaform errors into error summary entries whose IDs are
// the field ids of a form rendered with prefix. Entries are ordered by path.
func formErrors(l i18n.Localizer, prefix string, errs schemaform.Errors) []ui.FieldError {
	paths := make([]string, 0, len(errs))
	for p := range errs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	out := make([]ui.FieldError, 0, len(paths))
	for _, p := range paths {
		out = append(out, ui.FieldError{
			ID:      "sf-" + strings.ReplaceAll(prefix+tagListField(p), ".", "-"),
			Label:   pathLabel(l, p),
			Message: strings.Join(errs[p], " "),
		})
	}
	return out
}

// tagLists are the string lists the form edits as one field (comma separated,
// or one per line for awards and topics).
var tagLists = []string{"area_served", "brands", "payment_methods", "knows_about", "awards"}

// tagListField maps an item path ("brands.2") to its field ("brands"); other
// paths stay as they are.
func tagListField(path string) string {
	name, idx, ok := strings.Cut(path, ".")
	if ok && slices.Contains(tagLists, name) {
		if _, err := strconv.Atoi(idx); err == nil {
			return name
		}
	}
	return path
}

// profileErrors words bizprofile problems in l's language as schemaform errors.
func profileErrors(l i18n.Localizer, probs map[string]bizprofile.Problem) schemaform.Errors {
	if len(probs) == 0 {
		return nil
	}
	out := make(schemaform.Errors, len(probs))
	for p, pr := range probs {
		out[p] = []string{profileMessage(l, pr)}
	}
	return out
}

// profileMessage words one problem: by its code's id, Args as placeholders and
// "n" as the plural count; a code without an id keeps the English Msg.
func profileMessage(l i18n.Localizer, pr bizprofile.Problem) string {
	id, ok := profileMessageIDs[pr.Code]
	if !ok {
		return pr.Msg
	}
	var args []i18n.Arg
	for _, k := range slices.Sorted(maps.Keys(pr.Args)) {
		if k != "n" {
			args = append(args, i18n.A(k, pr.Args[k]))
		}
	}
	if s, ok := pr.Args["n"]; ok {
		n, _ := strconv.Atoi(s)
		return l.Plural(id, n, args...)
	}
	return l.T(id, args...)
}

// pathLabel reads "opening_hours.0.opens" as "Opening hours 1 Opens" in l's
// language: each key's summary word, else its field label, else the humanised name.
func pathLabel(l i18n.Localizer, path string) string {
	var words, key []string
	for _, seg := range strings.Split(path, ".") {
		if n, err := strconv.Atoi(seg); err == nil {
			words = append(words, strconv.Itoa(n+1))
			continue
		}
		key = append(key, seg)
		k := strings.Join(key, ".")
		id, ok := summaryLabels[k]
		if !ok {
			id, ok = businessTitles[k]
		}
		if ok {
			words = append(words, l.T(id))
		} else {
			words = append(words, schemaform.Humanize(seg))
		}
	}
	return strings.Join(words, " ")
}
