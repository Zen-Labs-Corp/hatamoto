package webconf

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/statichost"
)

var update = flag.Bool("update", false, "rewrite golden files")

func compareGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/webconf -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden (run with -update to accept):\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

func testHeaders() []Header {
	return []Header{
		{"X-Content-Type-Options", "nosniff"},
		{"X-Frame-Options", "SAMEORIGIN"},
		{"Referrer-Policy", "strict-origin-when-cross-origin"},
		{"Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; form-action 'self'"},
	}
}

func testRedirects() []Redirect {
	return []Redirect{
		{"/old-page", "/new-page", 301},
		{"/promo", "https://example.com/offers?src=old", 302},
		{"/blog/:p1/amp", "/articles/:p1", 301},
		{"/docs/*", "/help/:splat", 308},
		{"/gone", "/elsewhere", 410},
	}
}

func sameHostInput() Input {
	return Input{
		Site:     "https://example.com",
		Root:     "/srv/site/public",
		Upstream: "127.0.0.1:8090",
		Proxy:    statichost.ProxyPaths("/admin", "/api-public"),
		Headers:  testHeaders(),

		MaxBodyMB: 15,
		AdminPath: "/admin", AdminBodyMB: 300,
		Redirects: testRedirects(),
	}
}

func liveOriginInput() Input {
	in := sameHostInput()
	in.Live = "https://live.example.com"
	return in
}

func TestCaddyGolden(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"caddy-samehost.golden": sameHostInput(), "caddy-liveorigin.golden": liveOriginInput()} {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		compareGolden(t, name, out.Caddy)
	}
}

func TestNginxGolden(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"nginx-samehost.golden": sameHostInput(), "nginx-liveorigin.golden": liveOriginInput()} {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		compareGolden(t, name, out.Nginx)
	}
}

func TestApacheGolden(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"apache-samehost.golden": sameHostInput(), "apache-liveorigin.golden": liveOriginInput()} {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		compareGolden(t, name, out.Apache)
	}
}

func TestApacheLiveOriginSplitsVhosts(t *testing.T) {
	t.Parallel()
	same, _ := Generate(sameHostInput())
	live, _ := Generate(liveOriginInput())
	if strings.Count(same.Apache, "\n<VirtualHost ") != 1 || !strings.Contains(same.Apache, "ProxyPass /forms/ http://127.0.0.1:8090/forms/") {
		t.Errorf("same host must be one vhost with proxy paths:\n%s", same.Apache)
	}
	if n := strings.Count(live.Apache, "\n<VirtualHost "); n != 2 {
		t.Fatalf("live origin must have two vhosts, got %d:\n%s", n, live.Apache)
	}
	site, liveVhost, _ := strings.Cut(live.Apache, "\n\n<VirtualHost ")
	if strings.Contains(site, "ProxyPass") || strings.Contains(site, "[P,L]") || strings.Contains(site, "LimitRequestBody") {
		t.Errorf("the static vhost must not proxy or limit bodies:\n%s", site)
	}
	if !strings.Contains(liveVhost, "ServerName live.example.com") || !strings.Contains(liveVhost, "ProxyPass / http://127.0.0.1:8090/ flushpackets=on") {
		t.Errorf("the live vhost must proxy to Hatamoto:\n%s", liveVhost)
	}
}

func TestApacheRedirectOrder(t *testing.T) {
	t.Parallel()
	out, _ := Generate(sameHostInput())
	exact, wild := strings.Index(out.Apache, "^/old-page$"), strings.Index(out.Apache, "^/blog/")
	if exact < 0 || wild < 0 || exact > wild {
		t.Errorf("exact redirects must come before wildcard ones:\n%s", out.Apache)
	}
	if !strings.Contains(out.Apache, "RewriteRule ^/old-page$ /new-page [R=301,L]") || !strings.Contains(out.Apache, "# skipped: /gone") {
		t.Errorf("missing redirect or skip line:\n%s", out.Apache)
	}
	if strings.Contains(out.Apache, "RedirectMatch") || strings.Contains(out.Apache, "\n\tRedirect ") {
		t.Errorf("redirects must be RewriteRules only:\n%s", out.Apache)
	}
}

