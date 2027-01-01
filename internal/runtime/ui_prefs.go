package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
)

// ---------- 1. 磁盘持久化 UI 偏好（彻底根治随机端口 / WebView2 清理导致 localStorage 丢失） ----------

const (
	uiPrefsFileName     = "ui-prefs.json"
	billingCacheFile    = "billing_cache.json"
	maxUIPrefsBodyBytes = 256 << 10
	maxUIPrefsKeys      = 64
)

var (
	uiPrefsMu       sync.Mutex
	billingCacheMu  sync.Mutex
	quotaPollerMu   sync.Mutex
	quotaPollerStop chan struct{}
)

func uiPrefsPath() string {
	return filepath.Join(appData(), appName, uiPrefsFileName)
}

func loadUIPrefsLocked() map[string]string {
	out := map[string]string{}
	raw, err := os.ReadFile(uiPrefsPath())
	if err != nil || len(raw) == 0 {
		return out
	}
	var doc map[string]string
	if json.Unmarshal(raw, &doc) == nil && doc != nil {
		for k, v := range doc {
			if strings.TrimSpace(k) != "" {
				out[k] = v
			}
		}
	}
	return out
}

func saveUIPrefsLocked(prefs map[string]string) error {
	p := uiPrefsPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(p, raw, 0o600)
}

func apiUIPrefs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method == http.MethodGet {
		uiPrefsMu.Lock()
		prefs := loadUIPrefsLocked()
		uiPrefsMu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    true,
			"prefs": prefs,
		})
		return
	}
	var req struct {
		Set    map[string]string `json:"set"`
		Delete []string          `json:"delete"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, maxUIPrefsBodyBytes)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	uiPrefsMu.Lock()
	prefs := loadUIPrefsLocked()
	for _, k := range req.Delete {
		delete(prefs, strings.TrimSpace(k))
	}
	for k, v := range req.Set {
		ck := strings.TrimSpace(k)
		if ck == "" || len(ck) > 120 || len(v) > 65536 {
			continue
		}
		if _, exists := prefs[ck]; !exists && len(prefs) >= maxUIPrefsKeys {
			continue
		}
		prefs[ck] = v
	}
	err := saveUIPrefsLocked(prefs)
	uiPrefsMu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"count": len(prefs),
	})
}

// ---------- 2. 0ms API Key 余额本地缓存（无密钥、仅展示字段，打开页面秒出数字再后台刷新） ----------

type cachedBillingItem struct {
	CachedAt int64          `json:"cachedAt"`
	Billing  map[string]any `json:"billing"`
}

func billingCachePath() string {
	return filepath.Join(appData(), appName, billingCacheFile)
}

func loadBillingCacheLocked() map[string]cachedBillingItem {
	out := map[string]cachedBillingItem{}
	raw, err := os.ReadFile(billingCachePath())
	if err != nil || len(raw) == 0 {
		return out
	}
	var doc map[string]cachedBillingItem
	if json.Unmarshal(raw, &doc) == nil && doc != nil {
		out = doc
	}
	return out
}

func saveCachedBillingEntry(keyID string, res billingSummary) {
	kid := strings.TrimSpace(keyID)
	if kid == "" || !res.OK {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return
	}
	billingCacheMu.Lock()
	defer billingCacheMu.Unlock()
	cache := loadBillingCacheLocked()
	cache[kid] = cachedBillingItem{
		CachedAt: time.Now().Unix(),
		Billing:  m,
	}
	p := billingCachePath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if out, err := json.MarshalIndent(cache, "", "  "); err == nil {
		_ = fsutil.AtomicWriteFile(p, out, 0o600)
	}
}

func apiBillingCache(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	billingCacheMu.Lock()
	cache := loadBillingCacheLocked()
	billingCacheMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"items": cache,
	})
}

// ---------- 3. 最近运行日志回填（轻量模式重建主窗后运行日志抽屉不再空白） ----------

type recentLogLine struct {
	TS    string `json:"ts"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

func parseRecentLogTimestamp(ln string) (ts, text string) {
	// 1. Bracketed format: [2027-01-01 12:00:01] msg  or  [12:00:01] msg
	if strings.HasPrefix(ln, "[") {
		if end := strings.Index(ln, "]"); end > 1 && end <= 26 {
			rawTs := strings.TrimSpace(ln[1:end])
			if len(rawTs) >= 8 {
				ts = rawTs[len(rawTs)-8:]
			} else {
				ts = rawTs
			}
			return ts, strings.TrimSpace(ln[end+1:])
		}
	}
	// 2. Bare HH:MM:SS prefix: "13:06:15 通道节点：..."
	if len(ln) >= 9 && ln[2] == ':' && ln[5] == ':' && (ln[8] == ' ' || ln[8] == '\t') {
		allDigit := true
		for _, idx := range []int{0, 1, 3, 4, 6, 7} {
			if ln[idx] < '0' || ln[idx] > '9' {
				allDigit = false
				break
			}
		}
		if allDigit {
			return ln[:8], strings.TrimSpace(ln[9:])
		}
	}
	// 3. Bare YYYY-MM-DD HH:MM:SS prefix
	if len(ln) >= 20 && ln[4] == '-' && ln[7] == '-' && ln[13] == ':' && ln[16] == ':' && (ln[19] == ' ' || ln[19] == '\t') {
		return ln[11:19], strings.TrimSpace(ln[20:])
	}
	return "", ln
}

func classifyRecentLogLevel(text string) string {
	low := strings.ToLower(text)
	if strings.Contains(low, "失败") ||
		strings.Contains(low, "错误") ||
		strings.Contains(low, "异常") ||
		strings.Contains(low, "[err]") ||
		strings.Contains(low, "err:") ||
		strings.Contains(low, "error") ||
		strings.Contains(low, "fatal") ||
		strings.Contains(low, "panic") {
		return "err"
	}
	if strings.Contains(low, "警告") ||
		strings.Contains(low, "warn") ||
		strings.Contains(low, "偏低") ||
		strings.Contains(low, "超时") ||
		strings.Contains(low, "timeout") {
		return "warn"
	}
	if strings.Contains(low, "已") || strings.Contains(low, "成功") || strings.Contains(low, " ok") || strings.HasSuffix(low, "ok") {
		return "ok"
	}
	return "dim"
}

func apiLogsRecent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	logPath := filepath.Join(appData(), appName, "app.log")
	raw, err := os.ReadFile(logPath)
	if err != nil || len(raw) == 0 {
		raw, _ = os.ReadFile(filepath.Join(appData(), appName, sidecarLogName))
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var out []recentLogLine
	for i := len(lines) - 1; i >= 0 && len(out) < 80; i-- {
		ln := strings.TrimSpace(lines[i])
		if ln == "" {
			continue
		}
		ts, text := parseRecentLogTimestamp(ln)
		lvl := classifyRecentLogLevel(text)
		out = append(out, recentLogLine{TS: ts, Level: lvl, Text: text})
	}
	// Reverse back to chronological order
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"lines": out,
	})
}

