package wpimport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The markup is what the two plugins print (instagram-feed
// class-sb-instagram-settings.php, custom-facebook-feed error-message.php).
const (
	instagramNotice = `<div id="sbi_mod_error" style="display: block;">
<span>This error message is only visible to WordPress admins</span><br/>
<p><strong>Error: No feed found.</strong></p>
<p>Please go to the Instagram Feed settings page to create a feed.</p>
</div>`
	facebookNotice = `<div class="cff-error-msg"><div><i class="fa fa-lock"></i><b>This message is only visible to admins.</b><br/>
Problem displaying Facebook posts.<br/><a href="javascript:void(0);" id="cff-show-error">Click to show error</a></div>
<div id="cff-error-reason"><b>Error:</b> No posts available for this Facebook ID</div><style>#cff .cff-error-msg{ display: block !important; }</style></div>`
)

func TestAdminOnlyNoticesAreNotPublished(t *testing.T) {
	mux := http.NewServeMux()
	page := func(id, slug, rendered string) string {
		body := strings.NewReplacer(`"`, `\"`, "\n", `\n`).Replace(rendered)
		return `{"id":` + id + `,"slug":"` + slug + `","status":"publish","link":"https://old.test/` + slug + `/","date_gmt":"2026-01-01T00:00:00","title":{"rendered":"` + slug + `"},"content":{"rendered":"` + body + `","raw":""}}`
	}
	mux.HandleFunc("/wp-json/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wp-json/":
			_, _ = w.Write([]byte(`{"name":"Old","namespaces":["wp/v2"]}`))
		case "/wp-json/wp/v2/types":
			_, _ = w.Write([]byte(`{"page":{"slug":"page","rest_base":"pages","rest_namespace":"wp/v2"}}`))
		case "/wp-json/wp/v2/pages":
			w.Header().Set("X-WP-TotalPages", "1")
			_, _ = w.Write([]byte(`[` + page("1", "gallery", "<p>Our work.</p>"+instagramNotice+"<p>Call us.</p>") + `,` +
				page("2", "news", "<p>News.</p>"+facebookNotice) + `,` +
				page("3", "about", "<p>About sbi_mod_error.</p>") + `]`))
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	d := loadPlain(t, srv)
	if len(d.Items) != 3 {
		t.Fatalf("%d items", len(d.Items))
	}
	for _, it := range d.Items {
		if strings.Contains(it.Content, "only visible to") || strings.Contains(it.Content, "Facebook ID") {
			t.Errorf("%s still holds the message for administrators: %s", it.Slug, it.Content)
		}
	}
	if c := d.Items[0].Content; !strings.Contains(c, "Our work.") || !strings.Contains(c, "Call us.") {
		t.Errorf("text around the message is lost: %s", c)
	}
	if c := d.Items[2].Content; c != "<p>About sbi_mod_error.</p>" {
		t.Errorf("page that only mentions the name changed: %s", c)
	}

	got := map[string]string{}
	for _, l := range Scan(d, "").LowFidelity {
		got[l.Title] = l.Reason
	}
	if !strings.Contains(got["gallery"], "Instagram Feed (Smash Balloon)") || !strings.Contains(got["news"], "Custom Facebook Feed (Smash Balloon)") || got["about"] != "" {
		t.Errorf("scan reasons %q", got)
	}
}