func TestApacheHeaderPercentIsDoubled(t *testing.T) {
	t.Parallel()
	in := sameHostInput()
	in.Headers = []Header{{"X-Test", "100%"}}
	out, err := Generate(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Apache, `Header always set X-Test "100%%"`) {
		t.Errorf("a percent sign in a header value must be doubled:\n%s", out.Apache)
	}
}

func TestNginxLiveOriginSplitsServers(t *testing.T) {
	t.Parallel()
	same, _ := Generate(sameHostInput())
	live, _ := Generate(liveOriginInput())
	if !strings.Contains(same.Nginx, "location ^~ /forms/ {") || strings.Count(same.Nginx, "server {") != 1 {
		t.Errorf("same host must be one server with proxy locations:\n%s", same.Nginx)
	}
	site, liveServer, ok := strings.Cut(live.Nginx, "\n\nserver {")
	if !ok || strings.Contains(site, "proxy_pass") || !strings.Contains(liveServer, "server_name live.example.com;") ||
		!strings.Contains(liveServer, "proxy_pass http://127.0.0.1:8090;") {
		t.Errorf("live origin must split the proxy from the files:\n%s", live.Nginx)
	}
	// Headers sit only in the static locations: add_header in a proxied location would drop inherited ones.
	// Same host adds the four file-or-Hatamoto locations (media, theme, fonts, .well-known).
	if n := strings.Count(same.Nginx, "add_header X-Frame-Options"); n != 2+4 {
		t.Errorf("headers must be set in /, /404.html and the file-first locations only, got %d:\n%s", n, same.Nginx)
	}
	if n := strings.Count(live.Nginx, "add_header X-Frame-Options"); n != 2 {
		t.Errorf("live origin headers must be set in / and /404.html only, got %d", n)
	}
}

func TestGenerateRejectsUnsafeValues(t *testing.T) {
	t.Parallel()
	for name, mut := range map[string]func(*Input){
		"root semicolon":  func(in *Input) { in.Root = "/srv/a;b" },
		"root newline":    func(in *Input) { in.Root = "/srv/a\nb" },
		"root brace":      func(in *Input) { in.Root = "/srv/a}" },
		"root space":      func(in *Input) { in.Root = "/srv/my site" },
		"root dollar":     func(in *Input) { in.Root = "/srv/$x" },
		"root relative":   func(in *Input) { in.Root = "srv/site" },
		"upstream space":  func(in *Input) { in.Upstream = "127.0.0.1 :8090" },
		"upstream noport": func(in *Input) { in.Upstream = "127.0.0.1" },
		"upstream brace":  func(in *Input) { in.Upstream = "a{b}:80" },
		"proxy path":      func(in *Input) { in.Proxy = append(in.Proxy, statichost.ProxyPath{Path: "/a b"}) },
		"proxy brace":     func(in *Input) { in.Proxy = append(in.Proxy, statichost.ProxyPath{Path: "/a{"}) },
		"admin root":      func(in *Input) { in.AdminPath = "/" },
		"admin empty":     func(in *Input) { in.AdminPath = "" },
		"admin brace":     func(in *Input) { in.AdminPath = "/a{b" },
		"site path":       func(in *Input) { in.Site = "https://example.com/x" },
		"site scheme":     func(in *Input) { in.Site = "ftp://example.com" },
		"site host":       func(in *Input) { in.Site = "https://exa mple.com" },
		"site port 0":     func(in *Input) { in.Site = "https://example.com:0" },
		"site port big":   func(in *Input) { in.Site = "https://example.com:65536" },
		"live port 0":     func(in *Input) { in.Live = "https://live.example.com:0" },
		"live host":       func(in *Input) { in.Live = "https://live.example.com;x" },
		"header quote":    func(in *Input) { in.Headers = []Header{{"X-A", `a"b`}} },
		"header var":      func(in *Input) { in.Headers = []Header{{"X-A", "${x}"}} },
		"header newline":  func(in *Input) { in.Headers = []Header{{"X-A", "a\nb"}} },
		"header expr":     func(in *Input) { in.Headers = []Header{{"X-A", "expr=file('/etc/passwd')"}} },
		"header expr pad": func(in *Input) { in.Headers = []Header{{"X-A", " EXPR=%{REQUEST_URI}"}} },
		"header name":     func(in *Input) { in.Headers = []Header{{"X A", "a"}} },
	} {
		in := sameHostInput()
		mut(&in)
		out, err := Generate(in)
		if !errors.Is(err, ErrUnsafe) || out.Caddy != "" || out.Nginx != "" {
			t.Errorf("%s: err %v, output %q", name, err, out)
		}
	}
}

