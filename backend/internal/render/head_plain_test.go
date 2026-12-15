package render

import "testing"

func TestPlainHeadRefs(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"title and meta": {
			`<html><head><title>I&#39;m &#34;in&#34; C&#43;&#43; &amp; Go</title><meta property="og:title" content="I&#39;m &#34;x&#34; &#43;1"></head><body><p>I&#39;m</p></body></html>`,
			`<html><head><title>I'm "in" C++ &amp; Go</title><meta property="og:title" content="I'm &quot;x&quot; +1"></head><body><p>I&#39;m</p></body></html>`,
		},
		"single-quoted value kept": {
			`<head><meta content='I&#39;m' name="a&#39;b"></head>`,
			`<head><meta content='I&#39;m' name="a'b"></head>`,
		},
		"script untouched": {
			`<head><script>var s="&#39;"</script><title>a&#39;</title></head>`,
			`<head><script>var s="&#39;"</script><title>a'</title></head>`,
		},
		"no head end":   {`<title>I&#39;m</title>`, `<title>I&#39;m</title>`},
		"nothing to do": {`<head><title>x</title></head>`, `<head><title>x</title></head>`},
	}
	for name, c := range cases {
		if got := string(plainHeadRefs([]byte(c.in))); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}
