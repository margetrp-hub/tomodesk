package accounts

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func newTestAccountsService(t *testing.T, tmpHome string, mu *sync.Mutex, cfg *coresettings.Settings) *Service {
	t.Helper()
	dataDir := filepath.Join(tmpHome, "ohlao-data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	return NewService(&appctx.Host{
		AppDataDir: func() string { return dataDir },
		HomeDir:    func() string { return tmpHome },
		SettingsSnapshot: func() coresettings.Settings {
			mu.Lock()
			defer mu.Unlock()
			return coresettings.CloneSettings(*cfg)
		},
		UpdateSettings: func(fn func(*coresettings.Settings)) {
			mu.Lock()
			defer mu.Unlock()
			fn(cfg)
		},
		SaveSettings: func() {},
		Protect: func(plain []byte) (string, error) {
			return base64.StdEncoding.EncodeToString(plain), nil
		},
		Unprotect: func(enc string) ([]byte, error) {
			return base64.StdEncoding.DecodeString(enc)
		},
	}, Deps{})
}

func TestDeletedImportedOfficialAccountDoesNotReTriggerExternalReminder(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", filepath.Join(tmpHome, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmpHome, "AppData", "Local"))

	agAccountsDir := filepath.Join(tmpHome, ".antigravity_tools", "accounts")
	if err := os.MkdirAll(agAccountsDir, 0o755); err != nil {
		t.Fatalf("mkdir fake ag accounts: %v", err)
	}
	fakeAccountJSON := `{
		"id": "ag-ext-1",
		"email": "deleted-user@example.com",
		"name": "Deleted User",
		"token": {
			"access_token": "ya29.fake-access-token",
			"refresh_token": "1//fake-refresh-token",
			"email": "deleted-user@example.com"
		}
	}`
	if err := os.WriteFile(filepath.Join(agAccountsDir, "ag-ext-1.json"), []byte(fakeAccountJSON), 0o600); err != nil {
		t.Fatalf("write fake account: %v", err)
	}

	var mu sync.Mutex
	cfg := coresettings.Settings{}
	svc := newTestAccountsService(t, tmpHome, &mu, &cfg)

	// 1. Initial scan discovers 1 new external account.
	_, _, totalNew := svc.collectExternalToolsDiscovery()
	if totalNew != 1 {
		t.Fatalf("expected 1 new external account initially, got %d", totalNew)
	}

	// 2. Import the external account.
	impReq := httptest.NewRequest(http.MethodPost, "/api/accounts/external-tools/import", bytes.NewReader([]byte(`{}`)))
	impRec := httptest.NewRecorder()
	svc.HandleExternalToolsImport(impRec, impReq)
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed status=%d body=%s", impRec.Code, impRec.Body.String())
	}
	var impResp struct {
		OK               bool                        `json:"ok"`
		ImportedOfficial int                         `json:"importedOfficial"`
		TotalNew         int                         `json:"totalNew"`
		Accounts         []OfficialAccountPublicView `json:"accounts"`
	}
	if err := json.Unmarshal(impRec.Body.Bytes(), &impResp); err != nil {
		t.Fatalf("decode import resp: %v", err)
	}
	if impResp.ImportedOfficial != 1 || impResp.TotalNew != 0 || len(impResp.Accounts) != 1 {
		t.Fatalf("unexpected import response: %+v", impResp)
	}

	// 3. Delete the imported account inside OHLAO Assistant.
	delBody, _ := json.Marshal(map[string]string{"id": impResp.Accounts[0].ID})
	delReq := httptest.NewRequest(http.MethodPost, "/api/official-accounts/delete", bytes.NewReader(delBody))
	delRec := httptest.NewRecorder()
	svc.HandleOfficialAccountsDelete(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete failed status=%d body=%s", delRec.Code, delRec.Body.String())
	}

	// 4. Subsequent scan MUST report totalNew == 0 and mark item Dismissed == true.
	sourcesAfter, _, totalNewAfter := svc.collectExternalToolsDiscovery()
	if totalNewAfter != 0 {
		t.Fatalf("expected totalNew == 0 after deleting imported account, got %d", totalNewAfter)
	}
	if len(sourcesAfter) == 0 || len(sourcesAfter[0].Items) == 0 || !sourcesAfter[0].Items[0].Dismissed {
		t.Fatalf("expected item to be marked dismissed=true, got %+v", sourcesAfter)
	}

	// 5. Normal import (includeDismissed=false) MUST NOT resurrect the deleted account.
	reImpReq := httptest.NewRequest(http.MethodPost, "/api/accounts/external-tools/import", bytes.NewReader([]byte(`{}`)))
	reImpRec := httptest.NewRecorder()
	svc.HandleExternalToolsImport(reImpRec, reImpReq)
	var reImpResp struct {
		ImportedOfficial int `json:"importedOfficial"`
		Skipped          int `json:"skipped"`
	}
	_ = json.Unmarshal(reImpRec.Body.Bytes(), &reImpResp)
	if reImpResp.ImportedOfficial != 0 {
		t.Fatalf("deleted account was resurrected on normal import: %+v", reImpResp)
	}
}

func TestKeyExternalFingerprintsStoreNoPlaintextSecret(t *testing.T) {
	secret := "sk-super-secret-value-1234567890"
	fps := coresettings.KeyExternalFingerprints(secret, "https://api.example.com/")
	if len(fps) != 2 {
		t.Fatalf("expected 2 fingerprints, got %v", fps)
	}
	for _, fp := range fps {
		if strings.Contains(fp, "super-secret") || strings.Contains(fp, "1234567890") {
			t.Fatalf("fingerprint leaked raw key secret: %q", fp)
		}
	}
	dismissed := coresettings.AppendDismissedExternal(nil, fps...)
	if !coresettings.HasAnyDismissedExternal(dismissed, coresettings.KeyExternalFingerprints(secret, "https://api.example.com")...) {
		t.Fatalf("expected dismissed match for same key with normalized URL")
	}
	cleared := coresettings.RemoveDismissedExternal(dismissed, fps...)
	if coresettings.HasAnyDismissedExternal(cleared, fps...) {
		t.Fatalf("expected fingerprints to be cleared after RemoveDismissedExternal")
	}
}

func TestHandleExternalToolsDismissSilencesUnimportedItems(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", filepath.Join(tmpHome, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmpHome, "AppData", "Local"))

	agAccountsDir := filepath.Join(tmpHome, ".antigravity_tools", "accounts")
	if err := os.MkdirAll(agAccountsDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agAccountsDir, "ag-ext-2.json"), []byte(`{
		"id": "ag-ext-2",
		"email": "ignore-me@example.com",
		"token": {"access_token": "tok", "refresh_token": "ref", "email": "ignore-me@example.com"}
	}`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	var mu sync.Mutex
	cfg := coresettings.Settings{}
	svc := newTestAccountsService(t, tmpHome, &mu, &cfg)

	req := httptest.NewRequest(http.MethodPost, "/api/accounts/external-tools/dismiss", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	svc.HandleExternalToolsDismiss(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss failed status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK        bool `json:"ok"`
		Dismissed int  `json:"dismissed"`
		TotalNew  int  `json:"totalNew"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.OK || resp.Dismissed != 1 || resp.TotalNew != 0 {
		t.Fatalf("unexpected dismiss response: %+v", resp)
	}
}