func TestCaddyLiveOriginSplitsBlocks(t *testing.T) {
	t.Parallel()
	same, _ := Generate(sameHostInput())
	live, _ := Generate(liveOriginInput())
	if !strings.Contains(same.Caddy, "reverse_proxy 127.0.0.1:8090") || strings.Count(same.Caddy, "\n}\n") != 1 {
		t.Errorf("same host must be one block with a proxy:\n%s", same.Caddy)
	}
	site, liveBlock, ok := strings.Cut(live.Caddy, "\n\nlive.example.com {")
	if !ok || strings.Contains(site, "reverse_proxy") || !strings.Contains(liveBlock, "reverse_proxy 127.0.0.1:8090") {
		t.Errorf("live origin must split the proxy from the files:\n%s", live.Caddy)
	}
}

// Hatamoto's media, theme assets and fonts are served from the folder when the
// file is there; a theme preview (query or cookie) always goes to Hatamoto.
func TestSameHostPassesFallbackPrefixesAndThemePreview(t *testing.T) {
	t.Parallel()
	same, _ := Generate(sameHostInput())
	live, _ := Generate(liveOriginInput())
	for _, want := range []string{
		"@hatamoto_preview_query query hm_theme_preview=*",
		"@hatamoto_preview_cookie header_regexp Cookie (^|;\\s*)hm_theme_preview=",
		"@hatamoto_fallback path /.well-known/* /fonts/* /media/* /theme/*",
		"@missing not file",
		"reverse_proxy @missing 127.0.0.1:8090",
	} {
		if !strings.Contains(same.Caddy, want) {
			t.Errorf("caddy same host lacks %q", want)
		}
	}
	for _, want := range []string{
		"location ^~ /media/ {",
		"location ^~ /theme/ {",
		"location ^~ /fonts/ {",
		"location @hatamoto {",
		"if ($arg_hm_theme_preview != \"\") {",
		"if ($cookie_hm_theme_preview != \"\") {",
		"error_page 418 = @hatamoto;",
	} {
		if !strings.Contains(same.Nginx, want) {
			t.Errorf("nginx same host lacks %q", want)
		}
	}
	// The static origin of a split install never sees these paths.
	for _, bad := range []string{"hm_theme_preview", "hm_as_of", "@hatamoto", "/media/"} {
		if strings.Contains(live.Caddy, bad) || strings.Contains(live.Nginx, bad) {
			t.Errorf("live origin config must not mention %q", bad)
		}
	}
}

// nginx rejects a body over 1 MB by default, so an admin upload would get a 413
// before Hatamoto saw it; MCP streams, so it must not be buffered.
func TestNginxUploadLimitAndStreaming(t *testing.T) {
	t.Parallel()
	same, _ := Generate(sameHostInput())
	live, _ := Generate(liveOriginInput())
	for name, conf := range map[string]string{"same host": same.Nginx, "live origin": live.Nginx} {
		if !strings.Contains(conf, "client_max_body_size 15m;") || !strings.Contains(conf, "proxy_http_version 1.1;") {
			t.Errorf("%s: no body limit or HTTP/1.1 upstream:\n%s", name, conf)
		}
	}
	// The large admin limit is inside the admin location only; the server keeps the public one.
	for name, conf := range map[string]string{"same host": same.Nginx, "live origin": live.Nginx} {
		if n := strings.Count(conf, "client_max_body_size 300m;"); n != 1 {
			t.Errorf("%s: the admin limit must appear once:\n%s", name, conf)
		}
		_, rest, _ := strings.Cut(conf, "location ^~ /admin/ {")
		block, _, _ := strings.Cut(rest, "}")
		if !strings.Contains(block, "client_max_body_size 300m;") {
			t.Errorf("%s: the admin location lacks the upload limit:\n%s", name, block)
		}
	}
	// Streaming an admin upload would put it under Hatamoto's read timeout.
	for name, conf := range map[string]string{"same host": same.Nginx, "live origin": live.Nginx} {
		if strings.Contains(conf, "proxy_request_buffering") {
			t.Errorf("%s: the admin location must keep nginx's request buffering", name)
		}
	}
	for _, loc := range []string{"location = /mcp {", "location ^~ /mcp/ {"} {
		_, rest, ok := strings.Cut(same.Nginx, loc)
		block, _, _ := strings.Cut(rest, "}")
		if !ok || !strings.Contains(block, "proxy_buffering off;") {
			t.Errorf("%s must turn proxy buffering off", loc)
		}
	}
	if strings.Count(same.Nginx, "proxy_buffering off;") != 2 {
		t.Error("only the MCP locations stream")
	}
	in := sameHostInput()
	in.MaxBodyMB, in.AdminBodyMB = 0, 0
	if out, _ := Generate(in); strings.Contains(out.Nginx, "client_max_body_size") {
		t.Error("an unset limit must leave nginx's default")
	}
	in.MaxBodyMB = -1
	if _, err := Generate(in); !errors.Is(err, ErrUnsafe) {
		t.Errorf("negative limit: %v", err)
	}
}

