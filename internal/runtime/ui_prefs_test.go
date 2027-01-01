package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUIPrefsBillingCacheAndLogsRecent(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	// 1. UI prefs POST + GET + delete roundtrip
	postBody, _ := json.Marshal(map[string]any{
		"set": map[string]string{
			"ohlao_ui_appearance_v3": `{"theme":"paper","mode":"dark"}`,
			"ohlao_nav_state_v1":     `{"activeTab":"providers"}`,
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/ui-prefs", bytes.NewReader(postBody))
	apiUIPrefs(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/ui-prefs status=%d body=%s", rec.Code, rec.Body.String())
	}

	recGet := httptest.NewRecorder()
	apiUIPrefs(recGet, httptest.NewRequest(http.MethodGet, "/api/ui-prefs", nil))
	var getResp struct {
		OK    bool              `json:"ok"`
		Prefs map[string]string `json:"prefs"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &getResp); err != nil || !getResp.OK {
		t.Fatalf("GET /api/ui-prefs failed: %v body=%s", err, recGet.Body.String())
	}
	if getResp.Prefs["ohlao_nav_state_v1"] != `{"activeTab":"providers"}` {
		t.Fatalf("unexpected persisted nav pref: %+v", getResp.Prefs)
	}

	delBody, _ := json.Marshal(map[string]any{"delete": []string{"ohlao_nav_state_v1"}})
	recDel := httptest.NewRecorder()
	apiUIPrefs(recDel, httptest.NewRequest(http.MethodPost, "/api/ui-prefs", bytes.NewReader(delBody)))
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete ui-prefs failed: %d", recDel.Code)
	}
	recGet2 := httptest.NewRecorder()
	apiUIPrefs(recGet2, httptest.NewRequest(http.MethodGet, "/api/ui-prefs", nil))
	var getResp2 struct {
		OK    bool              `json:"ok"`
		Prefs map[string]string `json:"prefs"`
	}
	_ = json.Unmarshal(recGet2.Body.Bytes(), &getResp2)
	if _, exists := getResp2.Prefs["ohlao_nav_state_v1"]; exists {
		t.Fatalf("expected deleted pref to be removed, got %+v", getResp2.Prefs)
	}

	// 2. Billing cache write + read
	used := 12.5
	remain := 87.5
	saveCachedBillingEntry("k_demo_1", billingSummary{
		OK:           true,
		Mode:         "wallet",
		Primary:      "$87.50",
		Detail:       "已用 $12.50",
		UsedUSD:      &used,
		RemainingUSD: &remain,
	})
	recBill := httptest.NewRecorder()
	apiBillingCache(recBill, httptest.NewRequest(http.MethodGet, "/api/billing/cache", nil))
	var billResp struct {
		OK    bool                         `json:"ok"`
		Items map[string]cachedBillingItem `json:"items"`
	}
	if err := json.Unmarshal(recBill.Body.Bytes(), &billResp); err != nil || !billResp.OK {
		t.Fatalf("GET /api/billing/cache failed: %v", err)
	}
	if _, ok := billResp.Items["k_demo_1"]; !ok {
		t.Fatalf("expected cached billing entry k_demo_1, got %+v", billResp.Items)
	}

	// 3. Recent logs backfill (both bracketed and bare HH:MM:SS timestamps, and "cherry" must not false-trigger err)
	logDir := filepath.Join(appData(), appName)
	_ = os.MkdirAll(logDir, 0o700)
	_ = os.WriteFile(filepath.Join(logDir, "app.log"), []byte("[2027-01-01 12:00:01] 已切换到 Codex 账号\n13:06:15 通道节点：https://api.ohlaoai.com (157ms)\n17:14:55 已下发外观配置 (all) 至 12 个客户端：antigravity, cursor, cherry, codex\n[2027-01-01 12:00:02] 余额偏低警告\n[2027-01-01 12:00:03] 同步失败 timeout\n"), 0o600)
	recLog := httptest.NewRecorder()
	apiLogsRecent(recLog, httptest.NewRequest(http.MethodGet, "/api/logs/recent", nil))
	var logResp struct {
		OK    bool            `json:"ok"`
		Lines []recentLogLine `json:"lines"`
	}
	if err := json.Unmarshal(recLog.Body.Bytes(), &logResp); err != nil || !logResp.OK {
		t.Fatalf("GET /api/logs/recent failed: %v", err)
	}
	if len(logResp.Lines) != 5 ||
		logResp.Lines[0].Level != "ok" ||
		logResp.Lines[1].TS != "13:06:15" || logResp.Lines[1].Level != "dim" ||
		logResp.Lines[2].TS != "17:14:55" || logResp.Lines[2].Level != "ok" ||
		logResp.Lines[3].Level != "warn" ||
		logResp.Lines[4].Level != "err" {
		t.Fatalf("unexpected parsed log lines: %+v", logResp.Lines)
	}

	// 4. Verify withSecurity middleware accepts GET/POST /api/ui-prefs, GET /api/billing/cache, GET /api/logs/recent
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ui-prefs", apiUIPrefs)
	mux.HandleFunc("/api/billing/cache", apiBillingCache)
	mux.HandleFunc("/api/logs/recent", apiLogsRecent)
	secured := withSecurity("127.0.0.1:48765", mux)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/ui-prefs", ""},
		{http.MethodPost, "/api/ui-prefs", `{"set":{"ohlao_test_mw":"1"}}`},
		{http.MethodGet, "/api/billing/cache", ""},
		{http.MethodGet, "/api/logs/recent", ""},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:48765"+tc.path, bytes.NewBufferString(tc.body))
		r.Host = "127.0.0.1:48765"
		r.Header.Set("X-AG-Token", sessionToken)
		if tc.method == http.MethodPost {
			r.Header.Set("Origin", "http://127.0.0.1:48765")
		}
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("withSecurity %s %s expected 200, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
