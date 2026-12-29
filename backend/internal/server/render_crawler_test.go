package server

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"

	"hatamoto.dev/core/internal/statichost"
)

func testCrawler(on bool) *crawlerServe {
	return &crawlerServe{
		on:    func(context.Context) bool { return on },
		match: agents.Default().Match,
	}
}

func TestCrawlerServeClassify(t *testing.T) {
	const firefox = "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0"
	on := []struct {
		method, ua string
		want       crawlerReq
	}{
		{"GET", "GPTBot/1.1", crawlerReq{on: true, ai: true}},
		{"GET", "PerplexityBot/1.0", crawlerReq{on: true, ai: true}},
		{"HEAD", "ChatGPT-User/1.0", crawlerReq{on: true, ai: true}},
		{"GET", firefox, crawlerReq{on: true}},
		{"GET", "Googlebot/2.1", crawlerReq{on: true}},
		{"GET", "facebookexternalhit/1.1", crawlerReq{on: true}},
		{"GET", "", crawlerReq{on: true}},
		{"POST", "GPTBot/1.1", crawlerReq{on: true}},
	}
	for _, tc := range on {
		t.Run("on/"+tc.method+"/"+tc.ua, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/p", nil)
			r.Header.Set("User-Agent", tc.ua)
			if got := testCrawler(true).classify(r, nil); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			if got := testCrawler(false).classify(r, nil); got != (crawlerReq{}) {
				t.Fatalf("setting off: got %+v, want zero", got)
			}
		})
	}

	r := httptest.NewRequest("GET", "/p", nil)
	r.Header.Set("User-Agent", "GPTBot/1.1")
	var nilC *crawlerServe
	if got := nilC.classify(r, nil); got != (crawlerReq{}) {
		t.Fatalf("nil receiver: got %+v", got)
	}

	t.Run("setting off reads no UA", func(t *testing.T) {
		c := &crawlerServe{
			on:    func(context.Context) bool { return false },
			match: func(string) *agents.Agent { t.Fatal("UA matched while off"); return nil },
		}
		c.classify(r, nil)
	})

	t.Run("static hosting", func(t *testing.T) {
		h := &statichost.Holder{}
		h.Store(statichost.StaticHosting{Static: true, SameHost: true, Site: "https://example.test"})
		if got := testCrawler(true).classify(r, h); got != (crawlerReq{}) {
			t.Fatalf("islands hosting: got %+v", got)
		}
	})
	t.Run("export", func(t *testing.T) {
		re := r.WithContext(statichost.WithExport(r.Context()))
		if got := testCrawler(true).classify(re, nil); got != (crawlerReq{}) {
			t.Fatalf("export: got %+v", got)
		}
	})
}

func TestSwitchedPost(t *testing.T) {
	on := jsontext.Value(`{"seo":{"crawler_version":true}}`)
	cases := []struct {
		name string
		e    *entity.Entity
		want bool
	}{
		{"post on", &entity.Entity{Schema: &entity.EntitySchema{Slug: "post"}, Attributes: on}, true},
		{"page on", &entity.Entity{Schema: &entity.EntitySchema{Slug: "page"}, Attributes: on}, false},
		{"nil schema", &entity.Entity{Attributes: on}, false},
		{"off", &entity.Entity{Schema: &entity.EntitySchema{Slug: "post"}, Attributes: jsontext.Value(`{"seo":{"crawler_version":false}}`)}, false},
		{"absent", &entity.Entity{Schema: &entity.EntitySchema{Slug: "post"}, Attributes: jsontext.Value(`{}`)}, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		if got := switchedPost(tc.e); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCrawlerServeSwitchedPaths(t *testing.T) {
	var nilC *crawlerServe
	nilC.remember("/a", true)
	if nilC.isSwitched("/a") {
		t.Fatal("nil receiver reports a switched path")
	}
	c := &crawlerServe{}
	if c.isSwitched("/a") {
		t.Fatal("empty set reports a path")
	}
	c.remember("/a", true)
	if !c.isSwitched("/a") {
		t.Fatal("remembered path missing")
	}
	c.remember("/a", false)
	if c.isSwitched("/a") {
		t.Fatal("forgotten path still switched")
	}
	for i := range maxSwitchedPaths {
		c.remember(fmt.Sprintf("/p%d", i), true)
	}
	if !c.isSwitched("/p0") {
		t.Fatal("set reset before the cap")
	}
	c.remember("/over", true)
	if !c.isSwitched("/p0") || c.isSwitched("/over") {
		t.Fatal("set not kept as is at the cap")
	}
}

func TestWriteCrawlerSheet(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		w := httptest.NewRecorder()
		w.Header().Add("Vary", "Accept-Encoding")
		writeCrawlerSheet(w, httptest.NewRequest(method, "/p", nil), "# T\n")
		res := w.Result()
		want := map[string]string{
			"Content-Type":           "text/markdown; charset=utf-8",
			"Cache-Control":          cacheGated,
			"X-Content-Type-Options": "nosniff",
			"Content-Length":         "4",
		}
		for k, v := range want {
			if got := res.Header.Get(k); got != v {
				t.Errorf("%s %s = %q, want %q", method, k, got, v)
			}
		}
		if got := res.Header.Values("Vary"); len(got) != 2 || got[0] != "Accept-Encoding" || got[1] != "User-Agent" {
			t.Errorf("%s Vary = %q", method, got)
		}
		wantBody := "# T\n"
		if method == http.MethodHead {
			wantBody = ""
		}
		if w.Body.String() != wantBody || res.StatusCode != 200 {
			t.Errorf("%s status %d body %q", method, res.StatusCode, w.Body.String())
		}
	}
}

func TestCrawlerRememberStopsAddingAtTheCap(t *testing.T) {
	c := &crawlerServe{}
	for i := range maxSwitchedPaths {
		c.remember("/p"+strconv.Itoa(i), true)
	}
	c.remember("/new", true)
	if c.isSwitched("/new") {
		t.Error("a path was added past the cap")
	}
	if !c.isSwitched("/p0") || len(c.switched) != maxSwitchedPaths {
		t.Errorf("the tracked paths were dropped (%d left)", len(c.switched))
	}
	c.remember("/p0", true) // a tracked path stays tracked
	c.remember("/p1", false)
	c.remember("/new", true)
	if !c.isSwitched("/new") || c.isSwitched("/p1") {
		t.Error("a freed slot was not reused")
	}
}
