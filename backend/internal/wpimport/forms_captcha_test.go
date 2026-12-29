package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// cf7CaptchaSite serves a WordPress with two Contact Form 7 forms over REST
// and the given home page, and returns what a scan with the application
// password reads from it.
func cf7CaptchaSite(t *testing.T, home string) *Dump {
	t.Helper()
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			fmt.Fprint(w, home)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch strings.TrimPrefix(r.URL.Path, "/wp-json") {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Site","url":%q,"home":%q,"namespaces":["wp/v2","contact-form-7/v1"]}`, base, base)
		case "/wp/v2/settings", "/wp/v2/types":
			fmt.Fprint(w, `{}`)
		case "/contact-form-7/v1/contact-forms":
			fmt.Fprint(w, `[{"id":7,"slug":"contact","title":"Contact"},{"id":9,"slug":"ask","title":"Ask"}]`)
		case "/contact-form-7/v1/contact-forms/7":
			fmt.Fprint(w, `{"id":7,"slug":"contact","title":"Contact","properties":{"form":"[text* your-name] [email* your-email] [submit \"Send\"]"}}`)
		case "/contact-form-7/v1/contact-forms/9":
			fmt.Fprint(w, `{"id":9,"slug":"ask","title":"Ask","properties":{"form":"[textarea your-question] [submit \"Ask\"]"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	base = srv.URL
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep,
		User: "admin", AppPassword: "abcd efgh"}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return d
}

// What Contact Form 7 6.x prints on every page with its reCAPTCHA (v3) or
// Turnstile integration on.
const (
	cf7RecaptchaHome = `<html><head></head><body><p>Welcome</p>
<script id="google-recaptcha-js" src="https://www.google.com/recaptcha/api.js?render=6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI&#038;ver=3.0"></script>
<script id="wpcf7-recaptcha-js-before">
var wpcf7_recaptcha = {
    "sitekey": "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI",
    "actions": {"homepage": "homepage", "contactform": "contactform"}
};
</script>
<script id="wpcf7-recaptcha-js" src="/wp-content/plugins/contact-form-7/modules/recaptcha/index.js?ver=6.2.6"></script>
</body></html>`
	cf7TurnstileHome = `<html><head><script src="https://challenges.cloudflare.com/turnstile/v0/api.js" id="cloudflare-turnstile-js" async data-wp-strategy="async"></script>
<script id="cloudflare-turnstile-js-after">
document.addEventListener( 'wpcf7submit', e => turnstile.reset() );
</script></head><body></body></html>`
)

// Contact Form 7's reCAPTCHA or Turnstile guards every form of the site. The
// scan finds it on the home page, switches each form's spam check on and says
// so on the form's line and on the plugin's scan line.
func TestCF7SiteCaptchaSwitchesSpamCheckOn(t *testing.T) {
	for name, home := range map[string]string{"recaptcha": cf7RecaptchaHome, "turnstile": cf7TurnstileHome} {
		t.Run(name, func(t *testing.T) {
			d := cf7CaptchaSite(t, home)
			if len(d.Forms) != 2 {
				t.Fatalf("forms = %d, want 2 (warnings %v)", len(d.Forms), d.Warnings)
			}
			for _, sf := range d.Forms {
				if !sf.Mapped.Settings.EnableCaptcha {
					t.Errorf("%s: spam check off", sf.Title)
				}
				if !hasString(sf.Mapped.Notes, captchaNote) {
					t.Errorf("%s: notes %q lack the captcha note", sf.Title, sf.Mapped.Notes)
				}
			}
			rep := Scan(d, "rest")
			if len(rep.FormSources) != 1 || rep.FormSources[0].Captcha != 2 {
				t.Errorf("form sources = %+v, want Contact Form 7 with 2 captcha forms", rep.FormSources)
			}
		})
	}
}

// A site without the integration keeps its forms as they were: no spam check
// switched on and no note.
func TestCF7NoSiteCaptcha(t *testing.T) {
	d := cf7CaptchaSite(t, `<html><body><script id="contact-form-7-js" src="/wp-content/plugins/contact-form-7/includes/js/index.js"></script></body></html>`)
	if len(d.Forms) != 2 {
		t.Fatalf("forms = %d, want 2", len(d.Forms))
	}
	for _, sf := range d.Forms {
		if sf.Mapped.Settings.EnableCaptcha || len(sf.Mapped.Notes) > 0 {
			t.Errorf("%s: captcha %v notes %q", sf.Title, sf.Mapped.Settings.EnableCaptcha, sf.Mapped.Notes)
		}
	}
	if rep := Scan(d, "rest"); len(rep.FormSources) != 1 || rep.FormSources[0].Captcha != 0 {
		t.Errorf("form sources = %+v", rep.FormSources)
	}
}

// A captcha tag in a form's template (Turnstile, the old reCAPTCHA tag, Really
// Simple CAPTCHA) switches the spam check on instead of being listed as a
// dropped field. Quiz stays dropped.
func TestCF7CaptchaTags(t *testing.T) {
	for _, tpl := range []string{
		"[text* your-name] [turnstile] [submit]",
		"[text* your-name] [recaptcha] [submit]",
		"[text* your-name] [captchac captcha-1] [captchar captcha-1] [submit]",
	} {
		m := MapCF7(tpl)
		if !m.Settings.EnableCaptcha || !hasString(m.Notes, captchaNote) || len(m.Dropped) > 0 || len(m.Fields) != 1 {
			t.Errorf("%q: captcha %v notes %q dropped %q fields %d", tpl, m.Settings.EnableCaptcha, m.Notes, m.Dropped, len(m.Fields))
		}
	}
	m := MapCF7("[text* your-name] [quiz q \"1+1?|2\"]")
	if m.Settings.EnableCaptcha || len(m.Dropped) != 1 {
		t.Errorf("quiz: captcha %v dropped %q", m.Settings.EnableCaptcha, m.Dropped)
	}
}

// Every form plugin that had a captcha gets its spam check switched on, with
// the same note.
func TestFormCaptchaOtherPlugins(t *testing.T) {
	wpf := MapWPForms(wpfForm{Settings: wpfSettings{FormTitle: "Contact", Recaptcha: true},
		Fields: jsonList[wpfField]{{ID: "1", Type: "email", Label: "Email"}}})
	wpfTag := MapWPForms(wpfForm{Settings: wpfSettings{FormTitle: "Contact"},
		Fields: jsonList[wpfField]{{ID: "1", Type: "email", Label: "Email"}, {ID: "2", Type: "turnstile"}}})
	plain := MapWPForms(wpfForm{Settings: wpfSettings{FormTitle: "Contact"},
		Fields: jsonList[wpfField]{{ID: "1", Type: "email", Label: "Email"}}})
	for name, m := range map[string]MappedForm{"wpforms setting": wpf, "wpforms field": wpfTag} {
		if !m.Settings.EnableCaptcha || !hasString(m.Notes, captchaNote) {
			t.Errorf("%s: captcha %v notes %q", name, m.Settings.EnableCaptcha, m.Notes)
		}
	}
	if plain.Settings.EnableCaptcha || len(plain.Notes) > 0 {
		t.Errorf("wpforms without captcha: captcha %v notes %q", plain.Settings.EnableCaptcha, plain.Notes)
	}
}
