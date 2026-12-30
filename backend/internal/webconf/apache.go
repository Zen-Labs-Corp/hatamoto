package webconf

import (
	"fmt"
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/statichost"
)

// tlsNote is the comment for HTTPS: the rules below must sit in the *:443 vhost,
// and plain HTTP gets its own vhost that only redirects. A redirect that
// certbot appended after these rules would never run for the pages the
// rewrites already answer, leaving deep links on HTTP.
func tlsNote(w func(string, ...any), name string) {
	w("\t# For HTTPS use <VirtualHost *:443> and uncomment (certbot --apache --no-redirect writes these):")
	w("\t# SSLEngine on")
	w("\t# SSLCertificateFile /etc/letsencrypt/live/%s/fullchain.pem", name)
	w("\t# SSLCertificateKeyFile /etc/letsencrypt/live/%s/privkey.pem", name)
	w("\t# Then add a separate <VirtualHost *:80> that only redirects, so that every page upgrades:")
	w("\t#   <VirtualHost *:80>")
	w("\t#   ServerName %s", name)
	w("\t#   Redirect permanent / https://%s/", name)
	w("\t#   </VirtualHost>")
}

// apacheDirPath escapes a path for <Directory>, which Apache matches with
// fnmatch: /srv/site* would also open /srv/site-old. A bracket is the escape
// that works there; a backslash makes Apache compare the text literally and
// deny the folder.
func apacheDirPath(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '*', '?', '[':
			b.WriteString("[" + string(r) + "]")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// apacheProxyPattern is the mod_rewrite pattern of the path a ProxyPass line maps.
func apacheProxyPattern(p statichost.ProxyPath) string {
	switch {
	case p.Locale:
		return "^/[^/]+" + regexp.QuoteMeta(p.Path) + "$"
	case p.Prefix:
		return "^" + regexp.QuoteMeta(p.Path)
	default:
		return "^" + regexp.QuoteMeta(p.Path) + "$"
	}
}

// apache renders Apache 2.4 virtual hosts. mod_rewrite runs before ProxyPass in
// a virtual host, so the redirects, the preview and the file-first paths are
// RewriteRules, and the plain proxy paths follow as ProxyPass lines.
func apache(in Input, rules []rule) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	adminPath := strings.TrimRight(in.AdminPath, "/")
	adminLimit := func() {
		if in.AdminBodyMB > 0 && adminPath != "" {
			w("\t<Location %s/>", adminPath)
			w("\t\tLimitRequestBody %d", in.AdminBodyMB<<20)
			w("\t</Location>")
		}
	}
	proxyHeaders := func() {
		w("\tProxyPreserveHost On")
		// mod_proxy would add X-Forwarded-Host on plain HTTP too, and Hatamoto reads
		// it as "behind TLS"; Host and X-Forwarded-Proto say all it needs. The
		// forwarded headers are set here, never taken from the client.
		w("\tProxyAddHeaders Off")
		w("\tRequestHeader unset X-Forwarded-Host")
		// Hatamoto falls back to these when X-Forwarded-For has no untrusted hop.
		w("\tRequestHeader unset X-Real-IP")
		w("\tRequestHeader unset Forwarded")
		w("\tRequestHeader append X-Forwarded-For \"expr=%%{REMOTE_ADDR}\"")
		w("\tRequestHeader set X-Forwarded-Proto \"expr=%%{REQUEST_SCHEME}\"")
	}
	upstream := "http://" + in.Upstream
	// rawPath is the last condition of every [P] rule: %{REQUEST_URI} is decoded, so
	// %3F and %25 would reach Hatamoto as ? and % (and Apache 2.4.60+ refuses a ?
	// from a decoded path). THE_REQUEST has the path as the client sent it, origin
	// or absolute form; NE keeps mod_proxy from encoding it again (proxy-nocanon).
	rawPath := func() {
		w("\tRewriteCond %%{THE_REQUEST} \"^\\S+ (?:[a-zA-Z][a-zA-Z0-9+.-]*://[^/]*)?(/[^?\\s]*)\"")
	}

	w("# Static site published by Hatamoto: %s is served from disk.", in.Root)
	if in.Live == "" {
		w("# Island paths, the admin and previews are passed to Hatamoto on %s.", in.Upstream)
	} else {
		w("# Islands and the admin live on %s, which is passed to Hatamoto on %s.", hostOf(in.Live), in.Upstream)
	}
	w("# Needs Apache 2.4.52 or newer with mod_ssl, mod_rewrite, mod_proxy, mod_proxy_http, mod_headers.")
	name, port := nginxListen(in.Site)
	lname, lport := "", ""
	if in.Live != "" {
		lname, lport = nginxListen(in.Live)
	}
	// Distributions listen on 80 and 443 already, and a second Listen on the same
	// port stops Apache; any other port needs its own line or the vhost is unreachable.
	seen := map[string]bool{}
	for _, p := range []string{port, lport} {
		if p == "" || p == "80" || p == "443" || seen[p] {
			continue
		}
		seen[p] = true
		w("# Remove any existing \"Listen %s\" (ports.conf or another vhost file): Apache refuses duplicate listeners.", p)
		w("Listen %s", p)
	}
	w("<VirtualHost *:%s>", port)
	tlsNote(w, name)
	w("\tServerName %s", name)
	w("\tDocumentRoot %s", in.Root)
	w("\t<Directory %s>", apacheDirPath(in.Root))
	w("\t\tRequire all granted")
	w("\t\tAllowOverride None")
	w("\t\tOptions -Indexes")
	for _, h := range in.Headers { // files only: a proxied response never enters <Directory>
		w("\t\tHeader always set %s \"%s\"", h.Name, strings.ReplaceAll(h.Value, "%", "%%"))
	}
	w("\t</Directory>")
	w("\tDirectoryIndex index.html")
	w("\tErrorDocument 404 /404.html")
	if in.Live == "" {
		if in.MaxBodyMB > 0 {
			w("\tLimitRequestBody %d", in.MaxBodyMB<<20)
		}
		adminLimit()
		proxyHeaders()
	}
	// The canonical redirect below sends a doubled slash to the merged path; with
	// MergeSlashes Off it would redirect to itself forever. On is Apache's default
	// (2.4.39+), set here so a server-wide Off cannot reach this site.
	w("\tMergeSlashes On")
	w("\tRewriteEngine On")
	// int:escape percent-encodes a decoded path (? included, / kept) for the redirect rules.
	w("\tRewriteMap hm_escape int:escape")
	// ^/+: with MergeSlashes Off a request for //_redirects keeps both slashes in
	// the vhost and would slip past a ^/_redirects$ rule (the file was still served).
	for _, f := range hiddenFiles {
		w("\tRewriteRule ^/+%s$ - [R=404,L]", regexp.QuoteMeta(strings.TrimPrefix(f, "/")))
	}
	// A path sent with . or .. segments or a doubled slash: redirect to the clean path
	// first. mod_proxy would ignore nocanon on it (AH01136) and the [P] rules would pass
	// the raw segments on. The leading / is required so an absolute-form request cannot
	// skip the scheme and host. MergeSlashes On (above) keeps a doubled slash from looping.
	// REDIRECT_STATUS is set on an ErrorDocument pass (the request line is still the
	// raw one): the 404 of //_redirects must stay a 404, not become a redirect to /404.html.
	w("\tRewriteCond %%{ENV:REDIRECT_STATUS} ^$")
	w("\tRewriteCond %%{THE_REQUEST} \"^\\S+ (?:[a-zA-Z][a-zA-Z0-9+.-]*://[^/]*)?(?:/[^/?#\\s]*)*/(?:/|(?:\\.|%%2[eE]){1,2}[/?#\\s])\"")
	w("\tRewriteRule ^(.*)$ ${hm_escape:$1} [R=308,NE,L]")
	exact, wild := apacheRedirects(rules)
	for _, l := range exact {
		w("\t%s", l)
	}
	if in.Live == "" {
		// A theme preview is a query or a cookie on any page: pass it to Hatamoto.
		w("\tRewriteCond %%{QUERY_STRING} (^|&)%s=[^&] [OR]", previewName)
		w("\tRewriteCond %%{HTTP_COOKIE} (^|;\\s*)%s=[^;] [OR]", previewName)
		w("\tRewriteCond %%{HTTP_COOKIE} (^|;\\s*)%s=[^;] [OR]", asOfName)
		w("\tRewriteCond %%{HTTP_COOKIE} (^|;\\s*)%s=[^;] [OR]", previewSiteName)
		w("\tRewriteCond %%{HTTP_COOKIE} (^|;\\s*)%s=[^;]", branchName) // last bypass cond: no [OR]
		rawPath()
		w("\tRewriteRule ^ %s%%1 [P,NE,L]", upstream)
		for _, p := range in.Proxy {
			if p.Fallback { // the file when the folder has it, else Hatamoto
				w("\tRewriteCond %%{DOCUMENT_ROOT}%%{REQUEST_URI} !-f")
				rawPath()
				w("\tRewriteRule ^%s %s%%1 [P,NE,L]", regexp.QuoteMeta(p.Path), upstream)
			}
		}
		// Stop rewriting on the ProxyPass paths, so that a wildcard redirect below
		// cannot take them (nginx and Caddy match them first too).
		for _, p := range in.Proxy {
			if !p.Fallback {
				w("\tRewriteRule %s - [L]", apacheProxyPattern(p))
			}
		}
	}
	for _, l := range wild {
		w("\t%s", l)
	}
	if in.Live == "" {
		for _, p := range in.Proxy {
			if p.Fallback {
				continue
			}
			// nocanon passes a prefix path as sent. Exact paths go without it: mod_proxy
			// then matches the pattern against the raw URI with its query string, misses
			// ^(/search)$ on /search?q=x and logs AH01136 on every such request. Dot segments
			// and doubled slashes never get here: the canonical redirect above answers them.
			stream, raw := "", " nocanon"
			if strings.HasPrefix(p.Path, "/mcp") { // MCP answers with a stream
				stream, raw = " flushpackets=on", " flushpackets=on nocanon"
			}
			switch {
			case p.Locale:
				w("\tProxyPassMatch ^(/[^/]+%s)$ %s$1%s", regexp.QuoteMeta(p.Path), upstream, stream)
			case p.Prefix:
				w("\tProxyPass %s %s%s%s", p.Path, upstream, p.Path, raw)
			default:
				w("\tProxyPassMatch ^(%s)$ %s$1%s", regexp.QuoteMeta(p.Path), upstream, stream)
			}
		}
	}
	w("\tRewriteCond %%{DOCUMENT_ROOT}%%{REQUEST_URI} -d")
	w("\tRewriteCond %%{DOCUMENT_ROOT}%%{REQUEST_URI}/index.html -f")
	w("\tRewriteRule ^(.*[^/])$ $1/index.html [L]")
	w("</VirtualHost>")

	if in.Live != "" {
		w("")
		w("<VirtualHost *:%s>", lport)
		tlsNote(w, lname)
		w("\tServerName %s", lname)
		proxyHeaders()
		if in.MaxBodyMB > 0 {
			w("\tLimitRequestBody %d", in.MaxBodyMB<<20)
		}
		adminLimit()
		w("\tProxyPass / %s/ flushpackets=on nocanon", upstream)
		w("</VirtualHost>")
	}
	return b.String()
}