// ---------- 4. 官方账号后台低频额度巡检与桌宠主动播报（低水位预警 + 满血回笼欢呼） ----------

func startOfficialQuotaBackgroundPoller() {
	quotaPollerMu.Lock()
	if quotaPollerStop != nil {
		quotaPollerMu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	quotaPollerStop = stopCh
	quotaPollerMu.Unlock()

	go func() {
		lastMinPct := map[string]int{}
		select {
		case <-time.After(90 * time.Second):
		case <-stopCh:
			return
		}
		pollOnce := func() {
			svc := getAccountsService()
			views, _ := svc.CollectOfficialAccountsPublicState()
			if len(views) == 0 {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
			defer cancel()
			for _, v := range views {
				if !v.Active {
					continue
				}
				if _, ok := lastMinPct[v.ID]; !ok && v.Quota != nil && len(v.Quota.Buckets) > 0 {
					m := 100
					for _, b := range v.Quota.Buckets {
						if b.RemainingPct < m {
							m = b.RemainingPct
						}
					}
					lastMinPct[v.ID] = m
				}
				refreshed, err := svc.RefreshSingleOfficialAccountQuota(ctx, v.ID)
				if err != nil || refreshed == nil || len(refreshed.Buckets) == 0 {
					continue
				}
				curMin := 100
				for _, b := range refreshed.Buckets {
					if b.RemainingPct < curMin {
						curMin = b.RemainingPct
					}
				}
				prevMin, hadPrev := lastMinPct[v.ID]
				lastMinPct[v.ID] = curMin
				if !hadPrev {
					continue
				}
				acctName := v.Label
				if acctName == "" {
					acctName = v.Email
				}
				if acctName == "" {
					acctName = v.Platform
				}
				if prevMin >= 20 && curMin < 20 {
					EmitPetEvent(
						"low_balance",
						"额度偏低预警",
						fmt.Sprintf("%s（%s）剩余配额仅 %d%%，建议切换备用号接力~", v.Platform, acctName, curMin),
						map[string]any{"platform": v.Platform, "accountId": v.ID, "remainingPct": curMin},
					)
				} else if prevMin < 50 && curMin >= 95 {
					EmitPetEvent(
						"quota_reset",
						"额度满血回笼",
						fmt.Sprintf("%s（%s）配额已重置至 %d%%，随时满火力开工~", v.Platform, acctName, curMin),
						map[string]any{"platform": v.Platform, "accountId": v.ID, "remainingPct": curMin},
					)
				}
			}
		}

		pollOnce()
		ticker := time.NewTicker(20 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				pollOnce()
			case <-stopCh:
				return
			}
		}
	}()
}

func stopOfficialQuotaBackgroundPoller() {
	quotaPollerMu.Lock()
	ch := quotaPollerStop
	quotaPollerStop = nil
	quotaPollerMu.Unlock()
	if ch != nil {
		close(ch)
	}
}
