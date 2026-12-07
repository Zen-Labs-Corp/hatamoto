package agents

import (
	"testing"
	"time"
)

func TestParseLineStage(t *testing.T) {
	now := time.Date(2025, 10, 10, 0, 0, 0, 0, time.UTC)
	const mediaOK = `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`
	cases := []struct {
		name  string
		line  string
		kinds lineKinds
		want  lineStage
	}{
		{"empty", "", LogFormatAuto.kinds(), lineBlank},
		{"spaces", "   ", LogFormatAuto.kinds(), lineBlank},
		{"garbage", `this is not an access log line`, LogFormatAuto.kinds(), lineUnparsed},
		{"apache common", `198.51.100.2 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 10`, LogFormatAuto.kinds(), lineUnparsed},
		{"combined under caddy kinds", mediaOK, LogFormatCaddy.kinds(), lineUnparsed},
		{"page is filtered", `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /about HTTP/1.1" 200 1 "-" "UA"`, LogFormatAuto.kinds(), lineFiltered},
		{"old media is filtered", `198.51.100.1 - - [01/Sep/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`, LogFormatAuto.kinds(), lineFiltered},
		{"empty UA is filtered", `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" ""`, LogFormatAuto.kinds(), lineFiltered},
		{"media kept", mediaOK, LogFormatAuto.kinds(), lineKept},
		{"caddy json page is filtered", `{"request":{"uri":"/about","remote_ip":"198.51.100.1","headers":{"User-Agent":["UA"]}},"status":200}`, LogFormatCaddy.kinds(), lineFiltered},
		{"broken json", `{not json`, LogFormatAuto.kinds(), lineUnparsed},
	}
	for _, c := range cases {
		h, st := parseLineStage([]byte(c.line), c.kinds, now)
		if st != c.want {
			t.Errorf("%s: stage = %d, want %d", c.name, st, c.want)
		}
		h2, ok := parseLineAt([]byte(c.line), c.kinds, now)
		if ok != (st == lineKept) || h2 != h {
			t.Errorf("%s: parseLineAt ok=%v hit=%+v disagrees with stage %d hit=%+v", c.name, ok, h2, st, h)
		}
	}
}
