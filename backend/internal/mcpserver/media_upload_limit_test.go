package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/media"
)

type createOnlyRepo struct{ media.Repository }

func (createOnlyRepo) Create(context.Context, *media.Media) error { return nil }

func callMediaUpload(t *testing.T, size int) (*mcp.CallToolResult, string) {
	t.Helper()
	svc := media.NewService(createOnlyRepo{}, media.Config{UploadDir: t.TempDir(), MaxSizeMB: 1, MaxAVSizeMB: 300}, slog.Default())
	return callMediaUploadOn(t, svc, size)
}

func callMediaUploadOn(t *testing.T, svc *media.Service, size int) (*mcp.CallToolResult, string) {
	t.Helper()
	ts := newTestServer(t, []hmauth.APIKeyScope{hmauth.ScopeWriteMedia}, Deps{Media: svc})
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	sess, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearerRT{"good"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	data := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte{0}, size)...)
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "media_upload", Arguments: map[string]any{
		"filename": "a.mp3", "data_base64": base64.StdEncoding.EncodeToString(data), "folder": ""}})
	if err != nil {
		t.Fatal(err) // a request over the transport cap would fail here, not as a tool error
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].(*mcp.TextContent).Text
	}
	return res, text
}

func TestMCPMediaUploadRefusesOverGeneralLimit(t *testing.T) {
	res, text := callMediaUpload(t, 600<<10+(1<<20)) // 1.6 MiB: over the general 1 MB, far under the AV limit
	if !res.IsError || !strings.Contains(text, "limit 1 MB") || !strings.Contains(text, "REST") {
		t.Errorf("isError=%v %q, want a refusal naming limit 1 MB and the REST alternative", res.IsError, text)
	}
}

func TestMCPMediaUploadSmallAVAccepted(t *testing.T) {
	res, text := callMediaUpload(t, 100<<10)
	if res.IsError {
		t.Errorf("a small mp3 was refused: %q", text)
	}
}

// The per-call limit is the owner's value, below the host ceiling that sizes
// the transport.
func TestMCPMediaUploadRefusesOverEffectiveLimit(t *testing.T) {
	svc := media.NewService(createOnlyRepo{}, media.Config{UploadDir: t.TempDir(), MaxSizeMB: 5, MaxAVSizeMB: 300}, slog.Default())
	one := 1
	svc.SetLimitSource(func(context.Context) (media.Overrides, error) { return media.Overrides{DocMB: &one}, nil })
	res, text := callMediaUploadOn(t, svc, 2<<20)
	if !res.IsError || !strings.Contains(text, "limit 1 MB") {
		t.Errorf("isError=%v %q, want a refusal naming the effective limit 1 MB", res.IsError, text)
	}
}
