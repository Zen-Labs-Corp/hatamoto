package wpimport

import (
	"regexp"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

// WordPress writes the layout classes of a Buttons or Group block (Row and
// Stack are groups) only when it renders the page: is-layout-flex,
// is-content-justification-center, is-vertical, is-nowrap. The body in an
// export file has the bare wrapper, and the settings in the block comment,
// which the converter strips. So centred buttons and rows came out on the
// left and stacked. blockLayoutClasses adds the classes WordPress would.

var blockLayoutRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?s)(<!--\s+wp:(?:core/)?(buttons|group)\s+(?:(\{.*?\})\s+)?-->\s*<(?:div|section|main|article|aside|header|footer)\s+class=")([^"]*)"`)
})

func blockLayoutClasses(s string) string {
	if !strings.Contains(s, "wp:buttons") && !strings.Contains(s, "wp:group") && !strings.Contains(s, "wp:core/") {
		return s
	}
	return blockLayoutRe().ReplaceAllStringFunc(s, func(m string) string {
		p := blockLayoutRe().FindStringSubmatch(m)
		var a struct {
			Layout struct {
				Type           string `json:"type"`
				JustifyContent string `json:"justifyContent"`
				Orientation    string `json:"orientation"`
				FlexWrap       string `json:"flexWrap"`
			} `json:"layout"`
		}
		if p[3] != "" && jsonx.Unmarshal([]byte(p[3]), &a, remoteOpts) != nil {
			return m
		}
		l := a.Layout
		flex := l.Type == "flex" || p[2] == "buttons"
		if !flex {
			return m
		}
		have := map[string]bool{}
		for _, c := range strings.Fields(p[4]) {
			have[c] = true
		}
		var add []string
		for _, c := range []string{"is-layout-flex", justification(l.JustifyContent), map[bool]string{true: "is-vertical"}[l.Orientation == "vertical"], map[bool]string{true: "is-nowrap"}[l.FlexWrap == "nowrap"]} {
			if c != "" && !have[c] {
				add = append(add, c)
			}
		}
		if len(add) == 0 {
			return m
		}
		return p[1] + strings.TrimSpace(p[4]+" "+strings.Join(add, " ")) + `"`
	})
}

func justification(v string) string {
	switch v {
	case "left", "center", "right", "space-between":
		return "is-content-justification-" + v
	}
	return ""
}
