package webconf

import (
	"encoding/base64"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/staticexport"
)

// requestProbe waits for httpd, sends each path as a raw HTTP/1.0 request
// (a client library would normalise the path first) and prints
// "<path> <status> <Location or ->". No single quotes: it sits inside sh -c '...'.
const requestProbe = `
use IO::Socket::INET;
my @paths = ("/", "/media/a%3Fb%25c", "/api/a%3Fb%25c?q=1", "/x%3Fy?hm_theme_preview=1", "/about", "/media/a.jpg", "/old-page", "/promo", "/docs/x", "/admin/x", "/x", "/docs/a%3Fb", "/docs/a/b%3Fc", "/search?q=x", "/a/../api/x", "/./api/x", "/%2e/api/x", "//api/x", "/api//x", "/api/a/./b", "/api/a%2Fb", "/x/%2f/y", "/api/x", "//_redirects", "/./\\evil.com", "/.%2e/%5Cevil.com", "/a/./%0d%0aSet-Cookie:x", "/docs/%0d%0aSet-Cookie:x%3Fy", "/docs/\\evil.com%3Fy", "/a/.#x");
for my $p (@paths) {
	my $s;
	for (1..50) { $s = IO::Socket::INET->new(PeerAddr => q{127.0.0.1:8080}) and last; select(undef, undef, undef, 0.2); }
	die qq{httpd not up\n} unless $s;
	print $s qq{GET $p HTTP/1.0\r\nHost: example.com\r\nX-Forwarded-Host: evil.example.com\r\nX-Forwarded-For: 192.0.2.1\r\n\r\n};
	my $status = <$s> // q{};
	$status =~ s/^\S+\s+(\d+).*$/$1/s;
	my $loc = q{-};
	while (my $l = <$s>) { last if $l =~ /^\r?\n$/; $loc = $1 if $l =~ /^Location:\s*(\S+)/i; print qq{HDRINJ $p\n} if $l =~ /^Set-Cookie/i; }
	print qq{$p $status $loc\n};
	close $s;
}
`

// htaccessProbe is requestProbe for the .htaccess vhost on 8082: it prints
// "ht:<path> <status> <Location or ->". No single quotes either.
const htaccessProbe = `
use IO::Socket::INET;
my @paths = ("/old/a%3Fb", "/old/a/b%3Fc", "/old/a%3Fb?q=1", "/one/a%3Fb", "/old/x", "/old/a\\b%3Fc", "/old/%0d%0aSet-Cookie:x%3Fy", "/q%3Fd", "/sub", "/exact");
for my $p (@paths) {
	my $s;
	for (1..50) { $s = IO::Socket::INET->new(PeerAddr => q{127.0.0.1:8082}) and last; select(undef, undef, undef, 0.2); }
	die qq{httpd not up\n} unless $s;
	print $s qq{GET $p HTTP/1.0\r\nHost: example.com\r\n\r\n};
	my $status = <$s> // q{};
	$status =~ s/^\S+\s+(\d+).*$/$1/s;
	my $loc = q{-};
	while (my $l = <$s>) { last if $l =~ /^\r?\n$/; $loc = $1 if $l =~ /^Location:\s*(\S+)/i; print qq{HDRINJ ht:$p\n} if $l =~ /^Set-Cookie/i; }
	print qq{ht:$p $status $loc\n};
	close $s;
}
`

// waitForLastUpstreamLine polls up to 10s for the stub's log line of the last
// proxied probe (/api/x): the stub logs after it has answered, so the line can
// trail the probe's own output.
const waitForLastUpstreamLine = `i=0; while ! grep -q "GET /api/x " /tmp/up.log 2>/dev/null; do i=$((i+1)); [ $i -gt 100 ] && break; sleep 0.1; done`

// TestApacheRequests starts the generated vhost in a container with a stub
// Hatamoto (a second vhost that logs the request line and the forwarded
// headers) and sends raw requests: what httpd -t cannot show.
func TestApacheRequests(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker on PATH")
	}
	if testing.Short() {
		t.Skip("docker run skipped in -short mode")
	}
	for _, v := range []struct{ name, image string }{{"2.4.71", apacheDockerImage}, {"2.4.52", apacheMinDockerImage}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			if _, err := dockerRun(30*time.Second, "", "image", "inspect", v.image); err != nil {
				if out, err := dockerRun(120*time.Second, "", "pull", v.image); err != nil {
					t.Skipf("docker cannot provide %s: %v\n%s", v.image, err, out)
				}
			}
			apacheRequests(t, v.image)
		})
	}
}