// Caddy's error route runs for every failed request, proxy failures included.
func TestCaddyErrorRouteIsFor404Only(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"same host": sameHostInput(), "live origin": liveOriginInput()} {
		out, _ := Generate(in)
		_, errs, ok := strings.Cut(out.Caddy, "handle_errors {")
		errs, _, _ = strings.Cut(errs, "\n\t}\n")
		if !ok || !strings.Contains(errs, "@notfound expression {err.status_code} == 404") || !strings.Contains(errs, "handle @notfound {") {
			t.Fatalf("%s: the error route is not limited to 404:\n%s", name, out.Caddy)
		}
		for _, h := range testHeaders() {
			if !strings.Contains(errs, h.Name+" ") {
				t.Errorf("%s: the 404 page lacks %s", name, h.Name)
			}
		}
		if strings.Count(errs, "rewrite * /404.html") != 1 || strings.Contains(strings.Split(errs, "handle @notfound")[0], "rewrite") {
			t.Errorf("%s: the rewrite must sit inside the 404 handle", name)
		}
	}
}

// A theme asset kept at the same path in every theme (a script, an image) must
// come from Hatamoto, not from the export, while a preview is on.
func TestNginxPreviewReachesHatamotoFromFallbackPrefixes(t *testing.T) {
	t.Parallel()
	got, _ := Generate(sameHostInput())
	for _, p := range []string{"/media/", "/theme/", "/fonts/"} {
		want := "location ^~ " + p + " {\n\t\tif ($arg_hm_theme_preview != \"\") {\n\t\t\treturn 418;\n\t\t}\n" +
			"\t\tif ($cookie_hm_theme_preview != \"\") {\n\t\t\treturn 418;\n\t\t}\n"
		if !strings.Contains(got.Nginx, want) {
			t.Errorf("nginx %s block does not hand a preview to Hatamoto", p)
		}
	}
}

// certbot --webroot writes its token into the folder; Hatamoto must not take
// /.well-known/acme-challenge/ over.
func TestACMEChallengeIsServedFromTheFolder(t *testing.T) {
	t.Parallel()
	got, _ := Generate(sameHostInput())
	if !strings.Contains(got.Nginx, "location ^~ /.well-known/ {") || !strings.Contains(got.Nginx, "try_files $uri @hatamoto;") {
		t.Error("nginx must serve /.well-known/ from the folder first")
	}
	if strings.Contains(got.Nginx, "location ^~ /.well-known/ {\n\t\tproxy_pass") {
		t.Error("nginx proxies all of /.well-known/")
	}
	if !strings.Contains(got.Caddy, "/.well-known/*") || strings.Contains(strings.Split(got.Caddy, "@hatamoto_fallback")[0], "/.well-known/*") {
		t.Error("caddy must list /.well-known/ among the file-first paths")
	}
}

