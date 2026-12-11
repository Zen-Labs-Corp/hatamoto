package pluginhost

import (
	"net/http/httptest"
	"testing"

	"hatamoto.dev/sdk"
)

// An admin route's Content-Disposition reaches the response (the bridge's
// download op reads it); a value with a control byte is dropped.
func TestAdminRouteKeepsContentDisposition(t *testing.T) {
	for name, tc := range map[string]struct {
		value string
		want  string
	}{
		"plain":      {`attachment; filename="export.csv"`, `attachment; filename="export.csv"`},
		"line break": {"attachment; filename=\"a.csv\"\r\nX-Evil: 1", ""},
		"nul byte":   {"attachment; filename=\"a\x00.csv\"", ""},
	} {
		g := &RouteRegistry{public: false}
		rec := httptest.NewRecorder()
		res := sdk.HTTPResponse{
			Headers: map[string]string{"Content-Type": "text/csv", "content-disposition": tc.value},
			Body:    "a,b\n",
		}
		g.writeRouteResponse(rec, httptest.NewRequest("GET", "/x", nil), res, sdk.Manifest{Name: "capa"}, false, false)
		if got := rec.Header().Get("Content-Disposition"); got != tc.want {
			t.Errorf("%s: Content-Disposition=%q, want %q", name, got, tc.want)
		}
	}
}