// apacheRequests runs the request checks against the generated vhost on image.
func apacheRequests(t *testing.T, image string) {
	t.Helper()
	const root = "/srv/hm/si*te" // a glob character in the root
	in := sameHostInput()
	in.Root, in.Upstream = root, "127.0.0.1:8091"
	// A wildcard redirect over a proxied path: the proxy must win.
	in.Redirects = append(in.Redirects, Redirect{From: "/api/*", To: "/elsewhere/:splat", Status: 301})
	out, err := Generate(in)
	if err != nil {
		t.Fatal(err)
	}
	// The .htaccess the SFTP export writes, rendered by the generator.
	block, warns := staticexport.RenderHTAccessWith(
		[]staticexport.Line{{From: "/exact", To: "/x", Status: 301}},
		[]*redirect.Redirect{
			{SourcePath: "/old/**", TargetURL: "/new/$1", StatusCode: 308},
			{SourcePath: "/one/*", TargetURL: "/n1/$1", StatusCode: 308},
		},
		staticexport.HTAccessOptions{TrailingSlash: true})
	if len(warns) > 0 {
		t.Fatal(warns)
	}
	// The stub goes after the wrapper: its loopback rewrite only covers out.Apache.
	conf := apacheWrapper("/usr/local/apache2", "/usr/local/apache2/modules", "/tmp", out.Apache, 8080) +
		"User daemon\nGroup daemon\n<Directory />\n\tRequire all denied\n</Directory>\n" +
		"<IfModule !log_config_module>\nLoadModule log_config_module /usr/local/apache2/modules/mod_log_config.so\n</IfModule>\n" +
		"Listen 127.0.0.1:8091\n<VirtualHost 127.0.0.1:8091>\n\tDocumentRoot /tmp\n" +
		"\tCustomLog /tmp/up.log \"%r|XFH=%{X-Forwarded-Host}i|XFF=%{X-Forwarded-For}i\"\n</VirtualHost>\n" +
		"<IfModule !alias_module>\nLoadModule alias_module /usr/local/apache2/modules/mod_alias.so\n</IfModule>\n" +
		"Listen 127.0.0.1:8082\n<VirtualHost 127.0.0.1:8082>\n\tDocumentRoot /srv/ht\n\t<Directory /srv/ht>\n\t\tAllowOverride FileInfo\n\t\tOptions FollowSymLinks\n\t\tRequire all granted\n\t</Directory>\n</VirtualHost>\n"
	script := "mkdir -p /srv/ht/sub '/srv/ht/q?d' && echo x > /srv/ht/sub/index.html && echo x > '/srv/ht/q?d/index.html' && echo " +
		base64.StdEncoding.EncodeToString(block) + " | base64 -d > /srv/ht/.htaccess && " +
		"mkdir -p '" + root + "' && echo ok > '" + root + "/index.html' && mkdir -p '" + root + "/about' '" + root + "/media' && echo about > '" + root + "/about/index.html' && echo jpg > '" + root + "/media/a.jpg' && cat > /tmp/hm.conf && " +
		"httpd -f /tmp/hm.conf -k start && perl -e '" + requestProbe + "' && perl -e '" + htaccessProbe + "' && " + waitForLastUpstreamLine + " && echo '--- up.log' && cat /tmp/up.log; echo '--- error.log'; cat /tmp/error.log"

	// --rm does not survive a killed docker client, and a confined docker cannot
	// write a --cidfile: tag the container with a label unique to this run and
	// remove the ids that label resolves to.
	label := "hm-apache-request-test=" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strings.NewReplacer(":", "-", "/", "-", "@", "-").Replace(image)[:20]
	t.Cleanup(func() {
		ids, err := exec.Command("docker", "ps", "-aq", "--filter", "label="+label).Output()
		if err != nil {
			return
		}
		for _, id := range strings.Fields(string(ids)) {
			_ = exec.Command("docker", "rm", "-f", id).Run()
		}
	})
	res, err := dockerRun(90*time.Second, conf, "run", "--rm", "-i", "--label", label, "--network", "none",
		image, "sh", "-c", script)
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, res)
	}
	got := string(res)
	status, rest, ok := strings.Cut(got, "--- up.log\n")
	if !ok {
		t.Fatalf("no up.log in output:\n%s", got)
	}
	upLog, errLog, _ := strings.Cut(rest, "--- error.log\n")
	fail := func(format string, args ...any) {
		t.Helper()
		t.Errorf(format+"\n--- docker output:\n%s", append(args, got)...)
	}

	// Item 1: the raw path reaches Hatamoto, not %253F and not a 403.
	for _, want := range []string{"GET /media/a%3Fb%25c ", "GET /api/a%3Fb%25c?q=1 ", "GET /x%3Fy?hm_theme_preview=1 "} {
		if !strings.Contains(upLog, want) {
			fail("up.log lacks %q", want)
		}
	}
	// Item 2: a client-sent X-Forwarded-Host never arrives, X-Forwarded-For is appended to.
	lines := strings.Split(strings.TrimSpace(upLog), "\n")
	for _, l := range lines {
		if !strings.Contains(l, "|XFH=-|") {
			fail("up.log line carries X-Forwarded-Host: %q", l)
		}
		_, xff, _ := strings.Cut(l, "|XFF=")
		if !strings.HasPrefix(xff, "192.0.2.1, ") || strings.HasSuffix(xff, ", ") {
			fail("up.log line: X-Forwarded-For does not append the client address: %q", l)
		}
	}
	// Item 3: a wildcard redirect does not shadow a proxied path.
	if s := probeStatus(status, "/api/x"); s == "301" || s == "" {
		fail("/api/x status %q, want a proxied answer", s)
	}
	if !strings.Contains(upLog, "GET /api/x ") {
		fail("up.log lacks GET /api/x")
	}
	// Item 5: a root containing * is served as is.
	if s := probeStatus(status, "/"); s != "200" {
		fail("/ status %q, want 200", s)
	}
	// Routing: a directory index, a file on disk (no upstream hit), redirects, a proxied path.
	for path, want := range map[string]string{"/about": "200", "/media/a.jpg": "200", "/old-page": "301", "/promo": "302", "/docs/x": "308", "/x": "404"} {
		if s := probeStatus(status, path); s != want {
			fail("%s status %q, want %s", path, s, want)
		}
	}
	if strings.Contains(upLog, "GET /media/a.jpg ") {
		fail("up.log has GET /media/a.jpg: a file on disk must win over the proxy")
	}
	if !strings.Contains(upLog, "GET /admin/x ") {
		fail("up.log lacks GET /admin/x")
	}
	// Item 6: a doubled slash does not expose the hidden file.
	if s := probeStatus(status, "//_redirects"); s != "404" {
		fail("//_redirects status %q, want 404", s)
	}
	// Item 7 (#598): a capture with a decoded ? redirects (2.4.60+ answered 403, AH10508).
	for path, want := range map[string]string{"/docs/a%3Fb": "/help/a%3fb", "/docs/a/b%3Fc": "/help/a/b%3fc"} {
		if s, loc := probeStatus(status, path), strings.ToLower(probeLocation(status, path)); s != "308" || !strings.HasSuffix(loc, want) {
			fail("%s: status %q Location %q, want 308 ending %s", path, s, loc, want)
		}
	}
	// Item 8: dot segments and doubled slashes redirect to the clean path.
	for path, want := range map[string]string{"/a/../api/x": "/api/x", "/./api/x": "/api/x", "/%2e/api/x": "/api/x", "//api/x": "/api/x", "/api//x": "/api/x", "/api/a/./b": "/api/a/b"} {
		if s, loc := probeStatus(status, path), probeLocation(status, path); s != "308" || locationPath(loc) != want {
			fail("%s: status %q Location %q, want 308 to path %s", path, s, loc, want)
		}
	}
	// Item 8b: a backslash or an encoded CR/LF in a path never makes the Location
	// leave the site or split the header (int:escape must re-encode them). The
	// same on both versions: what redirects has an exact Location, the rest is refused.
	for path, want := range map[string]struct{ status, path string }{
		"/./\\evil.com":                {"308", "/%5cevil.com"},
		"/.%2e/%5Cevil.com":            {"400", ""}, // AH10244: Apache refuses .. above the root
		"/a/./%0d%0aSet-Cookie:x":      {"308", "/a/%0d%0aSet-Cookie:x"},
		"/docs/%0d%0aSet-Cookie:x%3Fy": {"404", ""}, // the capture class refuses controls
		"/docs/\\evil.com%3Fy":         {"404", ""}, // ... and a backslash
	} {
		loc := probeLocation(status, path)
		if s := probeStatus(status, path); s != want.status {
			fail("%s status %q, want %s", path, s, want.status)
		}
		switch {
		case want.path == "" && loc != "":
			fail("%s: Location %q, want none", path, loc)
		case want.path != "" && (!strings.HasPrefix(loc, "http://example.com/") || locationPath(loc) != want.path):
			fail("%s: Location %q, want path %s on the site", path, loc, want.path)
		}
		if strings.ContainsAny(loc, "\r\n\\") {
			fail("%s: Location %q holds a raw control character or backslash", path, loc)
		}
		if strings.Contains(status, "HDRINJ "+path+"\n") {
			fail("%s: the response carries an injected Set-Cookie header", path)
		}
	}
	// A raw # in the request target is refused by Apache itself; the # in the
	// dot-segment regex is defence in depth.
	if s := probeStatus(status, "/a/.#x"); s != "400" {
		fail("/a/.#x status %q, want 400", s)
	}
	// Item 9: Apache refuses encoded slashes (AllowEncodedSlashes Off) before any rule.
	for _, path := range []string{"/api/a%2Fb", "/x/%2f/y"} {
		if s := probeStatus(status, path); s != "404" {
			fail("%s status %q, want 404", path, s)
		}
	}
	if strings.Contains(upLog, "a%2Fb") || strings.Contains(upLog, "%2f/y") {
		fail("an encoded-slash request reached the upstream")
	}
	if !strings.Contains(upLog, "GET /search?q=x ") {
		fail("up.log lacks GET /search?q=x")
	}
	// Item 11 (#617): the generated .htaccess answers a decoded ? with the ?
	// re-encoded (2.4.60+ answered 403 for the plain rule, 2.4.52 split at the ?).
	for path, want := range map[string]struct{ status, path string }{
		"/old/a%3Fb":                  {"308", "/new/a%3fb"},
		"/old/a/b%3Fc":                {"308", "/new/a/b%3fc"},
		"/old/a%3Fb?q=1":              {"308", "/new/a%3fb?q=1"},
		"/one/a%3Fb":                  {"308", "/n1/a%3fb"},
		"/old/x":                      {"308", "/new/x"},
		"/old/a\\b%3Fc":               {"308", "/new/a%5cb%3fc"},
		"/old/%0d%0aSet-Cookie:x%3Fy": {"500", ""}, // AH02430: Apache refuses a CR/LF Location
		"/q%3Fd":                      {"301", "/q%3fd/"},
		"/sub":                        {"301", "/sub/"},
		"/exact":                      {"301", "/x"},
	} {
		key, loc := "ht:"+path, probeLocation(status, "ht:"+path)
		if s := probeStatus(status, key); s != want.status {
			fail("%s status %q, want %s", key, s, want.status)
		}
		switch {
		case want.path == "" && loc != "":
			fail("%s: Location %q, want none", key, loc)
		case want.path != "" && (!strings.HasPrefix(loc, "http://example.com:8082/") || locationPath(loc) != want.path):
			fail("%s: Location %q, want path %s on the site", key, loc, want.path)
		}
		if strings.Contains(status, "HDRINJ "+key+"\n") {
			fail("%s: the response carries an injected Set-Cookie header", key)
		}
	}
	// Item 10: no unsafe nocanon warning, no 403 for a decoded ?.
	for _, bad := range []string{"AH01136", "AH10508"} {
		if strings.Contains(errLog, bad) {
			fail("error.log has %s:\n%s", bad, errLog)
		}
	}
}

// locationPath is loc without its scheme and host: the path, query included.
func locationPath(loc string) string {
	_, rest, ok := strings.Cut(loc, "://")
	if !ok {
		return loc
	}
	_, p, _ := strings.Cut(rest, "/")
	return "/" + p
}

// probeStatus is the status the probe printed for path, "" when absent.
func probeStatus(output, path string) string {
	s, _, _ := strings.Cut(probeFields(output, path), " ")
	return s
}

// probeLocation is the Location the probe printed for path, "" when absent or none.
func probeLocation(output, path string) string {
	_, loc, _ := strings.Cut(probeFields(output, path), " ")
	if loc == "-" {
		return ""
	}
	return loc
}

// probeFields is "<status> <location>" of the first probe line for path.
func probeFields(output, path string) string {
	for _, l := range strings.Split(output, "\n") {
		if p, rest, ok := strings.Cut(strings.TrimSpace(l), " "); ok && p == path {
			return rest
		}
	}
	return ""
}