// A file served from the folder under /media, /theme or /fonts carries the same
// security headers as a page; what Hatamoto answers keeps its own.
func TestFallbackPrefixesKeepSecurityHeaders(t *testing.T) {
	t.Parallel()
	got, _ := Generate(sameHostInput())
	for _, p := range []string{"/media/", "/theme/", "/fonts/", "/.well-known/"} {
		start := strings.Index(got.Nginx, "location ^~ "+p+" {")
		if start < 0 {
			t.Fatalf("nginx has no %s block", p)
		}
		block := got.Nginx[start : start+strings.Index(got.Nginx[start:], "\n\t}")]
		for _, h := range testHeaders() {
			if !strings.Contains(block, "add_header "+h.Name+" ") {
				t.Errorf("nginx %s block lacks %s", p, h.Name)
			}
		}
	}
	start := strings.Index(got.Caddy, "handle @hatamoto_fallback {")
	block := got.Caddy[start : start+strings.Index(got.Caddy[start:], "\n\t}")]
	if !strings.Contains(block, "@present file") || !strings.Contains(block, "header @present {") {
		t.Errorf("caddy fallback handle must add headers to existing files only:\n%s", block)
	}
	for _, h := range testHeaders() {
		if !strings.Contains(block, h.Name) {
			t.Errorf("caddy fallback handle lacks %s", h.Name)
		}
	}
}

// certbot appends its redirect after the rewrites, so deep links would stay on
// HTTP: the TLS note must tell the operator to use a separate redirect vhost.
func TestApacheTLSNoteUsesSeparateRedirectVhost(t *testing.T) {
	t.Parallel()
	got, _ := Generate(sameHostInput())
	for _, want := range []string{"--no-redirect", "# Then add a separate <VirtualHost *:80>", "#   Redirect permanent / https://example.com/"} {
		if !strings.Contains(got.Apache, want) {
			t.Errorf("TLS note lacks %q:\n%s", want, got.Apache)
		}
	}
}

func TestApacheHiddenFilesCoverDoubleSlash(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"same host": sameHostInput(), "live origin": liveOriginInput()} {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`RewriteRule ^/+_redirects$ - [R=404,L]`,
			`RewriteRule ^/+\.hatamoto-static\.json$ - [R=404,L]`,
			"Apache 2.4.52 or newer",
			"\tRewriteMap hm_escape int:escape\n",
			"\tRewriteRule ^(.*)$ ${hm_escape:$1} [R=308,NE,L]\n",
		} {
			if !strings.Contains(out.Apache, want) {
				t.Errorf("%s: missing %q", name, want)
			}
		}
		if strings.Contains(out.Apache, "RewriteRule ^/_redirects$") {
			t.Errorf("%s: single-slash hidden rule left", name)
		}
	}
}

func TestApacheListenForCustomPort(t *testing.T) {
	t.Parallel()
	gen := func(site, live string) string {
		in := sameHostInput()
		in.Site, in.Live = site, live
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		return out.Apache
	}
	if out := gen("https://example.com", ""); strings.Contains(out, "Listen") {
		t.Error("default port emitted a Listen line")
	}
	out := gen("https://example.com:8443", "")
	if n := strings.Count(out, "\nListen 8443\n"); n != 1 {
		t.Errorf("Listen 8443 count = %d, want 1", n)
	}
	if strings.Index(out, "Listen 8443") > strings.Index(out, "<VirtualHost") {
		t.Error("Listen comes after the first <VirtualHost")
	}
	if want := "duplicate listeners.\nListen 8443\n"; !strings.Contains(out, want) {
		t.Errorf("Listen 8443 lacks the remove-duplicates comment right above it\n%s", out)
	}
	if n := strings.Count(gen("https://example.com:8443", "https://live.example.com:8443"), "\nListen 8443\n"); n != 1 {
		t.Errorf("shared port: Listen 8443 count = %d, want 1", n)
	}
	out = gen("https://example.com:8443", "https://live.example.com:8080")
	if !strings.Contains(out, "\nListen 8443\n") || !strings.Contains(out, "\nListen 8080\n") {
		t.Errorf("two ports: want both Listen lines\n%s", out)
	}
	if out := gen("https://example.com:443", ""); strings.Contains(out, "Listen") {
		t.Error("port 443 emitted a Listen line")
	}
}

func TestApacheDirectoryEscapesGlob(t *testing.T) {
	t.Parallel()
	in := sameHostInput()
	in.Root = "/srv/a[b]*?c"
	out, err := Generate(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<Directory /srv/a[[]b][*][?]c>", "DocumentRoot /srv/a[b]*?c"} {
		if !strings.Contains(out.Apache, want) {
			t.Errorf("missing %q", want)
		}
	}
	in.Root = "/srv/site/public"
	out, err = Generate(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Apache, "<Directory /srv/site/public>") {
		t.Error("plain root changed")
	}
}

