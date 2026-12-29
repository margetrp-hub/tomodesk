package addons

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestMCPToggleOffPersistsAndRestoresServer(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	codexHome := filepath.Join(tmp, "codex")
	appData := filepath.Join(tmp, "appdata")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(codexHome, 0o755)
	_ = os.MkdirAll(appData, 0o755)

	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", codexHome)

	Configure(&appctx.Host{
		Version:    func() string { return "26.1229.2" },
		AppName:    func() string { return "OHLAO-Test" },
		AppDataDir: func() string { return appData },
		EmitLog:    func(string, string) {},
		Protect: func(plain []byte) (string, error) {
			return base64.StdEncoding.EncodeToString(plain), nil
		},
		Unprotect: func(enc string) ([]byte, error) {
			return base64.StdEncoding.DecodeString(enc)
		},
	}, Deps{})

	// 1. Seed a custom MCP server directly in Claude & Codex configs (simulating user-installed MCP).
	spec := MCPServerSpec{
		Name:      "ohlao-craft-ui",
		Transport: "stdio",
		Command:   "node",
		Args:      []string{"/opt/craft-ui/mcp.mjs"},
		Env: map[string]string{
			"CRAFT_MODE": "strict",
			"API_TOKEN":  "secret-token-123",
		},
		Enabled: true,
	}
	if err := WriteClientMCPServer("claude", spec); err != nil {
		t.Fatalf("write claude mcp: %v", err)
	}
	if err := WriteClientMCPServer("codex", spec); err != nil {
		t.Fatalf("write codex mcp: %v", err)
	}

	// 2. Toggle OFF across all clients via master toggle.
	body, _ := json.Marshal(map[string]any{
		"name":    "ohlao-craft-ui",
		"clients": []string{"claude", "codex"},
		"enabled": false,
	})
	rec := httptest.NewRecorder()
	HandleMCPToggle(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/toggle", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle off status=%d body=%s", rec.Code, rec.Body.String())
	}

	var offResp struct {
		OK      bool                  `json:"ok"`
		Servers []MCPServerPublicView `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &offResp); err != nil {
		t.Fatalf("decode off resp: %v", err)
	}
	var found *MCPServerPublicView
	for i := range offResp.Servers {
		if offResp.Servers[i].Name == "ohlao-craft-ui" {
			found = &offResp.Servers[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected ohlao-craft-ui to remain visible after toggle off, got %+v", offResp.Servers)
	}
	if found.AnyEnabled {
		t.Fatalf("expected AnyEnabled=false after toggle off")
	}
	if len(found.LastEnabledClients) != 2 || found.LastEnabledClients[0] != "claude" || found.LastEnabledClients[1] != "codex" {
		t.Fatalf("expected LastEnabledClients=[claude codex], got %v", found.LastEnabledClients)
	}
	if _, stillInClaude := ReadClientMCPServers("claude")["ohlao-craft-ui"]; stillInClaude {
		t.Fatalf("expected ohlao-craft-ui removed from claude config while disabled")
	}

	// 3. Verify registry file does NOT contain plaintext secret token.
	regBytes, err := os.ReadFile(filepath.Join(appData, mcpRegistryFileName))
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	if bytes.Contains(regBytes, []byte("secret-token-123")) {
		t.Fatalf("registry file leaked plaintext secret env var")
	}

	// 4. Master toggle back ON (omitting clients) restores both claude & codex with original command/args/env.
	onBody, _ := json.Marshal(map[string]any{
		"name":    "ohlao-craft-ui",
		"enabled": true,
	})
	recOn := httptest.NewRecorder()
	HandleMCPToggle(recOn, httptest.NewRequest(http.MethodPost, "/api/mcp/toggle", bytes.NewReader(onBody)))
	if recOn.Code != http.StatusOK {
		t.Fatalf("toggle on status=%d body=%s", recOn.Code, recOn.Body.String())
	}
	restoredClaude, ok := ReadClientMCPServers("claude")["ohlao-craft-ui"]
	if !ok || restoredClaude.Command != "node" || len(restoredClaude.Args) != 1 || restoredClaude.Env["API_TOKEN"] != "secret-token-123" {
		t.Fatalf("expected claude MCP restored with env, got %+v (ok=%v)", restoredClaude, ok)
	}
	if _, okCodex := ReadClientMCPServers("codex")["ohlao-craft-ui"]; !okCodex {
		t.Fatalf("expected codex MCP restored on master toggle on")
	}

	// 5. Explicit delete removes from both client configs AND registry.
	delBody, _ := json.Marshal(map[string]any{"name": "ohlao-craft-ui"})
	recDel := httptest.NewRecorder()
	HandleMCPDelete(recDel, httptest.NewRequest(http.MethodPost, "/api/mcp/delete", bytes.NewReader(delBody)))
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", recDel.Code, recDel.Body.String())
	}
	var delResp struct {
		Servers []MCPServerPublicView `json:"servers"`
	}
	_ = json.Unmarshal(recDel.Body.Bytes(), &delResp)
	for _, s := range delResp.Servers {
		if s.Name == "ohlao-craft-ui" {
			t.Fatalf("expected ohlao-craft-ui gone after explicit delete")
		}
	}
}
