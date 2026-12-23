//go:build integration

package platformimport

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
)

const itemSchemaSlug = "feed-items-test"

// audioStandIn serves one audio file at /a/one.mp3 and a 404 at every other
// path, counts the requests per path, and returns a client that reaches it
// whatever the host.
func audioStandIn(t *testing.T) (*http.Client, func(path string) int) {
	t.Helper()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path != "/a/one.mp3" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 2048)...))
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}
	return client, func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[path]
	}
}

// itemSchema creates the content type the feed items go into and removes it
// (with its entities) when the test ends.
func itemSchema(t *testing.T, e *testEnv) *entity.EntitySchema {
	t.Helper()
	ctx := context.Background()
	drop := func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id IN (SELECT id FROM hatamoto_entity_schemas WHERE slug = $1)`, itemSchemaSlug)
		if s, err := e.d.Entities.GetSchemaBySlug(ctx, itemSchemaSlug); err == nil {
			_ = e.d.Entities.DeleteSchema(ctx, s.ID)
		}
	}
	drop()
	sc, err := e.d.Entities.CreateSchema(ctx, &entity.CreateSchemaInput{
		Name: "Feed items test", Slug: itemSchemaSlug,
		Schema: []byte(`{"type":"object","properties":{
			"content":{"type":"string"},"audio_url":{"type":"string"},"audio_bytes":{"type":"integer"},
			"guid":{"type":"string"},"duration":{"type":"integer"},"season":{"type":"integer"},
			"episode":{"type":"integer"},"episode_type":{"type":"string"},"explicit":{"type":"boolean"}}}`),
	})
	if err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(drop)
	return sc
}

var fullFieldMap = map[string]string{
	FieldAudioURL: "audio_url", FieldAudioLength: "audio_bytes", FieldGUID: "guid", FieldDuration: "duration",
	FieldSeason: "season", FieldEpisode: "episode", FieldEpisodeType: "episode_type", FieldExplicit: "explicit",
}

const (
	oneURL = "https://cdn.example.test/a/one.mp3"
	twoURL = "https://cdn.example.test/a/two.mp3"
)

func feedOptions(client *http.Client, copyAudio bool) Options {
	return Options{AuthorName: "Test Author", SchemaSlug: itemSchemaSlug, FieldMap: fullFieldMap, CopyAudio: copyAudio, Client: client}
}

func TestImportRun_FeedFieldsKeep(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	client, hits := audioStandIn(t)

	res := e.run(t, readFixtureFeed(t, "audio.xml"), feedOptions(client, false))
	noErrors(t, res)
	row := e.row(t, keyOf(SourceFeed, KindPost, "item-0001"))
	if row.Schema != itemSchemaSlug || res.Schema != itemSchemaSlug {
		t.Fatalf("schema = %q (result %q)", row.Schema, res.Schema)
	}
	if row.Attrs["guid"] != "item-0001" || row.Attrs["season"] != float64(2) || row.Attrs["episode"] != float64(7) ||
		row.Attrs["duration"] != float64(3723) || row.Attrs["explicit"] != false || row.Attrs["audio_bytes"] != float64(1234567) ||
		row.Attrs["audio_url"] != oneURL || row.Attrs["episode_type"] != "full" {
		t.Errorf("attributes = %v", row.Attrs)
	}
	if res.AudioCopied != 0 || len(res.AudioLinked) != 0 || hits("/a/one.mp3") != 0 || hits("/a/two.mp3") != 0 {
		t.Errorf("audio fetched while kept: copied %d linked %v", res.AudioCopied, res.AudioLinked)
	}
	// the item without a feed GUID has none to keep
	if second := e.row(t, keyOf(SourceFeed, KindPost, "https://audio.example.test/third-item")); second.Attrs["guid"] != nil {
		t.Errorf("link fallback stored as guid: %v", second.Attrs)
	}
}

func TestImportRun_FeedFieldsCopy(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	client, hits := audioStandIn(t)
	exp := readFixtureFeed(t, "audio.xml")

	res := e.run(t, exp, feedOptions(client, true))
	noErrors(t, res)
	row := e.row(t, keyOf(SourceFeed, KindPost, "item-0001"))
	if u, _ := row.Attrs["audio_url"].(string); !strings.HasPrefix(u, "/media/") || res.AudioCopied != 1 {
		t.Errorf("audio_url = %v, copied %d", row.Attrs["audio_url"], res.AudioCopied)
	}
	// a 404 stays linked at its address, with the reason
	if len(res.AudioLinked) != 1 || res.AudioLinked[0].URL != twoURL || hits("/a/two.mp3") != 1 {
		t.Errorf("linked = %+v", res.AudioLinked)
	}
	if got := e.row(t, keyOf(SourceFeed, KindPost, "item-0002")).Attrs["audio_url"]; got != twoURL {
		t.Errorf("failed audio lost its address: %v", got)
	}

	res = e.run(t, exp, feedOptions(client, true))
	noErrors(t, res)
	if res.AudioCopied != 1 || hits("/a/one.mp3") != 1 {
		t.Errorf("second run: copied %d, requests for the file %d", res.AudioCopied, hits("/a/one.mp3"))
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE 'feed:%' AND kind = 'media' AND target_id IN (SELECT id FROM hatamoto_media)`); n != 1 {
		t.Errorf("media rows = %d, want 1", n)
	}
}

