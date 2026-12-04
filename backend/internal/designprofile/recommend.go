package designprofile

import "sort"

// Candidate is a theme that could be offered for a profile. The admin converts registry
// entries and installed themes into candidates.
type Candidate struct {
	Name, Title, SiteType, Screenshot, Homepage string
	Dark                                        bool // the theme is a dark design
	Installed                                   bool
	FirstParty                                  bool
	Featured                                    bool
	Contract                                    bool // declares the settings contract
}

// Recommend drops the starter, de-duplicates by Name (an installed entry wins), scores each
// candidate against p and returns at most max, best first (ties by name).
func Recommend(p Profile, starter string, cands []Candidate, max int) []Candidate {
	byName := map[string]Candidate{}
	for _, c := range cands {
		if c.Name == "" || c.Name == starter {
			continue
		}
		prev, seen := byName[c.Name]
		if !seen {
			byName[c.Name] = c
			continue
		}
		byName[c.Name] = mergeCandidates(prev, c)
	}
	out := make([]Candidate, 0, len(byName))
	for _, c := range byName {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		si, sj := score(p, out[i]), score(p, out[j])
		if si != sj {
			return si > sj
		}
		return out[i].Name < out[j].Name
	})
	if max >= 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

// mergeCandidates keeps the installed entry's facts and fills its gaps from the other.
func mergeCandidates(a, b Candidate) Candidate {
	if b.Installed && !a.Installed {
		a, b = b, a
	}
	fill := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	fill(&a.Title, b.Title)
	fill(&a.SiteType, b.SiteType)
	fill(&a.Screenshot, b.Screenshot)
	fill(&a.Homepage, b.Homepage)
	a.FirstParty = a.FirstParty || b.FirstParty
	a.Featured = a.Featured || b.Featured
	a.Contract = a.Contract || b.Contract
	return a
}

func score(p Profile, c Candidate) int {
	s := 0
	if p.SiteType != "" && c.SiteType == p.SiteType {
		s += 3
	}
	switch {
	case c.Dark == p.Dark:
		s += 2
	case p.Dark:
		s -= 2
	}
	for _, b := range []struct {
		on bool
		n  int
	}{{c.Contract, 2}, {c.Installed, 1}, {c.FirstParty, 1}, {c.Featured, 1}} {
		if b.on {
			s += b.n
		}
	}
	return s
}