func TestApacheForwardedHeaders(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]Input{"same host": sameHostInput(), "live origin": liveOriginInput()} {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"ProxyAddHeaders Off",
			"RequestHeader unset X-Forwarded-Host",
			"RequestHeader unset X-Real-IP",
			"RequestHeader unset Forwarded",
			`RequestHeader append X-Forwarded-For "expr=%{REMOTE_ADDR}"`,
		} {
			if n := strings.Count(out.Apache, want); n != 1 {
				t.Errorf("%s: %q count = %d, want 1", name, want, n)
			}
		}
		for _, bad := range []string{"RequestHeader set X-Forwarded-Host", "RequestHeader add X-Forwarded-Host", "RequestHeader append X-Forwarded-Host"} {
			if strings.Contains(out.Apache, bad) {
				t.Errorf("%s: contains %q", name, bad)
			}
		}
	}
}

func TestApacheProxiedPathsBeforeWildcardRedirects(t *testing.T) {
	t.Parallel()
	in := sameHostInput()
	out, err := Generate(in)
	if err != nil {
		t.Fatal(err)
	}
	a := out.Apache
	first, last := strings.Index(a, "^/old-page$"), strings.Index(a, "RewriteRule ^/blog/")
	if first < 0 || last < 0 {
		t.Fatalf("redirect rules missing:\n%s", a)
	}
	for _, m := range []string{
		"RewriteRule ^/admin/ - [L]", "RewriteRule ^/api/ - [L]", "RewriteRule ^/[^/]+/search$ - [L]",
		`RewriteRule ^/\.well-known/`, "hm_theme_preview",
	} {
		if i := strings.Index(a, m); i < first || i > last {
			t.Errorf("%q at %d, want between the exact redirects (%d) and the wildcard ones (%d)", m, i, first, last)
		}
	}
	proxied := 0
	for _, p := range in.Proxy {
		if !p.Fallback {
			proxied++
		}
	}
	if n := strings.Count(a, " - [L]"); n != proxied {
		t.Errorf("%d pass-through rules, want one per ProxyPass path (%d)", n, proxied)
	}
}

func TestApacheWildcardDecodedQuestionMark(t *testing.T) {
	t.Parallel()
	out, err := Generate(sameHostInput())
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		`RewriteCond %{REQUEST_URI} \?`,
		`RewriteRule ^/docs/([^\x5c[:cntrl:]]*)$ /help/${hm_escape:$1} [R=308,NE,L]`,
		`RewriteRule ^/docs/([^\x5c[:cntrl:]]*)$ /help/$1 [R=308,L]`,
	}, "\n\t")
	if !strings.Contains(out.Apache, want) {
		t.Errorf("guarded wildcard rule missing:\n%s", out.Apache)
	}
	if strings.Contains(out.Apache, "UnsafeAllow3F") {
		t.Error("UnsafeAllow3F is unknown on Apache 2.4.52")
	}
}

func TestApacheProxyKeepsRawPath(t *testing.T) {
	t.Parallel()
	out, err := Generate(sameHostInput())
	if err != nil {
		t.Fatal(err)
	}
	a := out.Apache
	if strings.Contains(a, "%{REQUEST_URI} [P") || strings.Contains(a, "[P,L]") {
		t.Errorf("a [P] rule takes the decoded path:\n%s", a)
	}
	// the theme preview plus the fallback prefixes (.well-known, fonts, media, theme)
	if n, c := strings.Count(a, "[P,NE,L]"), strings.Count(a, "RewriteCond %{THE_REQUEST}"); n != 5 || c != n+1 {
		// one more condition: the canonical redirect for dot segments, which reads the raw request line too
		t.Errorf("[P,NE,L] rules = %d, THE_REQUEST conditions = %d, want 5 and 6", n, c)
	}
	for _, l := range strings.Split(a, "\n") {
		// Exact paths go without nocanon: with a query string mod_proxy cannot match
		// the raw URI against ^(/search)$ and logs AH01136 on every request.
		if strings.HasPrefix(l, "\tProxyPass ") && !strings.HasSuffix(l, " nocanon") {
			t.Errorf("ProxyPass line without nocanon: %q", l)
		}
		if strings.HasPrefix(l, "\tProxyPassMatch ") && strings.Contains(l, "nocanon") {
			t.Errorf("exact-path ProxyPassMatch carries nocanon: %q", l)
		}
	}
	live, err := Generate(liveOriginInput())
	if err != nil {
		t.Fatal(err)
	}
	if want := "ProxyPass / http://127.0.0.1:8090/ flushpackets=on nocanon"; !strings.Contains(live.Apache, want) {
		t.Errorf("missing %q", want)
	}
}

