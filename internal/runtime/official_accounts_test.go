package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeFakeTestJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	pld := base64.RawURLEncoding.EncodeToString(body)
	return hdr + "." + pld + ".sig"
}

func TestOfficialAccountsFourClientsCaptureSwitchUpdateDeleteAndEncryption(t *testing.T) {
	resetTestState(t)
	resetOfficialAccountsMemory()
	t.Cleanup(resetOfficialAccountsMemory)

	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	secured := withSecurity("127.0.0.1:0", buildMux())
	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// ---------- 1. Codex 双官方账号捕获与互切 ----------
	codexDir := filepath.Join(tmpHome, ".codex")
	_ = os.MkdirAll(codexDir, 0o700)
	codexTokA := "rt-codex-alpha-" + strings.Repeat("1", 12)
	codexTokB := "rt-codex-beta-" + strings.Repeat("2", 12)
	codexAuthA, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"id_token": makeFakeTestJWT(map[string]any{
				"email": "alpha@example.com",
				"sub":   "auth0|codex-a",
				"https://api.openai.com/auth": map[string]any{
					"chatgpt_plan_type": "plus",
				},
			}),
			"refresh_token": codexTokA,
		},
	})
	codexAuthB, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"id_token": makeFakeTestJWT(map[string]any{
				"email": "beta@example.com",
				"sub":   "auth0|codex-b",
				"https://api.openai.com/auth": map[string]any{
					"chatgpt_plan_type": "pro",
				},
			}),
			"refresh_token": codexTokB,
		},
	})
	_ = os.WriteFile(filepath.Join(codexDir, "auth.json"), codexAuthA, 0o600)
	// 先在 config.toml 模拟 OHLAO 代理配置，验证切号时无损剥离 model_provider = "ohlao"
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte("# keep-comment\nmodel_provider = \"ohlao\"\nmodel = \"gpt-5.4\"\n\n[model_providers.ohlao]\nbase_url = \"https://api.ohlaoai.com/v1\"\n"), 0o600)

	wCapCodexA := postJSON("/api/official-accounts/capture", map[string]any{"platform": "codex", "label": "Codex Alpha"})
	if wCapCodexA.Code != http.StatusOK {
		t.Fatalf("capture codex A failed: %d %s", wCapCodexA.Code, wCapCodexA.Body.String())
	}
	if strings.Contains(wCapCodexA.Body.String(), codexTokA) {
		t.Fatalf("capture response leaked refresh_token")
	}
	var capCodexAOut struct {
		OK    bool   `json:"ok"`
		ID    string `json:"id"`
		Email string `json:"email"`
		Plan  string `json:"plan"`
	}
	if err := json.Unmarshal(wCapCodexA.Body.Bytes(), &capCodexAOut); err != nil || !capCodexAOut.OK || capCodexAOut.Email != "alpha@example.com" || capCodexAOut.Plan != "Plus" {
		t.Fatalf("unexpected codex A capture: err=%v out=%+v", err, capCodexAOut)
	}

	// 导入第二个 Codex 官方号 B
	wImpCodexB := postJSON("/api/official-accounts/import", map[string]any{
		"platform": "codex",
		"label":    "Codex Beta",
		"payload":  string(codexAuthB),
	})
	if wImpCodexB.Code != http.StatusOK || strings.Contains(wImpCodexB.Body.String(), codexTokB) {
		t.Fatalf("import codex B failed or leaked: %d %s", wImpCodexB.Code, wImpCodexB.Body.String())
	}
	var impCodexBOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wImpCodexB.Body.Bytes(), &impCodexBOut)

	// 切换到 Codex B，检查 auth.json 变为 B 且 config.toml 剥离 model_provider = "ohlao"
	wSwB := postJSON("/api/official-accounts/switch", map[string]any{"platform": "codex", "id": impCodexBOut.ID})
	if wSwB.Code != http.StatusOK {
		t.Fatalf("switch codex B failed: %d %s", wSwB.Code, wSwB.Body.String())
	}
	gotCodexAuth, _ := os.ReadFile(filepath.Join(codexDir, "auth.json"))
	if !strings.Contains(string(gotCodexAuth), codexTokB) {
		t.Fatalf("expected codex auth.json switched to B, got %s", string(gotCodexAuth))
	}
	gotToml, _ := os.ReadFile(filepath.Join(codexDir, "config.toml"))
	if strings.Contains(string(gotToml), `model_provider = "ohlao"`) || !strings.Contains(string(gotToml), "# keep-comment") {
		t.Fatalf("expected ohlao provider stripped and comment preserved, got:\n%s", string(gotToml))
	}

	// 切回 Codex A
	if wSwA := postJSON("/api/official-accounts/switch", map[string]any{"platform": "codex", "id": capCodexAOut.ID}); wSwA.Code != http.StatusOK {
		t.Fatalf("switch back codex A failed: %d %s", wSwA.Code, wSwA.Body.String())
	}
	gotCodexAuth2, _ := os.ReadFile(filepath.Join(codexDir, "auth.json"))
	if !strings.Contains(string(gotCodexAuth2), codexTokA) {
		t.Fatalf("expected codex auth.json switched back to A")
	}

	// ---------- 2. Claude Code 捕获与切换（无损保留 ~/.claude.json 其他字段 + 剥离 OHLAO env） ----------
	claudeDir := filepath.Join(tmpHome, ".claude")
	_ = os.MkdirAll(claudeDir, 0o700)
	claudeTokA := "oat-claude-a-" + strings.Repeat("3", 12)
	_ = os.WriteFile(filepath.Join(claudeDir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"`+claudeTokA+`","subscriptionType":"max"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(tmpHome, ".claude.json"), []byte(`{"keepProjectField":true,"oauthAccount":{"emailAddress":"claude-a@example.com","accountUuid":"uuid-cl-a"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://api.ohlaoai.com","ANTHROPIC_AUTH_TOKEN":"sk-test-123456","USER_KEEP":"1"}}`), 0o600)

	wCapClaude := postJSON("/api/official-accounts/capture", map[string]any{"platform": "claude"})
	if wCapClaude.Code != http.StatusOK || strings.Contains(wCapClaude.Body.String(), claudeTokA) {
		t.Fatalf("capture claude failed or leaked: %d %s", wCapClaude.Code, wCapClaude.Body.String())
	}
	var capClaudeOut struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Plan  string `json:"plan"`
	}
	_ = json.Unmarshal(wCapClaude.Body.Bytes(), &capClaudeOut)
	if capClaudeOut.Email != "claude-a@example.com" || capClaudeOut.Plan != "Max" {
		t.Fatalf("unexpected claude capture meta: %+v", capClaudeOut)
	}
	// 篡改本地文件后切回捕获的 Claude 账号
	_ = os.WriteFile(filepath.Join(claudeDir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"other"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(tmpHome, ".claude.json"), []byte(`{"keepProjectField":true,"oauthAccount":{"emailAddress":"other@example.com"}}`), 0o600)
	if wSwCl := postJSON("/api/official-accounts/switch", map[string]any{"platform": "claude", "id": capClaudeOut.ID}); wSwCl.Code != http.StatusOK {
		t.Fatalf("switch claude failed: %d %s", wSwCl.Code, wSwCl.Body.String())
	}
	dotAfter, _ := os.ReadFile(filepath.Join(tmpHome, ".claude.json"))
	if !strings.Contains(string(dotAfter), `"keepProjectField": true`) || !strings.Contains(string(dotAfter), `"claude-a@example.com"`) {
		t.Fatalf("expected ~/.claude.json merged losslessly, got:\n%s", string(dotAfter))
	}
	setAfter, _ := os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	if strings.Contains(string(setAfter), "ANTHROPIC_BASE_URL") || !strings.Contains(string(setAfter), `"USER_KEEP": "1"`) {
		t.Fatalf("expected OHLAO env stripped & USER_KEEP preserved, got:\n%s", string(setAfter))
	}

	// ---------- 3. Gemini CLI 捕获与切换 ----------
	gemDir := filepath.Join(tmpHome, ".gemini")
	_ = os.MkdirAll(gemDir, 0o700)
	gemTokA := "ya29-gem-a-" + strings.Repeat("4", 12)
	_ = os.WriteFile(filepath.Join(gemDir, "oauth_creds.json"), []byte(`{"access_token":"`+gemTokA+`","refresh_token":"1//ref-gem-a"}`), 0o600)
	_ = os.WriteFile(filepath.Join(gemDir, "google_accounts.json"), []byte(`{"active":"gem-a@gmail.com"}`), 0o600)
	_ = os.WriteFile(filepath.Join(gemDir, "settings.json"), []byte(`{"security":{"auth":{"selectedType":"gemini-api-key"}}}`), 0o600)

	wCapGem := postJSON("/api/official-accounts/capture", map[string]any{"platform": "gemini"})
	if wCapGem.Code != http.StatusOK || strings.Contains(wCapGem.Body.String(), gemTokA) {
		t.Fatalf("capture gemini failed or leaked: %d %s", wCapGem.Code, wCapGem.Body.String())
	}
	var capGemOut struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	_ = json.Unmarshal(wCapGem.Body.Bytes(), &capGemOut)
	if capGemOut.Email != "gem-a@gmail.com" {
		t.Fatalf("unexpected gemini email: %+v", capGemOut)
	}
	if wSwGem := postJSON("/api/official-accounts/switch", map[string]any{"platform": "gemini", "id": capGemOut.ID}); wSwGem.Code != http.StatusOK {
		t.Fatalf("switch gemini failed: %d %s", wSwGem.Code, wSwGem.Body.String())
	}
	gemSetAfter, _ := os.ReadFile(filepath.Join(gemDir, "settings.json"))
	if !strings.Contains(string(gemSetAfter), `"oauth-personal"`) {
		t.Fatalf("expected gemini settings switched to oauth-personal, got:\n%s", string(gemSetAfter))
	}

	// ---------- 4. Antigravity 捕获与切换 ----------
	agDir := filepath.Join(tmpAppData, "Antigravity")
	agCLIDir := filepath.Join(gemDir, "antigravity-cli")
	_ = os.MkdirAll(agDir, 0o700)
	_ = os.MkdirAll(agCLIDir, 0o700)
	agTokA := "ag-oauth-secret-" + strings.Repeat("5", 12)
	_ = os.WriteFile(filepath.Join(agDir, "app_storage.json"), []byte(`{"agy.onboarding.lastLoginUsername":"ag-user@gmail.com"}`), 0o600)
	_ = os.WriteFile(filepath.Join(agCLIDir, "antigravity-oauth-token-unified"), []byte(agTokA), 0o600)

	wCapAG := postJSON("/api/official-accounts/capture", map[string]any{"platform": "antigravity"})
	if wCapAG.Code != http.StatusOK || strings.Contains(wCapAG.Body.String(), agTokA) {
		t.Fatalf("capture antigravity failed or leaked: %d %s", wCapAG.Code, wCapAG.Body.String())
	}
	var capAGOut struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	_ = json.Unmarshal(wCapAG.Body.Bytes(), &capAGOut)
	if capAGOut.Email != "ag-user@gmail.com" {
		t.Fatalf("unexpected antigravity email: %+v", capAGOut)
	}
	_ = os.WriteFile(filepath.Join(agCLIDir, "antigravity-oauth-token-unified"), []byte("other-tok"), 0o600)
	if wSwAG := postJSON("/api/official-accounts/switch", map[string]any{"platform": "antigravity", "id": capAGOut.ID}); wSwAG.Code != http.StatusOK {
		t.Fatalf("switch antigravity failed: %d %s", wSwAG.Code, wSwAG.Body.String())
	}
	agTokAfter, _ := os.ReadFile(filepath.Join(agCLIDir, "antigravity-oauth-token-unified"))
	if string(agTokAfter) != agTokA {
		t.Fatalf("expected antigravity token restored, got %q", string(agTokAfter))
	}

	// ---------- 5. 加密落盘校验（绝不明文存盘）+ 重读 + 修改备注 + 删除 ----------
	vaultBytes, err := os.ReadFile(officialAccountsVaultPath())
	if err != nil || len(vaultBytes) == 0 {
		t.Fatalf("expected official_accounts.enc written, err=%v", err)
	}
	for _, secret := range []string{codexTokA, codexTokB, claudeTokA, gemTokA, agTokA} {
		if strings.Contains(string(vaultBytes), secret) {
			t.Fatalf("official_accounts.enc leaked plaintext secret %q", secret)
		}
	}

	// 清空内存缓存后重读，确认持久化完整
	resetOfficialAccountsMemory()
	wList := httptest.NewRecorder()
	apiOfficialAccountsList(wList, httptest.NewRequest(http.MethodGet, "/api/official-accounts", nil))
	if wList.Code != http.StatusOK {
		t.Fatalf("GET /api/official-accounts failed: %d", wList.Code)
	}
	for _, secret := range []string{codexTokA, codexTokB, claudeTokA, gemTokA, agTokA} {
		if strings.Contains(wList.Body.String(), secret) {
			t.Fatalf("/api/official-accounts leaked plaintext secret")
		}
	}
	var listOut struct {
		OK       bool                          `json:"ok"`
		Accounts []officialAccountPublicView   `json:"accounts"`
		Live     map[string]officialLiveStatus `json:"live"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listOut); err != nil || !listOut.OK || len(listOut.Accounts) != 5 {
		t.Fatalf("expected 5 accounts after reload, got err=%v count=%d", err, len(listOut.Accounts))
	}

	// 校验 /api/state 也透出 officialAccounts 与 officialLive 且零明文
	wState := httptest.NewRecorder()
	apiState(wState, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if wState.Code != http.StatusOK || !strings.Contains(wState.Body.String(), `"officialAccounts"`) || !strings.Contains(wState.Body.String(), `"officialLive"`) {
		t.Fatalf("expected /api/state to include officialAccounts & officialLive")
	}
	if strings.Contains(wState.Body.String(), codexTokA) || strings.Contains(wState.Body.String(), agTokA) {
		t.Fatalf("/api/state leaked official token")
	}

	// 修改备注与删除
	if wUpd := postJSON("/api/official-accounts/update", map[string]any{"id": capCodexAOut.ID, "label": "主力 Plus"}); wUpd.Code != http.StatusOK || !strings.Contains(wUpd.Body.String(), "主力 Plus") {
		t.Fatalf("update official account failed: %d %s", wUpd.Code, wUpd.Body.String())
	}
	if wDel := postJSON("/api/official-accounts/delete", map[string]any{"id": impCodexBOut.ID}); wDel.Code != http.StatusOK {
		t.Fatalf("delete official account failed: %d %s", wDel.Code, wDel.Body.String())
	}
	if wDel404 := postJSON("/api/official-accounts/delete", map[string]any{"id": "non-existent"}); wDel404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting missing official account, got %d", wDel404.Code)
	}
}

func TestOfficialAccountsQuotaSyncFourClientsAndErrorsAndPersistence(t *testing.T) {
	resetTestState(t)
	resetOfficialAccountsMemory()
	t.Cleanup(resetOfficialAccountsMemory)

	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	codexSecret := "at-codex-live-" + strings.Repeat("a", 12)
	claudeSecret := "at-claude-live-" + strings.Repeat("b", 12)
	agSecret := "at-ag-live-" + strings.Repeat("c", 12)
	gemSecret := "at-gem-live-" + strings.Repeat("d", 12)
	expiredSecret := "at-expired-" + strings.Repeat("e", 12)
	rateLimitSecret := "at-ratelim-" + strings.Repeat("f", 12)

	// Mock 4 upstream endpoints
	muxUpstream := http.NewServeMux()
	muxUpstream.HandleFunc("/codex/usage", func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "Bearer "+expiredSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"expired ` + expiredSecret + `"}`))
			return
		}
		if auth == "Bearer "+rateLimitSecret {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"too many requests"}`))
			return
		}
		if auth != "Bearer "+codexSecret || r.Header.Get("ChatGPT-Account-Id") != "acct_codex_99" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"plan_type": "pro",
			"rate_limit": map[string]any{
				"allowed": true,
				"primary_window": map[string]any{
					"used_percent":         9.0,
					"limit_window_seconds": 18000,
					"reset_after_seconds":  7200,
				},
				"secondary_window": map[string]any{
					"used_percent":         26.0,
					"limit_window_seconds": 604800,
					"reset_after_seconds":  259200,
				},
			},
		})
	})
	muxUpstream.HandleFunc("/claude/usage", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+claudeSecret || r.Header.Get("anthropic-beta") != "oauth-2025-04-20" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"five_hour":        map[string]any{"utilization": 15.0, "resets_at": "2030-01-01T00:00:00Z"},
			"seven_day":        map[string]any{"utilization": 42.0, "resets_at": "2030-01-05T00:00:00Z"},
			"seven_day_sonnet": map[string]any{"utilization": 30.0, "resets_at": "2030-01-05T00:00:00Z"},
		})
	})
	muxUpstream.HandleFunc("/claude/profile", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+claudeSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"organization": map[string]any{
				"organization_type": "claude_max",
				"rate_limit_tier":   "default_claude_max_5x",
			},
		})
	})
	muxUpstream.HandleFunc("/ag/v1internal:loadCodeAssist", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+agSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cloudaicompanionProject": "proj-ag-1",
			"paidTier":                map[string]any{"name": "Google AI Ultra"},
		})
	})
	muxUpstream.HandleFunc("/ag/v1internal:fetchAvailableModels", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": map[string]any{
				"gemini-2.5-pro":      map[string]any{"quotaInfo": map[string]any{"remainingFraction": 0.85, "resetTime": "2030-01-01T00:00:00Z"}},
				"gemini-3-pro":        map[string]any{"quotaInfo": map[string]any{"remainingFraction": 0.62, "resetTime": "2030-01-01T00:00:00Z"}},
				"gemini-2.5-flash":    map[string]any{"quotaInfo": map[string]any{"remainingFraction": 0.94, "resetTime": "2030-01-01T00:00:00Z"}},
				"claude-sonnet-4-6":   map[string]any{"quotaInfo": map[string]any{"remainingFraction": 0.40, "resetTime": "2030-01-01T00:00:00Z"}},
			},
		})
	})
	muxUpstream.HandleFunc("/gem/v1internal:loadCodeAssist", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gemSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cloudaicompanionProject": "proj-gem-1",
			"currentTier":             map[string]any{"name": "Gemini Standard"},
		})
	})
	muxUpstream.HandleFunc("/gem/v1internal:retrieveUserQuota", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"buckets": []map[string]any{
				{"modelId": "gemini-2.5-pro", "remainingFraction": 0.77, "resetTime": "2030-01-01T00:00:00Z"},
				{"modelId": "gemini-2.5-flash", "remainingFraction": 0.98, "resetTime": "2030-01-01T00:00:00Z"},
			},
		})
	})

	srv := httptest.NewServer(muxUpstream)
	defer srv.Close()

	oldCodex, oldClaude, oldClaudeProf, oldAGDaily, oldAGProd, oldGem := officialCodexUsageURL, officialClaudeUsageURL, officialClaudeProfileURL, officialAGDailyCloudCodeURL, officialAGProdCloudCodeURL, officialGeminiCloudCodeURL
	officialCodexUsageURL = srv.URL + "/codex/usage"
	officialClaudeUsageURL = srv.URL + "/claude/usage"
	officialClaudeProfileURL = srv.URL + "/claude/profile"
	officialAGDailyCloudCodeURL = srv.URL + "/ag"
	officialAGProdCloudCodeURL = srv.URL + "/ag"
	officialGeminiCloudCodeURL = srv.URL + "/gem"
	t.Cleanup(func() {
		officialCodexUsageURL = oldCodex
		officialClaudeUsageURL = oldClaude
		officialClaudeProfileURL = oldClaudeProf
		officialAGDailyCloudCodeURL = oldAGDaily
		officialAGProdCloudCodeURL = oldAGProd
		officialGeminiCloudCodeURL = oldGem
	})

	// 准备 Antigravity 磁盘 JSON 凭据（不含 app_storage.json，验证 id_token_email 兜底提取）
	agCLIDir := filepath.Join(tmpHome, ".gemini", "antigravity-cli")
	_ = os.MkdirAll(agCLIDir, 0o700)
	_ = os.WriteFile(filepath.Join(agCLIDir, "antigravity-oauth-token-unified"), []byte(`{"auth_method":"oauth","id_token_email":"ag-fallback@gmail.com","token":{"access_token":"`+agSecret+`","token_type":"Bearer"}}`), 0o600)

	secured := withSecurity("127.0.0.1:0", buildMux())
	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 验证 GET /api/official-accounts 通过 withSecurity 返回 200（修复 P2-BE-V211-1）
	reqGet := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/official-accounts", nil)
	reqGet.Host = "127.0.0.1:0"
	reqGet.Header.Set("X-AG-Token", sessionToken)
	wGet := httptest.NewRecorder()
	secured.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("expected GET /api/official-accounts 200, got %d %s", wGet.Code, wGet.Body.String())
	}

	// 捕获 Antigravity（验证 id_token_email 兜底）
	wCapAG := postJSON("/api/official-accounts/capture", map[string]any{"platform": "antigravity"})
	if wCapAG.Code != http.StatusOK || !strings.Contains(wCapAG.Body.String(), "ag-fallback@gmail.com") {
		t.Fatalf("capture antigravity id_token_email fallback failed: %d %s", wCapAG.Code, wCapAG.Body.String())
	}

	// 导入 Codex（正常 + 过期 + 限流）、Claude、Gemini
	codexOKPayload, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"access_token": codexSecret,
			"account_id":   "acct_codex_99",
			"id_token":     makeFakeTestJWT(map[string]any{"email": "codex-ok@example.com", "sub": "sub-c-ok"}),
		},
	})
	codexExpPayload, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"access_token": expiredSecret,
			"id_token":     makeFakeTestJWT(map[string]any{"email": "codex-exp@example.com", "sub": "sub-c-exp"}),
		},
	})
	codexRLPayload, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"access_token": rateLimitSecret,
			"id_token":     makeFakeTestJWT(map[string]any{"email": "codex-rl@example.com", "sub": "sub-c-rl"}),
		},
	})
	if w := postJSON("/api/official-accounts/import", map[string]any{"platform": "codex", "payload": string(codexOKPayload)}); w.Code != http.StatusOK {
		t.Fatalf("import codex ok failed: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON("/api/official-accounts/import", map[string]any{"platform": "codex", "payload": string(codexExpPayload)}); w.Code != http.StatusOK {
		t.Fatalf("import codex exp failed: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON("/api/official-accounts/import", map[string]any{"platform": "codex", "payload": string(codexRLPayload)}); w.Code != http.StatusOK {
		t.Fatalf("import codex rl failed: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON("/api/official-accounts/import", map[string]any{
		"platform": "claude",
		"email":    "claude-ok@example.com",
		"payload":  `{"claudeAiOauth":{"accessToken":"` + claudeSecret + `","subscriptionType":"max"}}`,
	}); w.Code != http.StatusOK {
		t.Fatalf("import claude failed: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON("/api/official-accounts/import", map[string]any{
		"platform": "gemini",
		"email":    "gem-ok@gmail.com",
		"payload":  `{"access_token":"` + gemSecret + `"}`,
	}); w.Code != http.StatusOK {
		t.Fatalf("import gemini failed: %d %s", w.Code, w.Body.String())
	}

	// 全平台并发批量同步额度
	wSync := postJSON("/api/official-accounts/quota", map[string]any{})
	if wSync.Code != http.StatusOK {
		t.Fatalf("batch quota sync failed: %d %s", wSync.Code, wSync.Body.String())
	}
	for _, secret := range []string{codexSecret, claudeSecret, agSecret, gemSecret, expiredSecret, rateLimitSecret} {
		if strings.Contains(wSync.Body.String(), secret) {
			t.Fatalf("quota response leaked token %q", secret)
		}
	}
	var syncOut struct {
		OK       bool                        `json:"ok"`
		Synced   int                         `json:"synced"`
		Failed   int                         `json:"failed"`
		Accounts []officialAccountPublicView `json:"accounts"`
	}
	if err := json.Unmarshal(wSync.Body.Bytes(), &syncOut); err != nil || !syncOut.OK || syncOut.Synced != 4 || syncOut.Failed != 2 {
		t.Fatalf("expected synced=4 failed=2, got err=%v synced=%d failed=%d body=%s", err, syncOut.Synced, syncOut.Failed, wSync.Body.String())
	}

	byEmail := map[string]officialAccountPublicView{}
	for _, a := range syncOut.Accounts {
		byEmail[a.Email] = a
	}
	if q := byEmail["codex-ok@example.com"].Quota; q == nil || q.Status != "ok" || len(q.Buckets) != 2 || q.Buckets[0].RemainingPct != 91 || q.Buckets[1].RemainingPct != 74 || byEmail["codex-ok@example.com"].Plan != "Pro 20x" {
		t.Fatalf("unexpected codex-ok quota: %+v", byEmail["codex-ok@example.com"])
	}
	if q := byEmail["codex-exp@example.com"].Quota; q == nil || q.Status != "expired" {
		t.Fatalf("expected codex-exp status=expired, got %+v", q)
	}
	if q := byEmail["codex-rl@example.com"].Quota; q == nil || q.Status != "rate_limited" {
		t.Fatalf("expected codex-rl status=rate_limited, got %+v", q)
	}
	if q := byEmail["claude-ok@example.com"].Quota; q == nil || q.Status != "ok" || len(q.Buckets) != 3 || q.Buckets[0].RemainingPct != 85 {
		t.Fatalf("unexpected claude-ok quota: %+v", q)
	}
	if q := byEmail["ag-fallback@gmail.com"].Quota; q == nil || q.Status != "ok" || len(q.Buckets) != 3 || q.Buckets[0].RemainingPct != 62 || q.Buckets[1].RemainingPct != 94 || q.Buckets[2].RemainingPct != 40 || byEmail["ag-fallback@gmail.com"].Plan != "Google AI Ultra" {
		t.Fatalf("unexpected antigravity quota: %+v", byEmail["ag-fallback@gmail.com"])
	}
	if q := byEmail["gem-ok@gmail.com"].Quota; q == nil || q.Status != "ok" || len(q.Buckets) != 2 || q.Buckets[0].RemainingPct != 77 || q.Buckets[1].RemainingPct != 98 {
		t.Fatalf("unexpected gemini quota: %+v", q)
	}

	// 重启清内存后重读，确认额度已加密持久化
	resetOfficialAccountsMemory()
	viewsAfter, _ := collectOfficialAccountsPublicState()
	foundPersisted := false
	for _, a := range viewsAfter {
		if a.Email == "codex-ok@example.com" && a.Quota != nil && a.Quota.Status == "ok" && len(a.Quota.Buckets) == 2 {
			foundPersisted = true
		}
	}
	if !foundPersisted {
		t.Fatalf("expected quota snapshot persisted in official_accounts.enc across reload")
	}
}

func TestAntigravityQuotaUserAgent403DistinctionAndEmailMatch(t *testing.T) {
	resetTestState(t)
	resetOfficialAccountsMemory()
	t.Cleanup(resetOfficialAccountsMemory)

	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)

	validSecret := "ya29-ag-ua-valid-" + strings.Repeat("x", 12)
	forbiddenSecret := "ya29-ag-403-only-" + strings.Repeat("y", 12)
	expiredSecret := "ya29-ag-401-only-" + strings.Repeat("z", 12)

	var seenUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		if !strings.HasPrefix(seenUA, "antigravity/") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":403,"message":"missing antigravity user-agent"}}`))
			return
		}
		auth := r.Header.Get("Authorization")
		if auth == "Bearer "+forbiddenSecret {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":403,"message":"permission denied"}}`))
			return
		}
		if auth == "Bearer "+expiredSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":401,"message":"invalid credentials"}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "loadCodeAssist") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cloudaicompanionProject": "proj-ua-test",
				"currentTier":             map[string]any{"name": "Google AI Pro"},
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, "fetchAvailableModels") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": map[string]any{
					"gemini-2.5-pro": map[string]any{
						"quotaInfo": map[string]any{"remainingFraction": 1.0},
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	origPrimary, origDaily := officialAGProdCloudCodeURL, officialAGDailyCloudCodeURL
	officialAGProdCloudCodeURL = srv.URL
	officialAGDailyCloudCodeURL = srv.URL
	t.Cleanup(func() {
		officialAGProdCloudCodeURL = origPrimary
		officialAGDailyCloudCodeURL = origDaily
	})

	// 1. Valid token must send antigravity/* UA and succeed with 100% remaining (picking email-matched unified token over mismatched legacy token)
	recOK := officialAccountRecord{
		Platform: "antigravity",
		Email:    "ok@gmail.com",
		Files: map[string][]byte{
			"antigravity-oauth-token-unified": []byte(`{"id_token_email":"ok@gmail.com","token":{"access_token":"` + validSecret + `"}}`),
			"antigravity-oauth-token":         []byte(`{"id_token_email":"other@gmail.com","token":{"access_token":"` + expiredSecret + `"}}`),
		},
	}
	snapOK, _ := fetchAntigravityOfficialQuota(context.Background(), srv.Client(), recOK, time.Now())
	if snapOK == nil || snapOK.Status != "ok" || len(snapOK.Buckets) == 0 || snapOK.Buckets[0].RemainingPct != 100 {
		t.Fatalf("expected Antigravity quota ok with 100%%, got %+v (UA=%q)", snapOK, seenUA)
	}
	if !strings.HasPrefix(seenUA, "antigravity/") {
		t.Fatalf("expected antigravity/* User-Agent header, got %q", seenUA)
	}

	// 2. HTTP 403 must map to status="error" (NOT "expired")
	rec403 := officialAccountRecord{
		Platform: "antigravity",
		Email:    "forbid@gmail.com",
		Files:    map[string][]byte{"antigravity-oauth-token-unified": []byte(`{"token":{"access_token":"` + forbiddenSecret + `"}}`)},
	}
	snap403, _ := fetchAntigravityOfficialQuota(context.Background(), srv.Client(), rec403, time.Now())
	if snap403 == nil || snap403.Status != "error" {
		t.Fatalf("expected HTTP 403 -> status=error (not expired), got %+v", snap403)
	}

	// 3. HTTP 401 must map to status="expired"
	rec401 := officialAccountRecord{
		Platform: "antigravity",
		Email:    "exp@gmail.com",
		Files:    map[string][]byte{"antigravity-oauth-token-unified": []byte(`{"token":{"access_token":"` + expiredSecret + `"}}`)},
	}
	snap401, _ := fetchAntigravityOfficialQuota(context.Background(), srv.Client(), rec401, time.Now())
	if snap401 == nil || snap401.Status != "expired" {
		t.Fatalf("expected HTTP 401 -> status=expired, got %+v", snap401)
	}
}
