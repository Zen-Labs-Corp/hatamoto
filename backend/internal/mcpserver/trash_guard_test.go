package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/authz"
)

// TestNoMCPToolHardDeletesContent keeps deleted entries and media on the Trash path: no MCP
// tool may delete them, and when one is added it has to go through trash.Service.
func TestNoMCPToolHardDeletesContent(t *testing.T) {
	s := &Server{mcp: mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)}
	s.registerContent()
	s.registerInsight()
	s.registerBuilder()
	s.registerSEO()
	s.registerComments()
	if len(s.specs) == 0 {
		t.Fatal("no tools registered")
	}
	var deletes []string
	for _, spec := range s.specs {
		if spec.action == authz.ActionEntityDelete || spec.action == authz.ActionMediaDelete {
			t.Errorf("tool %q deletes content: an MCP delete tool for entries or media must move to Trash (trash.Service) and needs a Trash test", spec.name)
		}
		if spec.destructive && strings.HasSuffix(spec.name, "_delete") {
			deletes = append(deletes, spec.name)
		}
	}
	if want := []string{"redirects_delete"}; !slices.Equal(deletes, want) {
		t.Errorf("destructive delete tools = %v, want %v", deletes, want)
	}
}
