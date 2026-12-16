package searchreplace

import (
	"reflect"
	"testing"
)

func all(int) bool { return true }

func TestTransformModes(t *testing.T) {
	cases := []struct {
		name string
		s    string
		o    Options
		want string
		n    int
	}{
		{"plain matches inside words", "cat concat Cat", Options{Find: "cat", Replace: "dog"}, "dog condog dog", 3},
		{"whole word", "cat concat cat_x cat.", Options{Find: "cat", Replace: "dog", WholeWord: true}, "dog concat cat_x dog.", 2},
		{"whole word before combining mark", "cafe cafe\u0301", Options{Find: "cafe", Replace: "shop", WholeWord: true}, "shop cafe\u0301", 1},
		{"whole word after combining mark", "clair e\u0301clair", Options{Find: "clair", Replace: "light", WholeWord: true}, "light e\u0301clair", 1},
		{"whole word with spacing mark", "क कि", Options{Find: "क", Replace: "x", WholeWord: true}, "x कि", 1},
		{"whole word ending in combining mark", "cafe\u0301 cafe\u0301ine", Options{Find: "cafe\u0301", Replace: "shop", WholeWord: true}, "shop cafe\u0301ine", 1},
		{"match case", "cat Cat", Options{Find: "cat", Replace: "x", MatchCase: true}, "x Cat", 1},
		{"unicode fold", "Ärger äRGER", Options{Find: "ärger", Replace: "x"}, "x x", 2},
		{"empty find", "abc", Options{Find: ""}, "abc", 0},
		{"url", "see old.example/shop now", Options{Find: "old.example/shop", Replace: "new.example/store"}, "see new.example/store now", 1},
	}
	for _, c := range cases {
		got, hits, n := transform(c.s, c.o, false, all)
		if got != c.want || n != c.n || len(hits) != c.n {
			t.Errorf("%s: got %q n=%d hits=%d, want %q n=%d", c.name, got, n, len(hits), c.want, c.n)
		}
	}
}

func TestTransformCollectOnly(t *testing.T) {
	out, hits, n := transform("one two one", Options{Find: "one", Replace: "x"}, false, nil)
	if out != "one two one" || n != 0 || len(hits) != 2 || hits[1].Index != 1 {
		t.Fatalf("out=%q n=%d hits=%v", out, n, hits)
	}
	if hits[0].Context != "one two one" {
		t.Fatalf("context %q", hits[0].Context)
	}
}

func TestTransformPickSecond(t *testing.T) {
	got, _, n := transform("a a a", Options{Find: "a", Replace: "b"}, false, func(i int) bool { return i == 1 })
	if got != "a b a" || n != 1 {
		t.Fatalf("got %q n=%d", got, n)
	}
	got, _, n = transform(`<p>a</p><p>a <b>a</b></p>`, Options{Find: "a", Replace: "b"}, true, func(i int) bool { return i == 1 })
	if got != `<p>a</p><p>b <b>a</b></p>` || n != 1 {
		t.Fatalf("html: got %q n=%d", got, n)
	}
}

func TestTransformMarkup(t *testing.T) {
	o := Options{Find: "shop", Replace: "store"}
	cases := []struct{ name, in, want string }{
		{"text only, tags and classes kept", `<p class="shop">my shop</p>`, `<p class="shop">my store</p>`},
		{"entity in text", `<p>tea &amp; shop</p>`, `<p>tea &amp; store</p>`},
		{"href", `<a title="shop" href="https://x.example/shop">go</a>`, `<a title="shop" href="https://x.example/store">go</a>`},
		{"src", `<img src="/shop.png" alt="shop">`, `<img src="/store.png" alt="shop">`},
		{"nested", `<div><ul><li><em>shop</em></li></ul></div>`, `<div><ul><li><em>store</em></li></ul></div>`},
		{"script and style untouched", `<style>.shop{}</style><script>var shop=1</script><p>shop</p>`, `<style>.shop{}</style><script>var shop=1</script><p>store</p>`},
		{"unmodified markup is byte identical", `<P CLASS=x>none<br/></P>`, `<P CLASS=x>none<br/></P>`},
	}
	for _, c := range cases {
		got, _, _ := transform(c.in, o, true, all)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestTransformMarkupHits(t *testing.T) {
	_, hits, _ := transform(`<p>a shop here</p><a href="/shop">x</a>`, Options{Find: "shop"}, true, nil)
	want := []Hit{{0, "a shop here"}, {1, "/shop"}}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("hits %v want %v", hits, want)
	}
}

func TestTransformPlainTextIsNeverParsed(t *testing.T) {
	cases := []struct {
		name, in string
		o        Options
		want     string
	}{
		{"entities stay", `Kids <12 eat free at Joe's old.example`, Options{Find: "old.example", Replace: "new.example"}, `Kids <12 eat free at Joe's new.example`},
		{"trailing lt", `Compare old.example plans if a<b`, Options{Find: "old.example", Replace: "new.example"}, `Compare new.example plans if a<b`},
		{"ampersand and quotes", `Tea & "cakes" <3 old`, Options{Find: "old", Replace: "new"}, `Tea & "cakes" <3 new`},
	}
	for _, c := range cases {
		got, _, n := transform(c.in, c.o, false, all)
		if got != c.want || n != 1 {
			t.Errorf("%s: got %q n=%d, want %q", c.name, got, n, c.want)
		}
	}
}

func TestTransformMarkupKeepsUnfinishedTail(t *testing.T) {
	got, _, n := transform(`<p>old</p> if a<b`, Options{Find: "old", Replace: "new"}, true, all)
	if got != `<p>new</p> if a<b` || n != 1 {
		t.Fatalf("got %q n=%d", got, n)
	}
}

func TestTransformMarkupLeavesRawTextElements(t *testing.T) {
	in := `<p>old</p><noscript><img src="https://old.example/px"></noscript>`
	got, hits, n := transform(in, Options{Find: "old", Replace: "new"}, true, all)
	if got != `<p>new</p><noscript><img src="https://old.example/px"></noscript>` || n != 1 || len(hits) != 1 {
		t.Fatalf("got %q n=%d", got, n)
	}
}
