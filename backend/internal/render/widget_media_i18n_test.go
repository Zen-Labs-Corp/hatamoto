package render

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
)

func renderWidgetLocalized(t *testing.T, kind string, p map[string]any, l i18n.Localizer) string {
	t.Helper()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Doc = &builder.Doc{V: 2, Nodes: []*builder.Node{{ID: "w", T: kind, P: p}}}
	v.Localizer = l
	var b strings.Builder
	if err := e.RenderPage(&b, v); err != nil {
		t.Fatal(err)
	}
	return mainInner(t, b.String())
}

func TestMediaWidgetsLocalized(t *testing.T) {
	nl := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.video.play":   "[nl] Play {title}",
		"core.pdf.download": "[nl] PDF",
		"core.pdf.cant_see": "[nl] Cant",
		"core.pdf.document": "[nl] Doc",
		"core.video.title":  "[nl] Clip",
	}}).For("nl")
	vid := renderWidgetLocalized(t, "video", map[string]any{"url": "/clip.mp4"}, nl)
	if !strings.Contains(vid, "[nl] Play [nl] Clip") {
		t.Errorf("video label not localized: %s", vid)
	}
	pdf := renderWidgetLocalized(t, "pdf", map[string]any{"src": "/media/b.pdf"}, nl)
	for _, want := range []string{">[nl] PDF</a>", ">[nl] Cant </span>", `title="[nl] Doc"`} {
		if !strings.Contains(pdf, want) {
			t.Errorf("missing %s in %s", want, pdf)
		}
	}
	en := renderWidgetLocalized(t, "pdf", map[string]any{"src": "/media/b.pdf"}, i18n.Localizer{})
	if !strings.Contains(en, ">Can't see it? </span>") || !strings.Contains(en, ">Download PDF</a>") {
		t.Errorf("English changed: %s", en)
	}
}

func TestPDFCantSeeLiteralMatchesCatalog(t *testing.T) {
	if got := englishLocalizer.T(idPDFCantSee); got != "Can't see it?" {
		t.Errorf("catalog text %q differs from the template literal", got)
	}
}
