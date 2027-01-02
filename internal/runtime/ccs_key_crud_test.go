package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCCSKeyCRUDAndPerKeyApplyAndModelsSSRF(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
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

	// 1. POST /api/key/add 拦截非法 SSRF baseUrl（回环、八进制 IPv4）
	for _, badURL := range []string{"https://127.0.0.1", "https://0177.0.0.1", "http://evil.example.com", "https://169.254.169.254"} {
		wBad := postJSON("/api/key/add", map[string]any{
			"key":     "sk-bad-" + strings.Repeat("1", 12),
			"label":   "bad-ssrf",
			"baseUrl": badURL,
		})
		if wBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for SSRF baseUrl %q, got %d body=%s", badURL, wBad.Code, wBad.Body.String())
		}
	}

	// 2. 添加官方默认 KEY（传入官方域名应归一化为空字符串，自动走官方优选）
	offKeySecret := "sk-off-" + strings.Repeat("a", 16)
	wOff := postJSON("/api/key/add", map[string]any{
		"key":           offKeySecret,
		"label":         "OHLAO 官方主力",
		"groupPlatform": "openai",
		"groupName":     "OpenAI 官方组",
		"baseUrl":       "https://api.ohlaoai.com",
		"model":         "gpt-5.4",
		"note":          "默认官方",
	})
	if wOff.Code != http.StatusOK {
		t.Fatalf("add official key failed: %d %s", wOff.Code, wOff.Body.String())
	}
	if strings.Contains(wOff.Body.String(), offKeySecret) {
		t.Fatalf("add response must never echo plaintext key: %s", wOff.Body.String())
	}
	var offOut struct {
		OK      bool   `json:"ok"`
		ID      string `json:"id"`
		BaseURL string `json:"baseUrl"`
		Model   string `json:"model"`
		Mask    string `json:"mask"`
	}
	if err := json.Unmarshal(wOff.Body.Bytes(), &offOut); err != nil || !offOut.OK || offOut.BaseURL != "" || offOut.Model != "gpt-5.4" || offOut.Mask == "" {
		t.Fatalf("unexpected official add response: err=%v out=%+v body=%s", err, offOut, wOff.Body.String())
	}

	// 3. 添加自定义公网 HTTPS 站点 KEY，仅保存在该 KEY 自身且不得污染全局 customSites，并绑定到 codex
	customSite := "https://ccs-relay.example.com"
	customKeySecret := "sk-cus-" + strings.Repeat("b", 16)
	wCus := postJSON("/api/key/add", map[string]any{
		"key":           customKeySecret,
		"label":         "自建 Codex 站",
		"groupPlatform": "openai",
		"groupName":     "自建组",
		"baseUrl":       customSite + "/",
		"model":         "gpt-5.4-codex",
		"protocol":      "responses",
		"claudeSlots":   map[string]string{"opus": "claude-opus-4-6", "sonnet": "claude-sonnet-4-6"},
		"note":          "自建专线",
		"bindPlatform":  "codex",
	})
	if wCus.Code != http.StatusOK {
		t.Fatalf("add custom key failed: %d %s", wCus.Code, wCus.Body.String())
	}
	if strings.Contains(wCus.Body.String(), customKeySecret) {
		t.Fatalf("add custom response must never echo plaintext key")
	}
	var cusOut struct {
		OK          bool              `json:"ok"`
		ID          string            `json:"id"`
		BaseURL     string            `json:"baseUrl"`
		Model       string            `json:"model"`
		Protocol    string            `json:"protocol"`
		ClaudeSlots map[string]string `json:"claudeSlots"`
		Note        string            `json:"note"`
	}
	if err := json.Unmarshal(wCus.Body.Bytes(), &cusOut); err != nil || !cusOut.OK || cusOut.BaseURL != customSite || cusOut.Model != "gpt-5.4-codex" || cusOut.Protocol != "responses" || cusOut.ClaudeSlots["opus"] != "claude-opus-4-6" || cusOut.Note != "自建专线" {
		t.Fatalf("unexpected custom add response: err=%v out=%+v body=%s", err, cusOut, wCus.Body.String())
	}

	// 验证 GET /api/state 透出非敏感字段且绝不透出明文密钥
	wState := httptest.NewRecorder()
	apiState(wState, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if wState.Code != http.StatusOK {
		t.Fatalf("GET /api/state failed: %d", wState.Code)
	}
	if strings.Contains(wState.Body.String(), customKeySecret) || strings.Contains(wState.Body.String(), offKeySecret) {
		t.Fatalf("/api/state must never contain plaintext keys")
	}
	var st struct {
		Version     string   `json:"version"`
		CustomSites []string `json:"customSites"`
		Keys        []struct {
			ID      string `json:"id"`
			BaseURL string `json:"baseUrl"`
			Model   string `json:"model"`
			Note    string `json:"note"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &st); err != nil || st.Version != version || len(st.Keys) != 2 {
		t.Fatalf("unexpected /api/state: err=%v st=%+v", err, st)
	}
	if len(st.CustomSites) != 0 {
		t.Fatalf("per-key baseUrl must not auto-pollute global customSites, got %+v", st.CustomSites)
	}

	// 4. POST /api/key/update：空 key 保持原密钥，改备注/模型/BaseURL；非法 baseUrl 返回 400
	wUpdBad := postJSON("/api/key/update", map[string]any{
		"id":      cusOut.ID,
		"baseUrl": "https://0177.0.0.1",
	})
	if wUpdBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid update baseUrl, got %d %s", wUpdBad.Code, wUpdBad.Body.String())
	}

	updatedSite := "https://ccs-relay-v2.example.com"
	wUpdKeep := postJSON("/api/key/update", map[string]any{
		"id":      cusOut.ID,
		"key":     "",
		"label":   "自建 Codex V2",
		"baseUrl": updatedSite,
		"model":   "o3-pro",
		"note":    "已升级节点",
	})
	if wUpdKeep.Code != http.StatusOK {
		t.Fatalf("update keep-key failed: %d %s", wUpdKeep.Code, wUpdKeep.Body.String())
	}
	if strings.Contains(wUpdKeep.Body.String(), customKeySecret) {
		t.Fatalf("update response must never echo plaintext key")
	}
	kAfterKeep, ok := findKeyByID(cusOut.ID)
	if !ok || kAfterKeep.Key != customKeySecret || kAfterKeep.BaseURL != updatedSite || kAfterKeep.Model != "o3-pro" || kAfterKeep.Label != "自建 Codex V2" {
		t.Fatalf("expected key preserved & fields updated, got ok=%v k=%+v", ok, kAfterKeep)
	}

	// 替换密钥生效且响应无明文
	replacedSecret := "sk-rep-" + strings.Repeat("c", 16)
	wUpdRep := postJSON("/api/key/update", map[string]any{
		"id":  cusOut.ID,
		"key": replacedSecret,
	})
	if wUpdRep.Code != http.StatusOK || strings.Contains(wUpdRep.Body.String(), replacedSecret) {
		t.Fatalf("update replace-key failed or leaked secret: code=%d body=%s", wUpdRep.Code, wUpdRep.Body.String())
	}
	kAfterRep, ok := findKeyByID(cusOut.ID)
	if !ok || kAfterRep.Key != replacedSecret {
		t.Fatalf("expected replaced secret stored, got ok=%v", ok)
	}

	// 验证 billingTarget(?keyId=...) 走该 KEY 专属的 BaseURL
	bReq := httptest.NewRequest(http.MethodGet, "/api/billing?keyId="+cusOut.ID, nil)
	bEP, bKey := billingTarget(bReq)
	if bEP != updatedSite || bKey != replacedSecret {
		t.Fatalf("expected billingTarget=(%q, replaced), got (%q, %q)", updatedSite, bEP, bKey)
	}

	// 5. POST /api/platform/apply 带 keyId 一步切换并写入该 KEY 专属 BaseURL 和 Model 到 Codex config.toml
	wApply := postJSON("/api/platform/apply", map[string]any{
		"platform": "codex",
		"keyId":    cusOut.ID,
	})
	if wApply.Code != http.StatusOK {
		t.Fatalf("apply with keyId failed: %d %s", wApply.Code, wApply.Body.String())
	}
	codexTomlPath := filepath.Join(tmpHome, ".codex", "config.toml")
	var tomlRaw string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(codexTomlPath); err == nil && strings.Contains(string(b), updatedSite) {
			tomlRaw = string(b)
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !strings.Contains(tomlRaw, `base_url = "`+updatedSite+`/v1"`) || !strings.Contains(tomlRaw, `model = "o3-pro"`) {
		t.Fatalf("expected Codex config.toml to contain per-key base_url=%s/v1 and model=o3-pro, got:\n%s", updatedSite, tomlRaw)
	}

	// 6. POST /api/platform/models 拦截非法 SSRF baseUrl 返回 400
	for _, badURL := range []string{"https://127.0.0.1", "https://0177.0.0.1", "https://169.254.169.254", "http://10.0.0.1"} {
		wModBad := postJSON("/api/platform/models", map[string]any{
			"platform": "codex",
			"key":      replacedSecret,
			"baseUrl":  badURL,
		})
		if wModBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for /api/platform/models SSRF baseUrl %q, got %d body=%s", badURL, wModBad.Code, wModBad.Body.String())
		}
	}
}