func TestApacheCanonicalRegexStopsAtHash(t *testing.T) {
	got, err := Generate(sameHostInput())
	if err != nil {
		t.Fatal(err)
	}
	apache := got.Apache
	const want = `	RewriteCond %{THE_REQUEST} "^\S+ (?:[a-zA-Z][a-zA-Z0-9+.-]*://[^/]*)?(?:/[^/?#\s]*)*/(?:/|(?:\.|%2[eE]){1,2}[/?#\s])"`
	var line string
	for _, l := range strings.Split(apache, "\n") {
		if strings.Contains(l, `%{THE_REQUEST} "^\S+ `) {
			line = l
			break
		}
	}
	if line != want {
		t.Fatalf("THE_REQUEST line =\n%s\nwant\n%s", line, want)
	}
	pat := line[strings.Index(line, `"`)+1 : strings.LastIndex(line, `"`)]
	re := regexp.MustCompile(pat)
	for _, r := range []string{"GET /a/.#x HTTP/1.1", "GET /a/..#x HTTP/1.1", "GET /a/./b HTTP/1.1", "GET //x HTTP/1.1"} {
		if !re.MatchString(r) {
			t.Errorf("%q should match", r)
		}
	}
	for _, r := range []string{"GET /a/.b#x HTTP/1.1", "GET /a/b#/./c HTTP/1.1"} {
		if re.MatchString(r) {
			t.Errorf("%q should not match", r)
		}
	}
	if m, r := strings.Index(apache, "MergeSlashes On"), strings.Index(apache, "RewriteEngine On"); m < 0 || m > r {
		t.Errorf("MergeSlashes On at %d, RewriteEngine On at %d: want it first", m, r)
	}
}

func TestNginxDenyDotfiles(t *testing.T) {
	t.Parallel()
	const deny = "location ~ /\\.(?!well-known(/|$)) {\n%sreturn 404;\n%s}"
	server := "\t" + strings.Replace(strings.Replace(deny, "%s", "\t\t", 1), "%s", "\t", 1)
	nested := "\t\t" + strings.Replace(strings.Replace(deny, "%s", "\t\t\t", 1), "%s", "\t\t", 1)
	for name, in := range map[string]Input{"samehost": sameHostInput(), "liveorigin": liveOriginInput()} {
		got, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		i := strings.Index(got.Nginx, server)
		if i < 0 || i > strings.Index(got.Nginx, "\tlocation / {") {
			t.Errorf("%s: nginx lacks the server-level dotfile block before location /", name)
		}
		if name != "samehost" {
			continue
		}
		for _, p := range []string{"/.well-known/", "/media/", "/theme/", "/fonts/"} {
			start := strings.Index(got.Nginx, "location ^~ "+p+" {")
			if start < 0 {
				t.Fatalf("nginx has no %s block", p)
			}
			block := got.Nginx[start : start+strings.Index(got.Nginx[start:], "\n\t}")]
			if !strings.Contains(block, nested) {
				t.Errorf("nginx %s block lacks the nested dotfile block", p)
			}
		}
	}
}

