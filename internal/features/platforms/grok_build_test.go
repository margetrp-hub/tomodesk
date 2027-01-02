package platforms

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokBuildDetectApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("AG_GROK_BUILD_BIN", "")

	// Seed realistic ~/.grok/build-desktop/byok.json
	byok := filepath.Join(home, ".grok", "build-desktop", "byok.json")
	if err := os.MkdirAll(filepath.Dir(byok), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{"openAIKey":"","claudeKey":"","googleKey":"","useOpenAIKey":false,"useClaudeKey":false,"useGoogleKey":false,"openAIBaseUrl":null,"secretsImported":true,"clearedKeys":[]}`
	if err := os.WriteFile(byok, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if !detectGrokBuildInstalled() {
		t.Fatalf("expected Grok Build detected when ~/.grok/build-desktop/byok.json exists")
	}
	if cfg, _, _ := detectGrokBuildConfigured(); cfg {
		t.Fatalf("expected unconfigured before apply")
	}

	if err := applyGrokBuildPlatform("https://api.ohlaoai.com", "sk-test-grok-123"); err != nil {
		t.Fatalf("applyGrokBuildPlatform failed: %v", err)
	}
	cfg, hasBak, detail := detectGrokBuildConfigured()
	if !cfg || !hasBak || !strings.Contains(detail, "api.ohlaoai.com/v1") {
		t.Fatalf("unexpected configured state: cfg=%v bak=%v detail=%q", cfg, hasBak, detail)
	}

	raw, err := os.ReadFile(byok)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["secretsImported"] != true {
		t.Fatalf("unrelated key secretsImported was lost: %v", parsed)
	}
	if parsed["openAIBaseUrl"] != "https://api.ohlaoai.com/v1" || parsed["useOpenAIKey"] != true {
		t.Fatalf("unexpected patched byok.json: %v", parsed)
	}

	if err := restoreGrokBuildPlatform(); err != nil {
		t.Fatalf("restoreGrokBuildPlatform failed: %v", err)
	}
	if cfg2, _, _ := detectGrokBuildConfigured(); cfg2 {
		t.Fatalf("expected unconfigured after restore")
	}
}
