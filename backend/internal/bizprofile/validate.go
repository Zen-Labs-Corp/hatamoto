package bizprofile

import (
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Field limits, equal to the site settings contact limits.
const (
	maxTextLen  = 200
	maxDescLen  = 1000 // the description is prose in a textarea
	maxPhoneLen = 50
	maxURLLen   = 2000
	// maxListItems keeps each list short enough for the 64-element array cap
	// of the render.site_graph plugin filter.
	maxListItems = 50
	// maxRadiusKm keeps the radius in metres a finite JSON number.
	maxRadiusKm = 20000
)

// Types are the business types a profile may name: LocalBusiness and a curated
// set of its schema.org subtypes.
var Types = []string{
	"LocalBusiness",
	"AccountingService",
	"Aquarium",
	"AutoRepair",
	"BarOrPub",
	"Bakery",
	"BeautySalon",
	"BookStore",
	"Brewery",
	"BuddhistTemple",
	"CafeOrCoffeeShop",
	"CatholicChurch",
	"ChildCare",
	"Church",
	"ClothingStore",
	"DaySpa",
	"Dentist",
	"Distillery",
	"Electrician",
	"EmploymentAgency",
	"EventVenue",
	"FastFoodRestaurant",
	"FinancialService",
	"FitnessCenter",
	"Florist",
	"GeneralContractor",
	"HairSalon",
	"HardwareStore",
	"HealthClub",
	"HinduTemple",
	"HomeAndConstructionBusiness",
	"HVACBusiness",
	"IceCreamShop",
	"InsuranceAgency",
	"LegalService",
	"Library",
	"LodgingBusiness",
	"MedicalBusiness",
	"MedicalClinic",
	"Mosque",
	"MovingCompany",
	"Museum",
	"Notary",
	"Optician",
	"Park",
	"PerformingArtsTheater",
	"Physician",
	"Physiotherapy",
	"PlaceOfWorship",
	"Plumber",
	"ProfessionalService",
	"RealEstateAgent",
	"Restaurant",
	"RoofingContractor",
	"SelfStorage",
	"ShoppingCenter",
	"SportsActivityLocation",
	"Store",
	"Synagogue",
	"TouristAttraction",
	"TravelAgency",
	"VeterinaryCare",
	"Winery",
	"Zoo",
}

// IsFoodType reports whether a business type is a schema.org FoodEstablishment
// subtype, the only types that define acceptsReservations and hasMenu.
func IsFoodType(t string) bool {
	switch t {
	case "Restaurant", "BarOrPub", "Bakery", "CafeOrCoffeeShop",
		"Winery", "Brewery", "Distillery", "IceCreamShop", "FastFoodRestaurant":
		return true
	}
	return false
}

// Days are the day names an opening hours block may list.
var Days = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

var (
	timeRE     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`) })
	currencyRE = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z]{3}$`) })
	decimalRE  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`) })
	naicsRE    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\d{2,6}$`) })
	isicRE     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\d{4}$`) })
	dunsRE     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\d{9}$`) })
	leiRE      = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Z0-9]{20}$`) })
	glnRE      = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\d{13}$`) })
)

