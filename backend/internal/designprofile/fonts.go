package designprofile

import "strings"

// ContractFonts are the font slugs a theme implementing the settings contract bundles.
var ContractFonts = []string{
	"system", "inter", "roboto", "open-sans", "lato", "montserrat", "poppins", "source-sans-3",
	"nunito", "raleway", "work-sans", "merriweather", "playfair-display", "lora", "libre-baskerville",
}

// FontMatch is the nearest contract font for a detected family.
type FontMatch struct {
	Slug    string // one of ContractFonts
	Exact   bool   // the family is the contract font itself
	NonFree bool   // the detected family has no free licence (or comes from a paid service)
	From    string // the detected family, quotes stripped
}

// fontTable maps a lower-case family to its contract slug. Data only.
var fontTable = map[string]string{
	// The contract families themselves.
	"system": "system", "inter": "inter", "roboto": "roboto", "open sans": "open-sans", "lato": "lato",
	"montserrat": "montserrat", "poppins": "poppins", "source sans 3": "source-sans-3", "nunito": "nunito",
	"raleway": "raleway", "work sans": "work-sans", "merriweather": "merriweather",
	"playfair display": "playfair-display", "lora": "lora", "libre baskerville": "libre-baskerville",

	// Free sans fonts.
	"noto sans": "open-sans", "source sans pro": "source-sans-3", "source sans": "source-sans-3",
	"mulish": "nunito", "nunito sans": "nunito", "dm sans": "inter", "manrope": "inter", "ibm plex sans": "inter",
	"rubik": "work-sans", "karla": "work-sans", "heebo": "roboto", "roboto flex": "roboto", "oxygen": "open-sans",
	"ubuntu": "open-sans", "fira sans": "open-sans", "cabin": "open-sans", "josefin sans": "montserrat",
	"quicksand": "nunito", "barlow": "work-sans", "hind": "open-sans", "titillium web": "work-sans",

	// Serif fonts.
	"georgia": "merriweather", "playfair": "playfair-display", "pt serif": "lora", "noto serif": "merriweather",
	"baskerville": "libre-baskerville", "crimson text": "lora",
	"crimson pro": "lora", "eb garamond": "lora", "cormorant garamond": "playfair-display", "bitter": "merriweather",
	"times new roman": "merriweather", "times": "merriweather", "cambria": "merriweather", "garamond": "lora",
	"source serif pro": "merriweather", "source serif 4": "merriweather",

	// Commercial fonts: approximated.
	"proxima nova": "montserrat", "helvetica neue": "system", "helvetica": "system", "arial": "system",
	"futura": "poppins", "gotham": "montserrat", "avenir": "nunito", "avenir next": "nunito",
	"brandon grotesque": "raleway", "freight text": "lora", "freight sans": "lato", "museo sans": "nunito",
	"din": "work-sans", "gill sans": "lato", "myriad pro": "source-sans-3", "calibri": "lato",
	"segoe ui": "system", "verdana": "system", "tahoma": "system", "trebuchet ms": "open-sans",

	// Generic families.
	"sans-serif": "system", "system-ui": "system", "-apple-system": "system", "blinkmacsystemfont": "system",
	"ui-sans-serif": "system", "serif": "merriweather", "ui-serif": "merriweather",
}

// nonFree are the table families that are not freely licensed.
var nonFree = map[string]bool{
	"proxima nova": true, "helvetica neue": true, "helvetica": true, "arial": true, "futura": true,
	"gotham": true, "avenir": true, "avenir next": true, "brandon grotesque": true, "freight text": true,
	"freight sans": true, "museo sans": true, "din": true, "gill sans": true, "myriad pro": true,
	"calibri": true,
}

// NearestFont maps a CSS font stack to a contract font slug. Only the first family counts
// (quotes stripped, case-insensitive). An unknown family falls back by keyword: a stack
// naming serif gives merriweather, anything else system, with Exact false.
func NearestFont(stack, provider string) FontMatch {
	first, _, _ := strings.Cut(stack, ",")
	family := strings.TrimSpace(strings.Trim(strings.TrimSpace(first), `"'`))
	key := strings.ToLower(family)
	lower := strings.ToLower(stack)
	m := FontMatch{From: family, NonFree: provider == "adobe"}
	slug, ok := fontTable[key]
	switch {
	case ok:
		m.Slug = slug
		m.Exact = isContractFamily(key)
		m.NonFree = m.NonFree || nonFree[key]
	case strings.Contains(lower, "serif") && !strings.Contains(lower, "sans-serif"):
		m.Slug = "merriweather"
	default:
		m.Slug = "system"
	}
	return m
}

// isContractFamily reports whether key (lower-case) is the display name of a contract font.
func isContractFamily(key string) bool {
	for _, slug := range ContractFonts {
		if key == strings.ReplaceAll(slug, "-", " ") {
			return true
		}
	}
	return false
}
