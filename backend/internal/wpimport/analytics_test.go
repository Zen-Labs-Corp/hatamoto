package wpimport

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestScanAnalytics(t *testing.T) {
	t.Parallel()
	gtm := AnalyticsTag{"gtm", "GTM-ABC123"}
	ga4 := AnalyticsTag{"ga4", "G-ABC123XYZ9"}
	var many strings.Builder
	for i := range 12 {
		fmt.Fprintf(&many, `<script src="https://www.googletagmanager.com/gtag/js?id=G-ABCD%04d"></script>`, i)
	}
	tests := []struct {
		name, html string
		want       []AnalyticsTag
	}{
		{"gtm head and noscript", `<script>(function(w,d,s,l,i){})(window,document,'script','dataLayer','GTM-ABC123');</script>
<noscript><iframe src="https://www.googletagmanager.com/ns.html?id=GTM-ABC123"></iframe></noscript>`, []AnalyticsTag{gtm}},
		{"gtm loader", `<script src="https://www.googletagmanager.com/gtm.js?id=GTM-ABC123&amp;l=dataLayer"></script>`, []AnalyticsTag{gtm}},
		{"gtag loader and config", `<script async src="https://www.googletagmanager.com/gtag/js?id=G-ABC123XYZ9"></script>
<script>gtag('config', 'G-ABC123XYZ9');</script>`, []AnalyticsTag{ga4}},
		{"GT tag", `<script src="https://www.googletagmanager.com/gtag/js?id=GT-ABC123"></script>`, []AnalyticsTag{{"ga4", "GT-ABC123"}}},
		{"lowercase normalised", `<script src="https://www.googletagmanager.com/gtm.js?id=gtm-abc123"></script>`, []AnalyticsTag{gtm}},
		{"both kinds in page order", `<script src="https://www.googletagmanager.com/gtag/js?id=G-ABC123XYZ9"></script>
<script src="https://www.googletagmanager.com/gtm.js?id=GTM-ABC123"></script>`, []AnalyticsTag{ga4, gtm}},
		{"body copy not matched", `<p>Our G-SHOCK range, ask about GTM-ABC123 and G-ABC123XYZ9 today.</p>`, nil},
		{"ads id not matched", `<script src="https://www.googletagmanager.com/gtag/js?id=AW-123456789"></script><script>gtag('config','AW-123456789')</script>`, nil},
		{"raw code block", `<pre><code>https://www.googletagmanager.com/gtag/js?id=G-ABC123XYZ9 gtag('config', 'G-ABC123XYZ9') 'dataLayer','GTM-ABC123'</code></pre>`, nil},
		{"escaped code block", `<pre class="wp-block-code"><code>&lt;script async src="https://www.googletagmanager.com/gtag/js?id=G-ABC123XYZ9"&gt;&lt;/script&gt;&lt;script&gt;gtag('config', 'G-ABC123XYZ9');&lt;/script&gt;</code></pre>`, nil},
		{"escaped gtm code block", `<pre><code>&lt;script src=&quot;https://www.googletagmanager.com/gtm.js?id=GTM-ABC123&quot;&gt;&lt;/script&gt;</code></pre>`, nil},
		{"placeholders in real scripts", `<script async src="https://www.googletagmanager.com/gtag/js?id=G-XXXXXXXXXX"></script><script>gtag('config', 'G-XXXXXXXXXX');</script><script src="https://www.googletagmanager.com/gtm.js?id=GTM-XXXXXX"></script>`, nil},
		{"no tags", `<html><body>hello</body></html>`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := scanAnalytics([]byte(tt.html)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("scanAnalytics = %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("cap", func(t *testing.T) {
		t.Parallel()
		if got := scanAnalytics([]byte(many.String())); len(got) != maxAnalyticsTags {
			t.Errorf("got %d tags, want %d", len(got), maxAnalyticsTags)
		}
	})
}

func TestAnalyticsLabel(t *testing.T) {
	t.Parallel()
	if got := AnalyticsLabel("gtm"); got != "Google Tag Manager" {
		t.Errorf("gtm label = %q", got)
	}
	if got := AnalyticsLabel("nope"); got != "nope" {
		t.Errorf("unknown label = %q", got)
	}
}
