package accounts

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func encryptCockpitEnvelopeForTest(t *testing.T, key []byte, kind string, obj any) []byte {
	t.Helper()
	plain, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	nonce := []byte("123456789012")
	ct := gcm.Seal(nil, nonce, plain, nil)
	env, err := json.Marshal(map[string]any{
		"version":    1,
		"kind":       kind,
		"algorithm":  "AES-256-GCM",
		"key_id":     "local-secure-account-storage-v1",
		"nonce":      base64.StdEncoding.EncodeToString(nonce),
		"ciphertext": base64.StdEncoding.EncodeToString(ct),
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestExternalToolsScanAndImportCockpitAndAntigravityTools(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	appData := filepath.Join(tmp, "appdata")
	cockpitDir := filepath.Join(home, ".antigravity_cockpit")
	agToolsDir := filepath.Join(home, ".antigravity_tools")
	for _, d := range []string{
		filepath.Join(cockpitDir, "accounts"),
		filepath.Join(cockpitDir, "codex_accounts"),
		filepath.Join(cockpitDir, "gemini_accounts"),
		filepath.Join(agToolsDir, "accounts"),
		appData,
	} {
		_ = os.MkdirAll(d, 0o755)
	}

	aesKey := []byte("0123456789abcdef0123456789abcdef")
	_ = os.WriteFile(filepath.Join(cockpitDir, "secure-account-storage.key"), []byte(base64.StdEncoding.EncodeToString(aesKey)), 0o600)

	// 1. Cockpit encrypted Antigravity official account
	agEnv := encryptCockpitEnvelopeForTest(t, aesKey, "antigravity", map[string]any{
		"id":    "ag-1",
		"email": "alpha@gmail.com",
		"name":  "Alpha Pro",
		"token": map[string]any{
			"access_token":  "ya29.test-alpha",
			"refresh_token": "1//test-refresh-alpha",
			"expires_in":    3600,
		},
		"quota": map[string]any{"subscription_tier": "pro"},
	})
	_ = os.WriteFile(filepath.Join(cockpitDir, "accounts", "ag-1.json"), agEnv, 0o600)

	// 2. Cockpit encrypted Codex API key entry
	codexKeyEnv := encryptCockpitEnvelopeForTest(t, aesKey, "codex", map[string]any{
		"id":                "cx-key-1",
		"auth_mode":         "apikey",
		"account_name":      "MyRelay Codex",
		"api_base_url":      "https://relay.example.com/v1",
		"openai_api_key":    "sk-test-codex-secret-999",
		"api_wire_api":      "responses",
		"api_model_catalog": []string{"gpt-5.4"},
	})
	_ = os.WriteFile(filepath.Join(cockpitDir, "codex_accounts", "cx-key-1.json"), codexKeyEnv, 0o600)

	// 3. Cockpit plain Gemini official account
	gemPlain, _ := json.Marshal(map[string]any{
		"id":            "gem-1",
		"email":         "gem@gmail.com",
		"access_token":  "ya29.gem",
		"refresh_token": "1//gem-rt",
		"plan_name":     "free",
	})
	_ = os.WriteFile(filepath.Join(cockpitDir, "gemini_accounts", "gem-1.json"), gemPlain, 0o600)

	// 4. Antigravity Tools plain account (different email)
	agToolsPlain, _ := json.Marshal(map[string]any{
		"id":    "ag-2",
		"email": "beta@gmail.com",
		"token": map[string]any{
			"access_token":  "ya29.beta",
			"refresh_token": "1//beta-rt",
		},
		"quota": map[string]any{"subscription_tier": "ultra"},
	})
	_ = os.WriteFile(filepath.Join(agToolsDir, "accounts", "ag-2.json"), agToolsPlain, 0o600)

	var memSettings coresettings.Settings
	svc := NewService(&appctx.Host{
		AppName:    func() string { return "OHLAO-Test" },
		AppDataDir: func() string { return appData },
		HomeDir:    func() string { return home },
		EmitLog:    func(string, string) {},
		Protect: func(plain []byte) (string, error) {
			return base64.StdEncoding.EncodeToString(plain), nil
		},
		Unprotect: func(enc string) ([]byte, error) {
			return base64.StdEncoding.DecodeString(enc)
		},
		SettingsSnapshot: func() coresettings.Settings {
			return coresettings.CloneSettings(memSettings)
		},
		UpdateSettings: func(fn func(*coresettings.Settings)) {
			fn(&memSettings)
		},
		SaveSettings: func() {},
	}, Deps{})

	// Scan must discover all 4 items and leak zero secrets.
	recScan := httptest.NewRecorder()
	svc.HandleExternalToolsScan(recScan, httptest.NewRequest(http.MethodGet, "/api/accounts/external-tools", nil))
	if recScan.Code != http.StatusOK {
		t.Fatalf("scan status=%d body=%s", recScan.Code, recScan.Body.String())
	}
	if strings.Contains(recScan.Body.String(), "sk-test-codex-secret-999") || strings.Contains(recScan.Body.String(), "1//test-refresh-alpha") {
		t.Fatalf("scan response leaked secret token/key!")
	}
	var scanResp struct {
		OK         bool                     `json:"ok"`
		TotalFound int                      `json:"totalFound"`
		TotalNew   int                      `json:"totalNew"`
		Sources    []ExternalToolSourceView `json:"sources"`
	}
	if err := json.Unmarshal(recScan.Body.Bytes(), &scanResp); err != nil {
		t.Fatalf("decode scan: %v", err)
	}
	if !scanResp.OK || scanResp.TotalFound != 4 || scanResp.TotalNew != 4 {
		t.Fatalf("expected 4 discovered new items, got %+v", scanResp)
	}

	// Import all discovered items.
	recImp := httptest.NewRecorder()
	svc.HandleExternalToolsImport(recImp, httptest.NewRequest(http.MethodPost, "/api/accounts/external-tools/import", bytes.NewReader([]byte(`{}`))))
	if recImp.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", recImp.Code, recImp.Body.String())
	}
	var impResp struct {
		OK               bool `json:"ok"`
		ImportedOfficial int  `json:"importedOfficial"`
		ImportedKeys     int  `json:"importedKeys"`
		Skipped          int  `json:"skipped"`
		TotalNew         int  `json:"totalNew"`
	}
	_ = json.Unmarshal(recImp.Body.Bytes(), &impResp)
	if !impResp.OK || impResp.ImportedOfficial != 3 || impResp.ImportedKeys != 1 || impResp.TotalNew != 0 {
		t.Fatalf("unexpected import result: %+v", impResp)
	}
	if len(memSettings.Keys) != 1 || memSettings.Keys[0].Label != "MyRelay Codex" || memSettings.Keys[0].Model != "gpt-5.4" {
		t.Fatalf("unexpected imported key entry: %+v", memSettings.Keys)
	}

	// Re-importing must skip duplicates cleanly.
	recImp2 := httptest.NewRecorder()
	svc.HandleExternalToolsImport(recImp2, httptest.NewRequest(http.MethodPost, "/api/accounts/external-tools/import", bytes.NewReader([]byte(`{}`))))
	var impResp2 struct {
		ImportedOfficial int `json:"importedOfficial"`
		ImportedKeys     int `json:"importedKeys"`
		Skipped          int `json:"skipped"`
	}
	_ = json.Unmarshal(recImp2.Body.Bytes(), &impResp2)
	if impResp2.ImportedOfficial != 0 || impResp2.ImportedKeys != 0 || impResp2.Skipped != 4 {
		t.Fatalf("expected 4 skipped on duplicate import, got %+v", impResp2)
	}
}
