package addons

import (
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

func TestMCPClientValidationAndPaths(t *testing.T) {
	Configure(&appctx.Host{
		Version: func() string { return "1.3.0" },
	}, Deps{})
	if !IsValidMCPClientID("claude") || !IsValidMCPClientID("codex") || IsValidMCPClientID("invalid-xyz") {
		t.Fatal("unexpected IsValidMCPClientID results")
	}
	if len(MCPClientOrder) < 5 {
		t.Fatalf("expected >=5 MCP clients, got %d", len(MCPClientOrder))
	}
}
