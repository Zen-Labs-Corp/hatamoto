package platformimport

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func notImported(r *Report) map[string]int {
	m := map[string]int{}
	for _, s := range r.NotImported {
		m[s.What] = s.Count
	}
	return m
}

func TestScanZip(t *testing.T) {
	r := Scan(readFixtureZip(t))
	if r.Posts != (PostCounts{Total: 5, Public: 1, Members: 1, Paid: 2, Drafts: 1}) || r.Pages.Total != 0 {
		t.Errorf("posts = %+v", r.Posts)
	}
	if r.Authors != 0 || !r.NeedsAuthor || r.Tags != 0 || r.Images != 4 || r.OldAddresses != 4 || r.AddressExample != "/p/{slug}" {
		t.Errorf("report = %+v", r)
	}
	if n := notImported(r); n["stats"] != 1 || n["member list"] != 1 || n["comments"] != 0 {
		t.Errorf("not imported = %+v", r.NotImported)
	}
	if !strings.Contains(strings.Join(r.KeptAsIs, ","), "subtitles as excerpts") || len(r.Warnings) != 0 {
		t.Errorf("kept = %v warnings = %v", r.KeptAsIs, r.Warnings)
	}
}

func TestScanJSON(t *testing.T) {
	r := Scan(readFixtureJSON(t))
	if r.Posts != (PostCounts{Total: 5, Public: 1, Members: 1, Paid: 1, Tiers: 1, Drafts: 1}) || r.Pages != (PostCounts{Total: 1, Public: 1}) {
		t.Errorf("posts = %+v pages = %+v", r.Posts, r.Pages)
	}
	if r.Authors != 2 || r.NeedsAuthor || r.Tags != 2 || r.OldAddresses != 11 || r.AddressExample != "/{slug}" {
		t.Errorf("report = %+v", r)
	}
	if n := notImported(r); n["redirect pattern"] != 1 {
		t.Errorf("not imported = %+v", r.NotImported)
	}
	if !strings.Contains(strings.Join(r.KeptAsIs, ","), "bylines") || len(r.Warnings) != 0 {
		t.Errorf("kept = %v warnings = %v", r.KeptAsIs, r.Warnings)
	}
}

func TestScanFeeds(t *testing.T) {
	r := Scan(readFixtureFeed(t, "rss.xml"))
	if r.Posts != (PostCounts{Total: 3, Public: 2, Drafts: 1, SummaryOnly: 1}) || r.Authors != 2 || r.Tags != 3 || r.Images != 1 ||
		r.OldAddresses != 2 || r.AddressExample != "/2025/04/{slug}" {
		t.Errorf("rss = %+v", r)
	}
	r = Scan(readFixtureFeed(t, "atom.xml"))
	if r.Posts.Total != 2 || r.Posts.Public != 2 || r.Authors != 1 || r.Tags != 2 {
		t.Errorf("atom = %+v", r)
	}
}

func TestScanWarnsAboutTierFallback(t *testing.T) {
	r := Scan(&Export{Source: SourceGhost, Posts: []Post{{Title: "Founders", Kind: KindPost, Status: StatusPublished, Access: Access{Level: "tiers", Tiers: []string{"2024 Founders"}}}}})
	if r.Posts.Paid != 1 || len(r.Warnings) != 1 || !strings.HasPrefix(r.Warnings[0], "Founders: ") {
		t.Errorf("report = %+v", r)
	}
}

