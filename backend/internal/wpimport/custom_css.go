package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

// settingCSS is the setting key of the Additional CSS (see KindSetting).
const settingCSS = "css.additional"

// cssSize reads "1.2 KB".
func cssSize(css string) string { return fmt.Sprintf("%.1f KB", float64(len(css))/1024) }

// planCustomCSS decides what the import stores for css and what the report
// says. CSS that passes the owner-CSS validator is stored as it is. CSS that
// fails is stored without the declarations and at-rules that fail on their
// own (dropUnsafeDeclarations), and the report names them. When that does not
// leave valid CSS with a rule in it, the CSS is kept as a comment, so nothing
// is lost and none of it applies; when even that is over the size limit only
// the report keeps the reason.
func planCustomCSS(css string) (store, status string) {
	css = strings.ReplaceAll(css, "\r\n", "\n")
	size := cssSize(css)
	issue := render.ValidateCustomCSS(css)
	if issue == nil {
		return css, "imported (" + size + ") into Theme > Additional CSS"
	}
	// One old rule (an IE behavior: or expression()) should not cost the rest:
	// leave out the declarations that fail on their own, keep the others.
	if kept, dropped := dropUnsafeDeclarations(css); len(dropped) > 0 && strings.Contains(kept, "{") && render.ValidateCustomCSS(kept) == nil { // "{": a rule is left
		return kept, "imported (" + cssSize(kept) + ") into Theme > Additional CSS; left out " + droppedList(dropped)
	}
	body := strings.ReplaceAll(strings.ReplaceAll(css, "\x00", ""), "*/", "* /")
	commented := "/* Skipped by the WordPress import (" + issue.Error() + "): " + body + " */\n"
	if render.ValidateCustomCSS(commented) != nil {
		return "", "refused: " + issue.Error() + "; too large to keep as a comment"
	}
	return commented, "refused: " + issue.Error() + "; kept as a comment in Theme > Additional CSS"
}

// dropUnsafeDeclarations splits css at the semicolons and braces that end its
// declarations and at-rules (outside comments, strings and parentheses) and
// removes each piece the owner-CSS validator refuses on its own. The caller
// validates the result as a whole again: this only decides what to keep.
func dropUnsafeDeclarations(css string) (kept string, dropped []string) {
	var b strings.Builder
	start, depth := 0, 0
	flush := func(end int, term byte) {
		piece := css[start:end]
		if strings.TrimSpace(piece) != "" && render.ValidateCustomCSS(piece) != nil {
			dropped = append(dropped, strings.Join(strings.Fields(piece), " "))
			if term == ';' {
				return // the piece and its semicolon go
			}
			piece = ""
		}
		b.WriteString(piece)
		if term != 0 {
			b.WriteByte(term)
		}
	}
	for i := 0; i < len(css); i++ {
		switch c := css[i]; {
		case c == '\\':
			i++ // the escaped byte is never a boundary
		case c == '/' && i+1 < len(css) && css[i+1] == '*':
			if j := strings.Index(css[i+2:], "*/"); j >= 0 {
				i += j + 3
			} else {
				i = len(css)
			}
		case c == '"' || c == '\'':
			for i++; i < len(css) && css[i] != c && css[i] != '\n'; i++ {
				if css[i] == '\\' {
					i++
				}
			}
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case depth == 0 && (c == ';' || c == '{' || c == '}'):
			flush(i, c)
			start = i + 1
		}
	}
	if start < len(css) {
		flush(len(css), 0)
	}
	return b.String(), dropped
}

// droppedList names the pieces left out of the custom CSS for the report: the
// first three, each cut to 60 characters, and how many more.
func droppedList(dropped []string) string {
	shown := make([]string, 0, 3)
	for _, d := range dropped[:min(len(dropped), 3)] {
		if r := []rune(d); len(r) > 60 {
			d = string(r[:60]) + "..."
		}
		shown = append(shown, "\""+d+"\"")
	}
	out := fmt.Sprintf("%d unsupported declaration", len(dropped))
	if len(dropped) != 1 {
		out += "s"
	}
	out += ": " + strings.Join(shown, ", ")
	if more := len(dropped) - len(shown); more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}

// customCSSValue is the JSON string stored under render.AdditionalCSSKey. It
// escapes <, > and & (like the v1 encoder) so a stored "</style>" can never
// close a style element if the value reaches HTML.
func customCSSValue(store string) []byte {
	raw, _ := jsonx.Marshal(store, jsonx.HTMLSafe)
	return raw
}

func (r *Runner) setCustomCSSStatus(s string) {
	if r.res.Report != nil {
		r.res.Report.CustomCSS = s
	}
}

// importCustomCSS stores the old site's custom CSS in Theme > Additional CSS.
// A failure is a warning: the content import goes on.
func (r *Runner) importCustomCSS(ctx context.Context) {
	css := r.dump.CustomCSS
	if strings.TrimSpace(css) == "" {
		return
	}
	store, status := planCustomCSS(css)
	if store != "" {
		have := ""
		if cfg, err := r.d.Site.Get(ctx); err == nil {
			have = render.AdditionalCSS(cfg.ThemeExtra)
		}
		switch {
		case !r.settingOpen(settingCSS, "Additional CSS (Theme > Additional CSS)", have, store):
			status = "not imported: the Additional CSS was changed here since the last import, so it was kept"
		default:
			if err := r.d.Site.PatchThemeExtra(ctx, render.AdditionalCSSKey, customCSSValue(store)); err != nil {
				r.res.Warnings = append(r.res.Warnings, "custom CSS not imported: "+err.Error())
				status = "not imported: " + err.Error()
				break
			}
			r.settingSet(ctx, settingCSS, store)
		}
	}
	r.setCustomCSSStatus(status)
	r.say("settings", "custom CSS: %s", status)
}

// customCSS reads the newest published item of the custom_css type, "" when
// there is none or it cannot be read.
func (s *RESTSource) customCSS(ctx context.Context, base string) string {
	var posts []restPost
	q := url.Values{"status": {"publish"}, "per_page": {"1"}, "orderby": {"modified"}, "context": {"edit"}}
	if _, err := s.c.JSON(ctx, "/wp/v2/"+base, q, &posts); err != nil || len(posts) == 0 {
		return ""
	}
	if c := posts[0].Content; c.Raw != "" {
		return c.Raw
	}
	return posts[0].Content.Rendered
}
