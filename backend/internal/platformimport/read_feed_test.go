package platformimport

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func readFixtureFeed(t *testing.T, file string) *Export {
	t.Helper()
	data, err := os.ReadFile("testdata/feed/" + file)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := readFeed(data, file, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return exp
}

func TestFeedReaderRSS(t *testing.T) {
	exp := readFixtureFeed(t, "rss.xml")
	if exp.Source != SourceFeed || exp.Title != "Dispatches from the Workshop" || exp.Ref != "https://news.example.test/" ||
		len(exp.Posts) != 3 || len(exp.Authors) != 2 || len(exp.Tags) != 3 || exp.NeedsAuthor {
		t.Fatalf("export = %+v", exp)
	}
	p := exp.Posts[0]
	if p.ID != "item-1" || p.Slug != "bench-notes" || p.Status != StatusPublished || p.SummaryOnly ||
		!strings.Contains(p.HTML, "new vise") || strings.Join(p.OldPaths, ",") != "/2025/04/bench-notes" ||
		strings.Join(p.TagIDs, ",") != "workshop,tools" || p.PublishedAt.Year() != 2025 {
		t.Errorf("item 1 = %+v", p)
	}
	d := exp.Posts[2]
	if d.Status != StatusDraft || !d.SummaryOnly || len(d.OldPaths) != 0 || d.HTML == "" {
		t.Errorf("summary-only item = %+v", d)
	}
	if len(exp.Warnings) != 1 {
		t.Errorf("warnings = %v", exp.Warnings)
	}
}

func TestFeedReaderAtom(t *testing.T) {
	exp := readFixtureFeed(t, "atom.xml")
	if exp.Ref != "https://ledger.example.test/atom.xml" || len(exp.Posts) != 2 || len(exp.Authors) != 1 || len(exp.Tags) != 2 || exp.NeedsAuthor {
		t.Fatalf("export = %+v", exp)
	}
	p := exp.Posts[0]
	if p.Slug != "week-22" || p.Status != StatusPublished || p.HTML != "<p>Numbers went up, a little.</p>" ||
		strings.Join(p.OldPaths, ",") != "/notes/week-22" || len(p.AuthorIDs) != 1 {
		t.Errorf("entry 1 = %+v", p)
	}
	if got := fmtExport(exp); strings.Contains(got, "priya@") {
		t.Error("an email address reached the export")
	}
}

func TestFeedReaderRefusesComplexOrUnsafeXML(t *testing.T) {
	lim := DefaultLimits()
	deep := `<rss><channel>` + strings.Repeat("<a>", 65) + strings.Repeat("</a>", 65) + `</channel></rss>`
	if _, err := readFeed([]byte(deep), "deep.xml", lim); !errors.Is(err, ErrTooComplex) {
		t.Errorf("depth: %v", err)
	}
	lim.XMLElements = 10
	many := `<rss><channel>` + strings.Repeat("<a/>", 20) + `</channel></rss>`
	if _, err := readFeed([]byte(many), "many.xml", lim); !errors.Is(err, ErrTooComplex) {
		t.Errorf("elements: %v", err)
	}
	ent := `<?xml version="1.0"?><!DOCTYPE rss [<!ENTITY x "boom">]><rss><channel><title>&x;</title></channel></rss>`
	if _, err := readFeed([]byte(ent), "ent.xml", DefaultLimits()); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("entity: %v", err)
	}
	latin := `<?xml version="1.0" encoding="iso-8859-1"?><rss><channel/></rss>`
	if _, err := readFeed([]byte(latin), "l.xml", DefaultLimits()); err == nil {
		t.Error("iso-8859-1 accepted")
	}
	if _, err := readFeed([]byte(`<html/>`), "h.xml", DefaultLimits()); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("html: %v", err)
	}
}

func TestFeedReaderItemCap(t *testing.T) {
	lim := DefaultLimits()
	lim.Items = 1
	data := `<rss><channel><item><title>a</title></item><item><title>b</title></item></channel></rss>`
	if _, err := readFeed([]byte(data), "x.xml", lim); !errors.Is(err, ErrTooComplex) {
		t.Fatalf("err = %v", err)
	}
}
