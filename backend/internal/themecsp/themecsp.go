// Package themecsp holds the rules for the font and style hosts a theme lists
// in theme.json "csp" (fontHosts, styleHosts): strict for theme check and pack,
// lenient at runtime.
package themecsp

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// MaxHosts caps each list.
const MaxHosts = 8

// Hosts are https origins ("https://fonts.example.com") in declared order,
// without duplicates.
type Hosts struct{ Font, Style []string }

// hostPattern is a DNS name of at least two labels, lower case.
var hostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// maxHostLen is the longest DNS name (253 characters); labels are capped at 63
// by hostPattern.
const maxHostLen = 253

// Origin normalises one entry: "Fonts.Example.com" or
// "https://fonts.example.com" becomes "https://fonts.example.com". Other
// schemes, wildcards, ports, paths, queries, IP literals and CSP keywords are
// refused.
func Origin(entry string) (string, error) {
	host := strings.TrimPrefix(strings.ToLower(entry), "https://")
	if len(host) > maxHostLen || !hostPattern.MatchString(host) {
		return "", errors.New("not a host name")
	}
	if last := host[strings.LastIndex(host, ".")+1:]; last[0] >= '0' && last[0] <= '9' {
		return "", errors.New("IP address")
	}
	return "https://" + host, nil
}

type decl struct {
	FontHosts  jsontext.Value `json:"fontHosts"`
	StyleHosts jsontext.Value `json:"styleHosts"`
}

// Parse strictly reads a theme.json "csp" value and returns the first problem.
// Absent or null input is valid and yields zero Hosts; other members (such as
// strictScripts) are ignored.
func Parse(csp jsontext.Value) (Hosts, error) {
	if len(csp) == 0 || string(csp) == "null" {
		return Hosts{}, nil
	}
	var d decl
	if err := jsonx.Unmarshal(csp, &d, jsonx.StoredLoose); err != nil {
		return Hosts{}, errors.New(`"csp" must be an object`)
	}
	font, err := parseList("fontHosts", d.FontHosts, true)
	if err != nil {
		return Hosts{}, err
	}
	style, err := parseList("styleHosts", d.StyleHosts, true)
	if err != nil {
		return Hosts{}, err
	}
	return Hosts{Font: font, Style: style}, nil
}

// Lenient reads the two members as LoadTheme sees them, dropping what Parse
// refuses. It never fails.
func Lenient(font, style jsontext.Value) Hosts {
	f, _ := parseList("fontHosts", font, false)
	s, _ := parseList("styleHosts", style, false)
	return Hosts{Font: f, Style: s}
}

func parseList(name string, raw jsontext.Value, strict bool) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []jsontext.Value
	if err := jsonx.Unmarshal(raw, &items, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("csp.%s must be a list of host names", name)
	}
	if strict && len(items) > MaxHosts {
		return nil, fmt.Errorf("csp.%s: more than %d hosts", name, MaxHosts)
	}
	var out []string
	seen := map[string]bool{}
	for i, item := range items {
		var s string
		if item.Kind() != '"' || jsonx.Unmarshal(item, &s, jsonx.StoredLoose) != nil {
			if strict {
				return nil, fmt.Errorf("csp.%s: entry %d is not a string", name, i+1)
			}
			continue
		}
		o, err := Origin(s)
		if err != nil {
			if strict {
				return nil, fmt.Errorf("csp.%s: %q is not an https host name (want fonts.example.com or https://fonts.example.com)", name, s)
			}
			continue
		}
		if seen[o] {
			if strict {
				return nil, fmt.Errorf("csp.%s: duplicate host %q", name, s)
			}
			continue
		}
		if len(out) >= MaxHosts {
			break
		}
		seen[o] = true
		out = append(out, o)
	}
	return out, nil
}
