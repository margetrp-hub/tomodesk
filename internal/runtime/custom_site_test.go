package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestValidateCustomSub2APISiteURLSSRFAndNormalization(t *testing.T) {
	validCases := []struct {
		in   string
		want string
	}{
		{"https://sub.example.com", "https://sub.example.com"},
		{"https://SUB.Example.COM/", "https://sub.example.com"},
		{"https://sub.example.com:443", "https://sub.example.com"},
		{"https://sub.example.com:8443/", "https://sub.example.com:8443"},
		{"https://sub.xn--fiqs8s", "https://sub.xn--fiqs8s"},
		{"https://1.1.1.1", "https://1.1.1.1"},
	}
	for _, tc := range validCases {
		got, err := validateCustomSub2APISiteURL(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("validateCustomSub2APISiteURL(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	invalidCases := []string{
		"",
		"http://sub.example.com",
		"https://localhost",
		"https://api.localhost",
		"https://router.local",
		"https://svc.internal",
		"https://box.lan",
		"https://127.0.0.1",
		"https://10.0.0.1",
		"https://172.16.0.5",
		"https://192.168.1.1",
		"https://169.254.169.254",
		"https://100.64.0.1",
		"https://0.0.0.0",
		"https://[::1]",
		"https://[fe80::1]",
		"https://[fc00::1]",
		"https://user:pass@sub.example.com",
		"https://sub.example.com/v1",
		"https://sub.example.com?foo=bar",
		"https://sub.example.com#hash",
		"https://singlelabel",
		"https://bad_host.example.com",
		"https://sub.example.com:99999",
		// 八进制 / 十六进制 / 缩写 IPv4 SSRF 绕过向量
		"https://0177.0.0.1",
		"https://0x7f.0.0.1",
		"https://127.1",
		"https://0177.1",
		"https://10.0.1",
		"https://0xa9.0xfe.0xa9.0xfe",
	}
	for _, raw := range invalidCases {
		if got, err := validateCustomSub2APISiteURL(raw); err == nil {
			t.Errorf("validateCustomSub2APISiteURL(%q) unexpectedly allowed -> %q", raw, got)
		}
	}
}

func TestAPISitesCustomLifecycleAndAccountHubIntegration(t *testing.T) {
	applyVendorEditionForTest(t)
	resetTestState(t)
	secured := withSecurity("127.0.0.1:0", buildMux())

	postCustom := func(payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/sites/custom", bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	customURL := "https://my-sub2api.example.com"

	// 1. 未登记前 validateAccountSiteURL 必须严格拒绝（防 SSRF / 未授权跳转）
	if _, err := validateAccountSiteURL(customURL); err == nil {
		t.Fatalf("unregistered custom site must be rejected by validateAccountSiteURL")
	}

	// 2. 非法 SSRF 地址通过 /api/sites/custom 添加应返回 400
	if wBad := postCustom(map[string]any{"action": "add", "url": "https://169.254.169.254"}); wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF metadata IP, got %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 3. 添加合法自定义站点并 pin=true
	wAdd := postCustom(map[string]any{"action": "add", "url": customURL + "/", "pin": true})
	if wAdd.Code != http.StatusOK {
		t.Fatalf("add custom site failed: code=%d body=%s", wAdd.Code, wAdd.Body.String())
	}
	var addResp struct {
		OK           bool     `json:"ok"`
		URL          string   `json:"url"`
		CustomSites  []string `json:"customSites"`
		AllowedSites []string `json:"allowedSites"`
		Endpoints    []string `json:"endpoints"`
		RegisterURLs []string `json:"registerUrls"`
	}
	if err := json.Unmarshal(wAdd.Body.Bytes(), &addResp); err != nil || !addResp.OK || addResp.URL != customURL {
		t.Fatalf("unexpected add response: err=%v body=%s", err, wAdd.Body.String())
	}
	if !slices.Contains(addResp.CustomSites, customURL) || !slices.Contains(addResp.AllowedSites, customURL) {
		t.Fatalf("expected custom site in customSites & allowedSites: %+v", addResp)
	}

	// 已登记后 validateAccountSiteURL 与 isAllowedOpenHTTPSHost 均放行
	if norm, err := validateAccountSiteURL(customURL); err != nil || norm != customURL {
		t.Fatalf("expected registered custom site allowed by validateAccountSiteURL, got (%q, %v)", norm, err)
	}
	if !isAllowedOpenHTTPSHost("my-sub2api.example.com") {
		t.Fatalf("expected registered custom site allowed by isAllowedOpenHTTPSHost")
	}
	// 但未登记的其他陌生站点依然 100% 拒绝！
	if _, err := validateAccountSiteURL("https://evil.example.org"); err == nil {
		t.Fatalf("unregistered stranger site evil.example.org must still be rejected")
	}

	// 验证 /api/state 透出 customSites / allowedSites / officialSites / workshopUrl / accountGroups
	wState := httptest.NewRecorder()
	apiState(wState, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if wState.Code != http.StatusOK {
		t.Fatalf("GET /api/state failed: %d", wState.Code)
	}
	var st struct {
		Version       string             `json:"version"`
		CustomSites   []string           `json:"customSites"`
		AllowedSites  []string           `json:"allowedSites"`
		OfficialSites []string           `json:"officialSites"`
		WorkshopURL   string             `json:"workshopUrl"`
		AccountGroups []accountGroupItem `json:"accountGroups"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Version != version || !slices.Contains(st.CustomSites, customURL) || !slices.Contains(st.AllowedSites, customURL) || len(st.OfficialSites) == 0 || !strings.HasPrefix(st.WorkshopURL, "https://") || st.AccountGroups == nil {
		t.Fatalf("unexpected /api/state custom site fields: %+v", st)
	}

	// 4. 移除自定义站点后，validateAccountSiteURL 必须重新拒绝，且 Pin 自动清除
	wRem := postCustom(map[string]any{"action": "remove", "url": customURL})
	if wRem.Code != http.StatusOK {
		t.Fatalf("remove custom site failed: code=%d body=%s", wRem.Code, wRem.Body.String())
	}
	if _, err := validateAccountSiteURL(customURL); err == nil {
		t.Fatalf("removed custom site must be rejected again by validateAccountSiteURL")
	}
	if slices.Contains(allowedAccountSitesCopy(), customURL) {
		t.Fatalf("removed custom site must not appear in allowedAccountSitesCopy")
	}
	setMu.Lock()
	pinnedEP := cfg.PinnedEndpoint
	setMu.Unlock()
	if pinnedEP == customURL {
		t.Fatalf("expected pinnedEndpoint cleared after removing custom site")
	}

	// 5. 官方 OHLAO 供应商严格不可删除：remove https://ohlaoai.com 与 https://api.ohlaoai.com 均返回 400
	for _, offURL := range []string{"https://ohlaoai.com", "https://api.ohlaoai.com", "https://cn.ohlaoai.com/"} {
		wDelOff := postCustom(map[string]any{"action": "remove", "url": offURL})
		if wDelOff.Code != http.StatusBadRequest || !strings.Contains(wDelOff.Body.String(), "不可删除") {
			t.Fatalf("expected 400 不可删除 for official site %s, got code=%d body=%s", offURL, wDelOff.Code, wDelOff.Body.String())
		}
	}
	// 官方节点依然完整存在
	if !slices.Contains(allowedAccountSitesCopy(), "https://ohlaoai.com") {
		t.Fatalf("expected official site https://ohlaoai.com intact after rejected remove")
	}

	// 6. 从自定义站点通过 action=use 切回官方默认，清空 PinnedEndpoint 且不把官方站塞进 customSites
	if wAdd2 := postCustom(map[string]any{"action": "add", "url": customURL, "pin": true}); wAdd2.Code != http.StatusOK {
		t.Fatalf("re-add custom site failed: %d %s", wAdd2.Code, wAdd2.Body.String())
	}
	wUseOff := postCustom(map[string]any{"action": "use", "url": "https://ohlaoai.com", "pin": false})
	if wUseOff.Code != http.StatusOK {
		t.Fatalf("switch back to official failed: code=%d body=%s", wUseOff.Code, wUseOff.Body.String())
	}
	setMu.Lock()
	gotPinnedAfterUse := cfg.PinnedEndpoint
	gotCustomAfterUse := append([]string(nil), cfg.CustomSites...)
	gotEPAfterUse := cfg.Endpoint
	setMu.Unlock()
	if gotPinnedAfterUse != "" {
		t.Fatalf("expected PinnedEndpoint cleared after switching back to official, got %q", gotPinnedAfterUse)
	}
	if !isOfficialOhlaoNodeURL(gotEPAfterUse) {
		t.Fatalf("expected Endpoint switched back to official ohlaoai.com, got %q", gotEPAfterUse)
	}
	if slices.Contains(gotCustomAfterUse, "https://ohlaoai.com") {
		t.Fatalf("official site must never be added into customSites: %+v", gotCustomAfterUse)
	}

	// 7. 官方直连模型厂商 API 地址（如 api.openai.com / api.anthropic.com）禁止登记为全局中转站点
	for _, directURL := range []string{"https://api.openai.com", "https://api.anthropic.com", "https://generativelanguage.googleapis.com"} {
		wDirect := postCustom(map[string]any{"action": "add", "url": directURL})
		if wDirect.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting non-relay upstream %s, got code=%d body=%s", directURL, wDirect.Code, wDirect.Body.String())
		}
	}
}

func TestAPIKeyUpdateInPlace(t *testing.T) {
	resetTestState(t)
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

	fakeKey := "sk-upd-" + strings.Repeat("a", 16)
	wAdd := postJSON("/api/key/add", map[string]any{
		"key":           fakeKey,
		"label":         "旧备注",
		"groupPlatform": "openai",
		"groupName":     "OpenAI 组",
	})
	if wAdd.Code != http.StatusOK {
		t.Fatalf("add key failed: %d %s", wAdd.Code, wAdd.Body.String())
	}
	var addOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wAdd.Body.Bytes(), &addOut)
	if addOut.ID == "" {
		t.Fatalf("missing key id: %s", wAdd.Body.String())
	}

	// 原地修改备注与分组
	wUpd := postJSON("/api/key/update", map[string]any{
		"id":            addOut.ID,
		"label":         "新备注-Claude",
		"groupPlatform": "anthropic",
		"groupName":     "Anthropic 主力",
	})
	if wUpd.Code != http.StatusOK {
		t.Fatalf("update key failed: %d %s", wUpd.Code, wUpd.Body.String())
	}
	var updOut struct {
		OK            bool   `json:"ok"`
		ID            string `json:"id"`
		Label         string `json:"label"`
		GroupPlatform string `json:"groupPlatform"`
		GroupName     string `json:"groupName"`
	}
	if err := json.Unmarshal(wUpd.Body.Bytes(), &updOut); err != nil || !updOut.OK || updOut.Label != "新备注-Claude" || updOut.GroupPlatform != "anthropic" || updOut.GroupName != "Anthropic 主力" {
		t.Fatalf("unexpected update response: err=%v out=%+v body=%s", err, updOut, wUpd.Body.String())
	}

	// 验证原密钥未被破坏
	k, ok := findKeyByID(addOut.ID)
	if !ok || k.Key != fakeKey || k.Label != "新备注-Claude" || k.GroupPlatform != "anthropic" {
		t.Fatalf("key state mismatch after update: ok=%v k=%+v", ok, k)
	}

	// 不存在的 KEY 返回 404
	w404 := postJSON("/api/key/update", map[string]any{"id": "non-existent-id", "label": "x"})
	if w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing key, got %d %s", w404.Code, w404.Body.String())
	}
}