func TestImageHelpers(t *testing.T) {
	body := `<p><img src="https://cdn.example.test/a.png" alt="A" class="wide"><img src="/local.png"><img src="https://cdn.example.test/a.png"></p><img src="HTTP://cdn.example.test/b.png"/><a href="https://cdn.example.test/c.png">x</a>`
	got := imageURLs(body)
	if strings.Join(got, ",") != "https://cdn.example.test/a.png,HTTP://cdn.example.test/b.png" {
		t.Fatalf("imageURLs = %v", got)
	}
	out := rewriteImages(body, func(u string) (string, bool) {
		if u == "https://cdn.example.test/a.png" {
			return "/media/a.png", true
		}
		return "", false
	})
	if !strings.Contains(out, `src="/media/a.png"`) || !strings.Contains(out, `alt="A"`) || !strings.Contains(out, `class="wide"`) ||
		!strings.Contains(out, `<img src="/local.png">`) || !strings.Contains(out, `HTTP://cdn.example.test/b.png`) ||
		!strings.Contains(out, `<a href="https://cdn.example.test/c.png">x</a>`) || strings.Contains(out, "https://cdn.example.test/a.png") {
		t.Fatalf("rewriteImages = %s", out)
	}
	if rewriteImages("<p>no images</p>", func(string) (string, bool) { return "", false }) != "<p>no images</p>" {
		t.Fatal("untouched body changed")
	}
}

func TestReadDispatch(t *testing.T) {
	ctx := context.Background()
	zr, zn := buildZip(t, "testdata/zip")
	exp, err := Read(ctx, SourceSubstack, zr, zn, "field-ledger.zip")
	if err != nil || exp.Source != SourceSubstack || len(exp.Posts) != 5 {
		t.Fatalf("zip: %v %+v", err, exp)
	}
	if _, err := Read(ctx, SourceGhost, zr, zn, "field-ledger.zip"); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("mismatch: %v", err)
	}
	if exp, err := Read(ctx, "", zr, zn, "field-ledger.zip"); err != nil || exp.Source != SourceSubstack {
		t.Errorf("any source: %v", err)
	}

	data, _ := os.ReadFile("testdata/json/export.json")
	red, _ := os.ReadFile("testdata/json/redirects.json")
	jr, jn := memZip(t, zipEntry{name: "content.json", body: string(data)}, zipEntry{name: "redirects.json", body: string(red)}, zipEntry{name: "redirects.yaml", body: "301:\n"})
	exp, err = Read(ctx, SourceGhost, jr, jn, "site.zip")
	if err != nil || len(exp.Redirects) != 2 || notImported(Scan(exp))["redirects (YAML)"] != 1 {
		t.Fatalf("json zip: %v %+v", err, exp)
	}
	exp, err = Read(ctx, SourceGhost, strings.NewReader(string(data)), int64(len(data)), "export.json")
	if err != nil || len(exp.Posts) != 6 || len(exp.Redirects) != 0 {
		t.Fatalf("json: %v", err)
	}

	feed, _ := os.ReadFile("testdata/feed/atom.xml")
	if exp, err := Read(ctx, SourceFeed, strings.NewReader(string(feed)), int64(len(feed)), "atom.xml"); err != nil || len(exp.Posts) != 2 {
		t.Fatalf("feed: %v", err)
	}

	members, _ := os.ReadFile("testdata/members/subscribers.csv")
	if _, err := Read(ctx, SourceSubstack, strings.NewReader(string(members)), int64(len(members)), "subscribers.csv"); !errors.Is(err, ErrMemberFile) {
		t.Errorf("members: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Read(cctx, "", zr, zn, "x.zip"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

func TestScanFeedAudio(t *testing.T) {
	r := Scan(readFixtureFeed(t, "audio.xml"))
	if r.Audio != 2 || r.AudioBytes != 1234567 {
		t.Errorf("audio = %d, bytes = %d", r.Audio, r.AudioBytes)
	}
	if want := []string{FieldAudioURL, FieldAudioLength, FieldAudioType, FieldGUID, FieldDuration, FieldSeason, FieldEpisode, FieldEpisodeType, FieldExplicit}; !slices.Equal(r.FeedFields, want) {
		t.Errorf("feed fields = %v", r.FeedFields)
	}
	r = Scan(readFixtureFeed(t, "rss.xml"))
	if !slices.Equal(r.FeedFields, []string{FieldGUID}) {
		t.Errorf("plain feed fields = %v", r.FeedFields)
	}
	b, err := jsonx.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if r.Audio != 0 || strings.Contains(string(b), "audio") {
		t.Errorf("a feed without audio reports it: %s", b)
	}
}