// ParseDecimal parses a decimal number: digits with an optional sign, fraction
// (a leading or trailing dot is fine) and exponent. Unlike strconv.ParseFloat it
// rejects hex floats, Inf, NaN and underscores, so a stored value always prints
// as a JSON number.
func ParseDecimal(v string) (float64, bool) {
	if !decimalRE().MatchString(v) {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// Code names a rule a business profile breaks, so a caller can word the
// message in its own language.
type Code string

// Codes of Problem. The comments name the Args keys a code carries.
const (
	CodeInheritOnce     Code = "inherit_once"
	CodeTooLong         Code = "too_long" // n
	CodeEmail           Code = "email"
	CodeWebAddress      Code = "web_address"
	CodeTime            Code = "time"
	CodeDate            Code = "date"
	CodeRange           Code = "range" // min, max
	CodeName            Code = "name"
	CodePrice           Code = "price"
	CodeTooMany         Code = "too_many" // n
	CodeFoundingDate    Code = "founding_date"
	CodeWholeFromZero   Code = "whole_from_zero"
	CodeNotBelowMin     Code = "not_below_min"
	CodeOrgAddress      Code = "org_address"
	CodeBusinessType    Code = "business_type"
	CodeLatLng          Code = "lat_lng"
	CodeDays            Code = "days"
	CodeTimesOrClosed   Code = "times_or_closed"
	CodeCurrency        Code = "currency"
	CodeNAICS           Code = "naics"
	CodeISIC            Code = "isic"
	CodeDUNS            Code = "duns"
	CodeLEI             Code = "lei"
	CodeGLN             Code = "gln"
	CodeRadius          Code = "radius"
	CodeServiceURL      Code = "service_url"
	CodePriceOrder      Code = "price_order"
	CodeValue           Code = "value"
	CodeNumber          Code = "number"
	CodeWholeFromOne    Code = "whole_from_one"
	CodeRatingValue     Code = "rating_value"
	CodeDefaultInherits Code = "default_inherits"
	CodeRatingNumber    Code = "rating_number"
	CodeRatingBounds    Code = "rating_bounds"
	CodeCountType       Code = "count_type"
)

// Codes lists every Code Check and CheckDefault return, for callers that word them.
var Codes = []Code{
	CodeInheritOnce,
	CodeTooLong,
	CodeEmail,
	CodeWebAddress,
	CodeTime,
	CodeDate,
	CodeRange,
	CodeName,
	CodePrice,
	CodeTooMany,
	CodeFoundingDate,
	CodeWholeFromZero,
	CodeNotBelowMin,
	CodeOrgAddress,
	CodeBusinessType,
	CodeLatLng,
	CodeDays,
	CodeTimesOrClosed,
	CodeCurrency,
	CodeNAICS,
	CodeISIC,
	CodeDUNS,
	CodeLEI,
	CodeGLN,
	CodeRadius,
	CodeServiceURL,
	CodePriceOrder,
	CodeValue,
	CodeNumber,
	CodeWholeFromOne,
	CodeRatingValue,
	CodeDefaultInherits,
	CodeRatingNumber,
	CodeRatingBounds,
	CodeCountType,
}

// Problem is one rule a profile field breaks. Code names the rule; Args holds
// the values the message shows, formatted exactly as Msg prints them ("n" for
// a count, "min" and "max" for a range); Msg is the English message Validate
// returns.
type Problem struct {
	Code Code
	Args map[string]string
	Msg  string
}

func plain(c Code, msg string) Problem { return Problem{Code: c, Msg: msg} }

func tooLong(max int) Problem {
	return Problem{Code: CodeTooLong, Args: map[string]string{"n": strconv.Itoa(max)}, Msg: fmt.Sprintf("Use at most %d characters.", max)}
}

func tooMany(max int) Problem {
	return Problem{Code: CodeTooMany, Args: map[string]string{"n": strconv.Itoa(max)}, Msg: fmt.Sprintf("Add at most %d items.", max)}
}

func between(min, max string) Problem {
	return Problem{Code: CodeRange, Args: map[string]string{"min": min, "max": max}, Msg: fmt.Sprintf("Enter a number between %s and %s.", min, max)}
}

// messages returns the English message per path (a non-nil map).
func messages(ps map[string]Problem) map[string]string {
	out := make(map[string]string, len(ps))
	for path, p := range ps {
		out[path] = p.Msg
	}
	return out
}

// Validate checks a profile and returns a message per offending field, keyed by
// the dotted JSON path (list items carry their index: "opening_hours.0.opens").
// An empty map means the profile is valid. NoInherit keys must name inheritable
// fields, once each.
func Validate(p Profile) map[string]string { return messages(Check(p)) }

// Check is Validate with typed problems.
func Check(p Profile) map[string]Problem {
	errs := map[string]Problem{}
	seen := map[string]bool{}
	for _, k := range p.NoInherit {
		if _, ok := inheritPaths[k]; !ok || seen[k] {
			errs["no_inherit"] = plain(CodeInheritOnce, "Use each inheritable field at most once.")
			break
		}
		seen[k] = true
	}
	text := func(path, v string) {
		if utf8.RuneCountInString(v) > maxTextLen {
			errs[path] = tooLong(maxTextLen)
		}
	}
	phone := func(path, v string) {
		if utf8.RuneCountInString(v) > maxPhoneLen {
			errs[path] = tooLong(maxPhoneLen)
		}
	}
	email := func(path, v string) {
		if v == "" {
			return
		}
		if utf8.RuneCountInString(v) > maxTextLen {
			errs[path] = tooLong(maxTextLen)
		} else if a, err := mail.ParseAddress(v); err != nil || a.Address != v {
			errs[path] = plain(CodeEmail, "Enter a valid email address.")
		}
	}
	link := func(path, v string) {
		if v == "" {
			return
		}
		if utf8.RuneCountInString(v) > maxURLLen {
			errs[path] = tooLong(maxURLLen)
		} else if !isHTTPURL(v) {
			errs[path] = plain(CodeWebAddress, "Enter a full web address starting with http:// or https://.")
		}
	}
	clock := func(path, v string) {
		if v != "" && !timeRE().MatchString(v) {
			errs[path] = plain(CodeTime, "Use a 24 hour time such as 09:00.")
		}
	}
	date := func(path, v string) {
		if v == "" {
			return
		}
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			errs[path] = plain(CodeDate, "Use a date such as 2030-01-31.")
		}
	}
	coord := func(path, v string, limit float64) {
		if v == "" {
			return
		}
		if f, ok := ParseDecimal(v); !ok || f < -limit || f > limit {
			errs[path] = between(fmt.Sprintf("-%g", limit), fmt.Sprintf("%g", limit))
		}
	}

	ident := func(path, v string, re func() *regexp.Regexp, code Code, msg string) {
		if v != "" && !re().MatchString(strings.ToUpper(v)) {
			errs[path] = plain(code, msg)
		}
	}
	// named checks a row that needs a name; the repeater cannot drop an
	// otherwise empty row whose switch always counts as set.
	named := func(path, name string) {
		if strings.TrimSpace(name) == "" {
			errs[path+".name"] = plain(CodeName, "Enter a name.")
			return
		}
		text(path+".name", name)
	}
	money := func(path, v string) {
		if v == "" {
			return
		}
		if f, ok := ParseDecimal(v); !ok || f < 0 {
			errs[path] = plain(CodePrice, "Enter a price of 0 or more, such as 49.90.")
		}
	}
	texts := func(key string, vs []string) {
		for i, v := range vs {
			text(key+"."+strconv.Itoa(i), v)
		}
	}
	people := func(key string, ps []Person) {
		for i, v := range ps {
			at := key + "." + strconv.Itoa(i)
			named(at, v.Name)
			link(at+".url", v.URL)
		}
	}

	for key, n := range map[string]int{
		"founders": len(p.Founders), "memberships": len(p.Memberships), "brands": len(p.Brands), "payment_methods": len(p.PaymentMethods),
		"knows_about": len(p.KnowsAbout), "awards": len(p.Awards), "services": len(p.Services), "amenities": len(p.Amenities),
		"additional_properties": len(p.AdditionalProperties),
	} {
		if n > maxListItems {
			errs[key] = tooMany(maxListItems)
		}
	}

	text("name", p.Name)
	text("catalog_name", p.CatalogName)
	text("tax_id", p.TaxID)
	text("vat_id", p.VATID)
	text("alternate_name", p.AlternateName)
	if utf8.RuneCountInString(p.Description) > maxDescLen {
		errs["description"] = tooLong(maxDescLen)
	}
	text("slogan", p.Slogan)
	text("country_name", p.CountryName)
	if utf8.RuneCountInString(p.Image) > maxURLLen {
		errs["image"] = tooLong(maxURLLen)
	}
	if v := p.FoundingDate; v != "" && !isFoundingDate(v) {
		errs["founding_date"] = plain(CodeFoundingDate, "Use a year or a date such as 2009, 2009-05 or 2009-05-17.")
	}
	if p.EmployeesMin < 0 {
		errs["employees_min"] = plain(CodeWholeFromZero, "Enter a whole number of 0 or more.")
	}
	if p.EmployeesMax < 0 {
		errs["employees_max"] = plain(CodeWholeFromZero, "Enter a whole number of 0 or more.")
	} else if p.EmployeesMax > 0 && p.EmployeesMin > p.EmployeesMax {
		errs["employees_max"] = plain(CodeNotBelowMin, "Enter a number that is not lower than the minimum.")
	}
	switch p.OrgAddress {
	case "", OrgAddressLocale, OrgAddressLocaleOrSite:
	default:
		errs["org_address"] = plain(CodeOrgAddress, "Choose one of the listed address options.")
	}
	if p.BusinessType != "" && !isType(p.BusinessType) {
		errs["business_type"] = plain(CodeBusinessType, "Choose a business type from the list.")
	}
	a := p.Address
	text("address.street", a.Street)
	text("address.city", a.City)
	text("address.state", a.State)
	text("address.postal_code", a.PostalCode)
	text("address.country", a.Country)
	text("address.po_box", a.POBox)
	coord("address.lat", a.Lat, 90)
	coord("address.lng", a.Lng, 180)
	if (a.Lat == "") != (a.Lng == "") {
		missing := "address.lng"
		if a.Lng != "" {
			missing = "address.lat"
		}
		if _, bad := errs[missing]; !bad {
			errs[missing] = plain(CodeLatLng, "Enter both latitude and longitude.")
		}
	}
	link("address.map_url", a.MapURL)
	link("address.gbp_url", a.GBPURL)
	phone("phone", p.Phone)
	phone("fax", p.Fax)
	email("email", p.Email)
	text("hours_note", p.HoursNote)
	for i, c := range p.ContactPoints {
		at := func(k string) string { return "contact_points." + strconv.Itoa(i) + "." + k }
		text(at("type"), c.Type)
		text(at("name"), c.Name)
		text(at("area_served"), c.AreaServed)
		text(at("available_language"), c.AvailableLanguage)
		phone(at("phone"), c.Phone)
		email(at("email"), c.Email)
	}
	for i, h := range p.OpeningHours {
		at := func(k string) string { return "opening_hours." + strconv.Itoa(i) + "." + k }
		for _, d := range h.Days {
			if !isDay(d) {
				errs[at("days")] = plain(CodeDays, "Choose days of the week.")
				break
			}
		}
		clock(at("opens"), h.Opens)
		clock(at("closes"), h.Closes)
	}
	for i, h := range p.SpecialHours {
		at := func(k string) string { return "special_hours." + strconv.Itoa(i) + "." + k }
		date(at("from"), h.From)
		date(at("to"), h.To)
		clock(at("opens"), h.Opens)
		clock(at("closes"), h.Closes)
		if !h.Closed && h.Opens == "" && h.Closes == "" {
			errs[at("opens")] = plain(CodeTimesOrClosed, "Enter the times, or tick Closed.")
		}
	}
	for i, v := range p.AreaServed {
		text("area_served."+strconv.Itoa(i), v)
	}
	if p.Currency != "" && !currencyRE().MatchString(p.Currency) {
		errs["currency"] = plain(CodeCurrency, "Use a three letter currency code.")
	}
	text("price_range", p.PriceRange)
	text("geo_region", p.GeoRegion)
	for i, v := range p.SameAs {
		link("sameas."+strconv.Itoa(i), v)
	}
	validateRating(errs, p.Rating)
	ident("naics", p.Naics, naicsRE, CodeNAICS, "Enter 2 to 6 digits.")
	ident("isic", p.Isic, isicRE, CodeISIC, "Enter 4 digits.")
	ident("duns", p.Duns, dunsRE, CodeDUNS, "Enter 9 digits.")
	ident("lei", p.Lei, leiRE, CodeLEI, "Enter 20 letters or digits.")
	ident("gln", p.Gln, glnRE, CodeGLN, "Enter 13 digits.")
	people("founders", p.Founders)
	people("memberships", p.Memberships)
	if p.ParentOrg != (Person{}) {
		named("parent_organisation", p.ParentOrg.Name)
		link("parent_organisation.url", p.ParentOrg.URL)
	}
	texts("brands", p.Brands)
	texts("payment_methods", p.PaymentMethods)
	texts("knows_about", p.KnowsAbout)
	texts("awards", p.Awards)
	link("booking_url", p.BookingURL)
	link("order_url", p.OrderURL)
	link("menu_url", p.MenuURL)
	if v := p.ServiceRadiusKm; v != "" {
		if f, ok := ParseDecimal(v); !ok || f <= 0 || f > maxRadiusKm {
			errs["service_radius_km"] = plain(CodeRadius, "Enter a distance in kilometres.")
		}
	}
	for i, v := range p.Services {
		at := "services." + strconv.Itoa(i)
		named(at, v.Name)
		if utf8.RuneCountInString(v.Description) > maxDescLen {
			errs[at+".description"] = tooLong(maxDescLen)
		}
		switch {
		case v.URL == "":
		case strings.HasPrefix(v.URL, "/"):
			if !isSitePath(v.URL) {
				errs[at+".url"] = plain(CodeServiceURL, serviceURLMsg)
			}
		default:
			if utf8.RuneCountInString(v.URL) > maxURLLen {
				errs[at+".url"] = tooLong(maxURLLen)
			} else if !isHTTPURL(v.URL) {
				errs[at+".url"] = plain(CodeServiceURL, serviceURLMsg)
			}
		}
		money(at+".price", v.Price)
		money(at+".price_min", v.PriceMin)
		money(at+".price_max", v.PriceMax)
		if lo, ok := ParseDecimal(v.PriceMin); ok {
			if hi, ok := ParseDecimal(v.PriceMax); ok && lo > hi {
				errs[at+".price_max"] = plain(CodePriceOrder, "Price from must not be higher than Price to.")
			}
		}
		text(at+".unit_text", v.UnitText)
	}
	for i, v := range p.AdditionalProperties {
		at := "additional_properties." + strconv.Itoa(i)
		named(at, v.Name)
		if strings.TrimSpace(v.Value) == "" {
			errs[at+".value"] = plain(CodeValue, "Enter a value.")
		} else {
			text(at+".value", v.Value)
		}
		for key, n := range map[string]string{"min_value": v.MinValue, "max_value": v.MaxValue} {
			if _, ok := ParseDecimal(n); n != "" && !ok {
				errs[at+"."+key] = plain(CodeNumber, "Enter a number, such as 9.6.")
			}
		}
		text(at+".unit_text", v.UnitText)
	}
	for i, v := range p.Amenities {
		named("amenities."+strconv.Itoa(i), v.Name)
	}
	if c := p.Rating.Count; c != "" {
		if n, err := strconv.Atoi(c); err != nil || n < 1 {
			errs["rating.count"] = plain(CodeWholeFromOne, "Enter a whole number of 1 or more.")
		} else if p.Rating.Value == "" {
			errs["rating.value"] = plain(CodeRatingValue, "Enter the rating value.")
		}
	}
	return errs
}

// ValidateDefault validates the default business: like Validate, and it may
// not carry NoInherit, since nothing sits above it to inherit from.
func ValidateDefault(p Profile) map[string]string { return messages(CheckDefault(p)) }

// CheckDefault is ValidateDefault with typed problems.
func CheckDefault(p Profile) map[string]Problem {
	errs := Check(p)
	if len(p.NoInherit) > 0 {
		errs["no_inherit"] = plain(CodeDefaultInherits, "The default business inherits nothing.")
	}
	return errs
}

// validateRating checks the rating bounds and that the value lies within them
// (0 to 5 when a bound is not set).
func validateRating(errs map[string]Problem, r Rating) {
	lo, hi := 0.0, 5.0
	bound := func(path, v string, def *float64) bool {
		if v == "" {
			return true
		}
		f, ok := ParseDecimal(v)
		if !ok {
			errs[path] = plain(CodeRatingNumber, "Enter a number such as 5.")
			return false
		}
		*def = f
		return true
	}
	okBest := bound("rating.best", r.Best, &hi)
	okWorst := bound("rating.worst", r.Worst, &lo)
	if okBest && okWorst && lo >= hi {
		errs["rating.best"] = plain(CodeRatingBounds, "Enter a best rating higher than the worst.")
		return
	}
	switch r.CountType {
	case "", "ratings", "reviews":
	default:
		errs["rating.count_type"] = plain(CodeCountType, "Choose ratings or reviews.")
	}
	if r.Value == "" || !okBest || !okWorst {
		return
	}
	if f, ok := ParseDecimal(r.Value); !ok || f < lo || f > hi {
		errs["rating.value"] = between(fmt.Sprintf("%g", lo), fmt.Sprintf("%g", hi))
	}
}

func isFoundingDate(v string) bool {
	for _, layout := range []string{"2006", "2006-01", time.DateOnly} {
		if len(v) == len(layout) {
			if _, err := time.Parse(layout, v); err == nil {
				return true
			}
		}
	}
	return false
}

func isType(v string) bool {
	for _, t := range Types {
		if t == v {
			return true
		}
	}
	return false
}

func isDay(v string) bool {
	for _, d := range Days {
		if d == v {
			return true
		}
	}
	return false
}

const serviceURLMsg = "Enter a full web address starting with http:// or https://, or a path starting with a single /, such as /services/seo."

// isSitePath reports whether v is a root-relative path: one leading "/", not
// "//" or "/\\" (both can name another host), no spaces or control characters.
func isSitePath(v string) bool {
	if len(v) < 1 || utf8.RuneCountInString(v) > maxURLLen || v[0] != '/' {
		return false
	}
	if len(v) > 1 && (v[1] == '/' || v[1] == '\\') {
		return false
	}
	for _, r := range v {
		if r <= ' ' || r == 0x7f || r == '\\' {
			return false
		}
	}
	return true
}

func isHTTPURL(v string) bool {
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return false
	}
	s := strings.ToLower(u.Scheme)
	return s == "http" || s == "https"
}