func TestImportRun_FeedAudioOverLimitStaysLinked(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	client, hits := audioStandIn(t)
	exp := readFixtureFeed(t, "audio.xml")
	over := e.d.Media.Limits(context.Background()).LimitBytesFor("audio/mpeg") + 1
	exp.Posts[1].Fields[FieldAudioLength] = strconv.FormatInt(over, 10)

	res := e.run(t, exp, feedOptions(client, true))
	noErrors(t, res)
	if len(res.AudioLinked) != 1 || res.AudioLinked[0].URL != twoURL || !strings.Contains(res.AudioLinked[0].Err, "limit") {
		t.Errorf("linked = %+v", res.AudioLinked)
	}
	if hits("/a/two.mp3") != 0 {
		t.Error("a file declared over the limit was fetched")
	}
	if got := e.row(t, keyOf(SourceFeed, KindPost, "item-0002")).Attrs["audio_url"]; got != twoURL {
		t.Errorf("audio_url = %v, want the original address", got)
	}
}

func TestImportRun_FeedUnmappedFieldsAreListed(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	o := feedOptions(nil, false)
	o.FieldMap = map[string]string{FieldGUID: "guid"}

	res := e.run(t, readFixtureFeed(t, "audio.xml"), o)
	noErrors(t, res)
	joined := strings.Join(res.Unmapped, ",")
	for _, want := range []string{"Season", "Duration", "Audio address"} {
		if !strings.Contains(joined, want) {
			t.Errorf("unmapped = %v, want %s", res.Unmapped, want)
		}
	}
	if strings.Contains(joined, "GUID") {
		t.Errorf("a mapped field is listed as unmapped: %v", res.Unmapped)
	}
	var warned bool
	for _, w := range res.Warnings {
		warned = warned || strings.Contains(w, "Not imported") && strings.Contains(w, "Season")
	}
	if !warned {
		t.Errorf("no warning for the unmapped fields: %v", res.Warnings)
	}
}

func TestImportRun_FeedTypeChangeIsRefused(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	exp := readFixtureFeed(t, "audio.xml")

	res := e.run(t, exp, Options{AuthorName: "Test Author"})
	noErrors(t, res)
	if row := e.row(t, keyOf(SourceFeed, KindPost, "item-0001")); row.Schema != "post" {
		t.Fatalf("first run schema = %s", row.Schema)
	}
	res = e.run(t, exp, feedOptions(nil, false))
	if res.Failed != 3 || len(res.Errors) != 3 || !strings.Contains(res.Errors[0].Err, "already imported as another content type") {
		t.Fatalf("failed %d errors %+v", res.Failed, res.Errors)
	}
	if row := e.row(t, keyOf(SourceFeed, KindPost, "item-0001")); row.Schema != "post" {
		t.Errorf("schema changed to %s", row.Schema)
	}
}

func TestImportRun_FeedRerunWithoutTypeKeepsStoredType(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	itemSchema(t, e)
	exp := readFixtureFeed(t, "audio.xml")

	res := e.run(t, exp, feedOptions(nil, false))
	noErrors(t, res)
	// the shell import carries no type of its own
	res = e.run(t, exp, Options{AuthorName: "Test Author"})
	if res.Failed != 3 || !strings.Contains(res.Errors[0].Err, "already imported as another content type") {
		t.Fatalf("failed %d errors %+v", res.Failed, res.Errors)
	}
	row := e.row(t, keyOf(SourceFeed, KindPost, "item-0001"))
	if row.Schema != itemSchemaSlug || row.Attrs["guid"] != "item-0001" {
		t.Errorf("entry re-typed to %s with %v", row.Schema, row.Attrs)
	}
}

func TestImportRun_FeedBodyWithoutAttributeIsReported(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	ctx := context.Background()
	const slug = "feed-notes-less-test"
	drop := func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id IN (SELECT id FROM hatamoto_entity_schemas WHERE slug = $1)`, slug)
		if s, err := e.d.Entities.GetSchemaBySlug(ctx, slug); err == nil {
			_ = e.d.Entities.DeleteSchema(ctx, s.ID)
		}
	}
	drop()
	if _, err := e.d.Entities.CreateSchema(ctx, &entity.CreateSchemaInput{
		Name: "Feed notes-less test", Slug: slug,
		Schema: []byte(`{"type":"object","properties":{"audio_url":{"type":"string"}}}`),
	}); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(drop)

	res := e.run(t, readFixtureFeed(t, "audio.xml"), Options{AuthorName: "Test Author", SchemaSlug: slug, FieldMap: map[string]string{FieldAudioURL: "audio_url"}})
	noErrors(t, res)
	if !slices.Contains(res.Unmapped, "Body") {
		t.Errorf("unmapped = %v, want Body", res.Unmapped)
	}
	var warned bool
	for _, w := range res.Warnings {
		warned = warned || strings.Contains(w, "Body") && strings.Contains(w, "not imported")
	}
	if !warned {
		t.Errorf("no warning for the dropped body: %v", res.Warnings)
	}
}