func TestCaddyDenyDotfiles(t *testing.T) {
	t.Parallel()
	got, err := Generate(sameHostInput())
	if err != nil {
		t.Fatal(err)
	}
	const matcher = "\t\t@dotfile {\n\t\t\tpath_regexp /\\.\n\t\t\tnot path_regexp ^/\\.well-known(/[^./][^/]*)*/?$\n\t\t}\n\t\trespond @dotfile 404\n"
	if n := strings.Count(got.Caddy, matcher); n != 2 {
		t.Fatalf("caddy has the dotfile matcher %d times, want 2 (main handle and fallback handle)", n)
	}
	fb := strings.Index(got.Caddy, "handle @hatamoto_fallback {")
	if fb < 0 || !strings.Contains(got.Caddy[fb:fb+strings.Index(got.Caddy[fb:], "\n\t}")], matcher) {
		t.Error("the fallback handle lacks the dotfile matcher")
	}
	deny, allow := regexp.MustCompile(`/\.`), regexp.MustCompile(`^/\.well-known(/[^./][^/]*)*/?$`)
	denied := func(p string) bool { return deny.MatchString(p) && !allow.MatchString(p) }
	for _, p := range []string{"/.env", "/a/.git/x", "/.well-known/.env", "/media/.env"} {
		if !denied(p) {
			t.Errorf("%s should be denied", p)
		}
	}
	for _, p := range []string{"/.well-known/acme-challenge/t", "/.well-known", "/"} {
		if denied(p) {
			t.Errorf("%s should be allowed", p)
		}
	}
}

// An owner's as-of view (the hm_as_of cookie) must reach Hatamoto, not the exported files.
func TestGoldensPassAsOfCookieToHatamoto(t *testing.T) {
	t.Parallel()
	read := func(n string) string {
		b, err := os.ReadFile(filepath.Join("testdata", "golden", n))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	caddy := read("caddy-samehost.golden")
	if !strings.Contains(caddy, "\t@hatamoto_as_of_cookie header_regexp Cookie (^|;\\s*)hm_as_of=\n\thandle @hatamoto_as_of_cookie {\n\t\treverse_proxy 127.0.0.1:8090\n") {
		t.Error("caddy same host does not proxy the hm_as_of cookie to Hatamoto")
	}
	if !strings.Contains(caddy, "\t@hatamoto_branch header_regexp Cookie (^|;\\s*)hm_branch=\n\thandle @hatamoto_branch {\n\t\treverse_proxy 127.0.0.1:8090\n") {
		t.Error("caddy same host does not proxy the hm_branch cookie to Hatamoto")
	}
	if !strings.Contains(caddy, "\t@hatamoto_preview_site header_regexp Cookie (^|;\\s*)hm_preview=\n\thandle @hatamoto_preview_site {") {
		t.Error("caddy same host does not proxy the hm_preview cookie to Hatamoto")
	}
	nginx := read("nginx-samehost.golden")
	if got := strings.Count(nginx, "if ($cookie_hm_preview != \"\") {\n\t\t\treturn 418;"); got != 5 {
		t.Errorf("nginx hm_preview bypasses = %d, want 5", got)
	}
	if got := strings.Count(nginx, "if ($cookie_hm_branch != \"\") {\n\t\t\treturn 418;"); got != 5 {
		t.Errorf("nginx hm_branch bypasses = %d, want 5", got)
	}
	n := strings.Count(nginx, "if ($cookie_hm_as_of != \"\") {\n\t\t\treturn 418;")
	if p := strings.Count(nginx, "if ($cookie_hm_theme_preview != \"\") {"); n != p || n != 5 {
		t.Errorf("nginx hm_as_of bypasses = %d, theme preview bypasses = %d, want 5 each", n, p)
	}
	apache := read("apache-samehost.golden")
	want := "RewriteCond %{QUERY_STRING} (^|&)hm_theme_preview=[^&] [OR]\n\tRewriteCond %{HTTP_COOKIE} (^|;\\s*)hm_theme_preview=[^;] [OR]\n\tRewriteCond %{HTTP_COOKIE} (^|;\\s*)hm_as_of=[^;] [OR]\n\tRewriteCond %{HTTP_COOKIE} (^|;\\s*)hm_preview=[^;] [OR]\n\tRewriteCond %{HTTP_COOKIE} (^|;\\s*)hm_branch=[^;]\n\tRewriteCond %{THE_REQUEST}"
	if !strings.Contains(apache, want) {
		t.Error("apache same host lacks the hm_as_of, hm_preview and hm_branch conditions as the last bypass lines")
	}
	for _, g := range []string{"caddy-liveorigin.golden", "nginx-liveorigin.golden", "apache-liveorigin.golden"} {
		if strings.Contains(read(g), "hm_as_of") {
			t.Errorf("%s: the static origin of a split install must not mention hm_as_of", g)
		}
	}
}
