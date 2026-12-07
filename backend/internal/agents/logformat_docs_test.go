package agents

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	docNginxJSON   = `log_format hatamoto_json escape=json '{"ts":"$time_iso8601","remote_addr":"$remote_addr","cf_connecting_ip":"$http_cf_connecting_ip","method":"$request_method","uri":"$request_uri","status":$status,"bytes":$body_bytes_sent,"user_agent":"$http_user_agent"}';`
	docApacheJSON  = `LogFormat "{\"ts\":\"%{%Y-%m-%dT%H:%M:%S%z}t\",\"remote_addr\":\"%a\",\"cf_connecting_ip\":\"%{CF-Connecting-IP}i\",\"method\":\"%m\",\"uri\":\"%U%q\",\"status\":%>s,\"bytes\":%B,\"user_agent\":\"%{User-agent}i\"}" hatamoto_json`
	docApacheComb  = `LogFormat "%a %l %u %t \"%r\" %>s %O \"%{Referer}i\" \"%{User-Agent}i\"" combined_remoteip`
	docApacheVhost = `LogFormat "%v:%p %h %l %u %t \"%r\" %>s %O \"%{Referer}i\" \"%{User-Agent}i\"" vhost_combined`
)

// docLine returns the first line of the access-log page that starts with prefix.
func docLine(t *testing.T, doc, prefix string) string {
	t.Helper()
	for _, l := range strings.Split(doc, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	t.Fatalf("no line starting with %q in the access-log page", prefix)
	return ""
}

// TestDocumentedLogFormatsParse keeps the log_format/LogFormat lines in
// docs/site/ai-seo/access-log-ingest.md equal to the shapes the parser reads.
func TestDocumentedLogFormatsParse(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/site/ai-seo/access-log-ingest.md")
	if err != nil {
		t.Fatalf("access-log page not readable (moved or renamed? update this path and the docs links): %v", err)
	}
	doc := string(raw)
	if want := strconv.Itoa(unparsedWarnAfter) + " lines read, " + strconv.Itoa(unparsedWarnAfter) + " skipped (no supported format); see access-log ingest docs"; !strings.Contains(doc, want) {
		t.Errorf("tailer warning not documented as %q", want)
	}
	for _, c := range []struct{ name, prefix, want string }{
		{"nginx json", "log_format hatamoto_json", docNginxJSON},
		{"apache json", `LogFormat "{`, docApacheJSON},
		{"apache combined %a", `LogFormat "%a`, docApacheComb},
		{"apache vhost_combined", `LogFormat "%v:%p`, docApacheVhost},
	} {
		if got := docLine(t, doc, c.prefix); got != c.want {
			t.Errorf("%s: doc line changed\n got %s\nwant %s", c.name, got, c.want)
		}
	}

	now := time.Date(2025, 10, 9, 21, 0, 0, 0, time.UTC)
	want := RawHit{At: time.Date(2025, 10, 9, 20, 1, 2, 0, time.UTC), UA: "GPTBot/1.2", IP: "20.171.206.1",
		Method: "GET", Path: "/media/a.png", Status: 200, Bytes: 4821, Source: "log"}

	nginx := strings.NewReplacer("$time_iso8601", "2025-10-09T22:01:02+02:00", "$remote_addr", "20.171.206.1",
		"$http_cf_connecting_ip", "", "$request_method", "GET", "$request_uri", "/media/a.png?w=1",
		"$status", "200", "$body_bytes_sent", "4821", "$http_user_agent", "GPTBot/1.2")
	apache := strings.NewReplacer("%{%Y-%m-%dT%H:%M:%S%z}t", "2025-10-09T22:01:02+0200", "%a", "20.171.206.1",
		"%{CF-Connecting-IP}i", "-", "%m", "GET", "%U", "/media/a.png", "%q", "?w=1",
		"%>s", "200", "%B", "4821", "%{User-agent}i", "GPTBot/1.2")
	// Rendering swaps the variables; the string quoting around them stays as documented.
	nginxLine := nginx.Replace(strings.TrimSuffix(strings.TrimPrefix(docNginxJSON, "log_format hatamoto_json escape=json '"), "';"))
	body := strings.TrimSuffix(strings.TrimPrefix(docApacheJSON, `LogFormat "`), `" hatamoto_json`)
	apacheLine := apache.Replace(strings.ReplaceAll(body, `\"`, `"`))
	combBody := strings.TrimSuffix(strings.TrimPrefix(docApacheComb, `LogFormat "`), `" combined_remoteip`)
	combLine := strings.NewReplacer("%a", "20.171.206.1", "%l", "-", "%u", "-", "%t", "[09/Oct/2025:22:01:02 +0200]",
		"%r", "GET /media/a.png?w=1 HTTP/1.1", "%>s", "200", "%O", "4821", "%{Referer}i", "-",
		"%{User-Agent}i", "GPTBot/1.2").Replace(strings.ReplaceAll(combBody, `\"`, `"`))
	vhostBody := strings.TrimSuffix(strings.TrimPrefix(docApacheVhost, `LogFormat "`), `" vhost_combined`)
	vhostLine := strings.NewReplacer("%v", "example.com", "%p", "443", "%h", "20.171.206.1", "%l", "-", "%u", "-",
		"%t", "[09/Oct/2025:22:01:02 +0200]", "%r", "GET /media/a.png?w=1 HTTP/1.1", "%>s", "200", "%O", "4821",
		"%{Referer}i", "-", "%{User-Agent}i", "GPTBot/1.2").Replace(strings.ReplaceAll(vhostBody, `\"`, `"`))

	for _, c := range []struct {
		name, line string
		kinds      lineKinds
	}{
		{"nginx json", nginxLine, kindProxyJSON},
		{"apache json", apacheLine, kindProxyJSON},
		{"apache combined %a", combLine, kindCombined},
		{"apache vhost_combined", vhostLine, kindCombined},
	} {
		got, ok := parseLineAt([]byte(c.line), c.kinds, now)
		if !ok || got != want {
			t.Errorf("%s: ok=%v line=%s\n got %+v\nwant %+v", c.name, ok, c.line, got, want)
		}
	}
}
