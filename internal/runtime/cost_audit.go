package runtime

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/costaudit"
)

var (
	costAuditMu        sync.Mutex
	costAuditLedger    *costaudit.Ledger
	costAuditScheduler *costaudit.IQScheduler
)

func costAuditBaseDir() string {
	return filepath.Join(appData(), appName, "cost-audit")
}

func getCostAuditLedger() *costaudit.Ledger {
	costAuditMu.Lock()
	defer costAuditMu.Unlock()
	if costAuditLedger == nil {
		costAuditLedger = costaudit.NewLedger(costAuditBaseDir())
	}
	return costAuditLedger
}

func getCostAuditScheduler() *costaudit.IQScheduler {
	costAuditMu.Lock()
	defer costAuditMu.Unlock()
	if costAuditScheduler == nil {
		costAuditScheduler = costaudit.NewIQScheduler(
			costAuditBaseDir(),
			&http.Client{Timeout: 35 * time.Second},
			resolveCostAuditCredentials,
			func(entry costaudit.IQMonitorEntry, reason string) {
				label := firstNonEmpty(entry.KeyLabel, entry.SiteHost, entry.KeyID)
				EmitPetEvent("task_error", "智商/首字巡检预警 · "+label, reason, map[string]any{
					"keyId":  entry.KeyID,
					"model":  entry.Model,
					"reason": reason,
				})
			},
		)
	}
	return costAuditScheduler
}

func startCostAuditScheduler() {
	getCostAuditScheduler().Start()
}

func stopCostAuditScheduler() {
	costAuditMu.Lock()
	sched := costAuditScheduler
	costAuditMu.Unlock()
	if sched != nil {
		sched.Stop()
	}
}

func resolveCostAuditCredentials(keyID string) (costaudit.ResolvedKeyCredentials, bool) {
	k, ok := findKeyByID(keyID)
	if !ok {
		return costaudit.ResolvedKeyCredentials{}, false
	}
	ep := endpointForKeyEntry(k)
	return costaudit.ResolvedKeyCredentials{
		BaseURL:  ep,
		APIKey:   strings.TrimSpace(k.Key),
		KeyLabel: strings.TrimSpace(k.Label),
		SiteHost: stripURLHost(ep),
	}, true
}

func stripURLHost(ep string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(ep), "https://"), "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		return s[:idx]
	}
	return s
}

func resolveBillingKeyEntry(r *http.Request) (keyEntry, bool) {
	if r != nil {
		if keyID := strings.TrimSpace(r.URL.Query().Get("keyId")); keyID != "" {
			if k, ok := findKeyByID(keyID); ok {
				return k, true
			}
		}
		if pid := strings.TrimSpace(r.URL.Query().Get("platform")); pid != "" {
			if k, ok := resolvePlatformKeyEntry(pid); ok && strings.TrimSpace(k.ID) != "" {
				return k, true
			}
		}
	}
	if k, ok := resolvePlatformKeyEntry("antigravity"); ok && strings.TrimSpace(k.ID) != "" {
		return k, true
	}
	setMu.Lock()
	curID := cfg.CurrentID
	setMu.Unlock()
	if curID != "" {
		if k, ok := findKeyByID(curID); ok {
			return k, true
		}
	}
	return keyEntry{}, false
}

func recordPassiveBillingSnapshot(r *http.Request, ep string, res billingSummary) {
	if !res.OK {
		return
	}
	k, ok := resolveBillingKeyEntry(r)
	if !ok || strings.TrimSpace(k.ID) == "" {
		return
	}
	snap := costaudit.BalanceSnapshot{
		Timestamp:    time.Now().Unix(),
		KeyID:        k.ID,
		KeyLabel:     strings.TrimSpace(k.Label),
		SiteHost:     stripURLHost(ep),
		Source:       "sub2api",
		BalanceUSD:   res.BalanceUSD,
		QuotaUsedUSD: res.QuotaUsedUSD,
	}
	if res.TodayCost > 0 {
		tc := res.TodayCost
		snap.TodayActualCostUSD = &tc
	}
	if res.HasCacheStat {
		ch := res.CacheHitRate
		snap.UpstreamCacheHitPct = &ch
	}
	if snap.BalanceUSD == nil && snap.QuotaUsedUSD == nil && snap.TodayActualCostUSD == nil && snap.UpstreamCacheHitPct == nil {
		return
	}
	_ = getCostAuditLedger().RecordSnapshot(snap)
}

func apiCostAuditState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	keyID := strings.TrimSpace(r.URL.Query().Get("keyId"))
	ledger := getCostAuditLedger()
	sched := getCostAuditScheduler()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                     true,
		"reports":                ledger.ListReports(keyID),
		"reconciliation":         ledger.SummarizeReconciliation(),
		"monitors":               sched.ListMonitors(),
		"defaultIntervalMinutes": costaudit.DefaultIQMonitorIntervalMinutes,
		"iqQuestions":            costaudit.DefaultIQQuestions,
	})
}

func apiCostAuditRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		KeyID              string  `json:"keyId"`
		Model              string  `json:"model"`
		Protocol           string  `json:"protocol"`
		NominalMultiplier  float64 `json:"nominalMultiplier"`
		QuotaCNYRate       float64 `json:"quotaCnyRate"`
		TestCache          *bool   `json:"testCache"`
		TestIQ             bool    `json:"testIq"`
		TestFakeFirstToken bool    `json:"testFakeFirstToken"`
		SkipCostProbe      bool    `json:"skipCostProbe"`
		SaveKeyMeta        bool    `json:"saveKeyMeta"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}

	var target keyEntry
	var found bool
	if kid := strings.TrimSpace(body.KeyID); kid != "" {
		target, found = findKeyByID(kid)
	}
	if !found {
		setMu.Lock()
		curID := cfg.CurrentID
		setMu.Unlock()
		if curID != "" {
			target, found = findKeyByID(curID)
		}
	}
	if !found || strings.TrimSpace(target.Key) == "" {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到可核验的本地 API Key"})
		return
	}

	nominal := body.NominalMultiplier
	if nominal <= 0 {
		if target.NominalMultiplier > 0 {
			nominal = target.NominalMultiplier
		} else {
			nominal = 1.0
		}
	}
	cnyRate := body.QuotaCNYRate
	if cnyRate <= 0 && target.QuotaCNYRate > 0 {
		cnyRate = target.QuotaCNYRate
	}
	if body.SaveKeyMeta {
		setMu.Lock()
		for i := range cfg.Keys {
			if cfg.Keys[i].ID == target.ID {
				cfg.Keys[i].NominalMultiplier = nominal
				if body.QuotaCNYRate >= 0 {
					cfg.Keys[i].QuotaCNYRate = body.QuotaCNYRate
					cnyRate = body.QuotaCNYRate
				}
				break
			}
		}
		setMu.Unlock()
		saveSettings()
	}

	testCache := true
	if body.TestCache != nil {
		testCache = *body.TestCache
	}
	model := strings.TrimSpace(body.Model)
	if model == "" {
		model = strings.TrimSpace(target.Model)
	}
	proto := strings.TrimSpace(body.Protocol)
	if proto == "" {
		proto = strings.TrimSpace(target.Protocol)
	}
	if proto == "" && strings.EqualFold(target.GroupPlatform, "anthropic") {
		proto = "anthropic"
	}

	ep := endpointForKeyEntry(target)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	report := costaudit.RunAudit(ctx, costaudit.ProbeRequest{
		KeyID:              target.ID,
		KeyLabel:           strings.TrimSpace(target.Label),
		KeyMask:            maskKey(target.Key),
		BaseURL:            ep,
		APIKey:             strings.TrimSpace(target.Key),
		Model:              model,
		Protocol:           proto,
		NominalMultiplier:  nominal,
		QuotaCNYRate:       cnyRate,
		TestCache:          testCache,
		TestIQ:             body.TestIQ,
		TestFakeFirstToken: body.TestFakeFirstToken,
		SkipCostProbe:      body.SkipCostProbe,
	}, nil)

	ledger := getCostAuditLedger()
	if report.OK {
		_ = ledger.SaveReport(report)
	}
	if report.HealthStatus == "abnormal" {
		label := firstNonEmpty(target.Label, report.SiteHost, target.ID)
		EmitPetEvent("task_error", "实扣/智商核验异常 · "+label, report.VerdictTitle, map[string]any{
			"keyId": target.ID,
			"model": report.Model,
		})
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             report.OK,
		"error":          report.Error,
		"report":         report,
		"reconciliation": ledger.SummarizeReconciliation(),
		"monitors":       getCostAuditScheduler().ListMonitors(),
	})
}

func apiCostAuditMonitor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		Action             string `json:"action"` // "upsert" | "remove" | "run_now"
		KeyID              string `json:"keyId"`
		Model              string `json:"model"`
		Protocol           string `json:"protocol"`
		Enabled            bool   `json:"enabled"`
		IntervalMinutes    int    `json:"intervalMinutes"`
		TestFakeFirstToken bool   `json:"testFakeFirstToken"`
		RunNow             bool   `json:"runNow"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	keyID := strings.TrimSpace(body.KeyID)
	if keyID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少 keyId"})
		return
	}

	sched := getCostAuditScheduler()
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action == "" {
		action = "upsert"
	}

	switch action {
	case "remove":
		if err := sched.RemoveMonitor(keyID); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "monitors": sched.ListMonitors()})

	case "run_now":
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		entry, err := sched.RunNow(ctx, keyID)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "monitor": entry, "monitors": sched.ListMonitors()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "monitor": entry, "monitors": sched.ListMonitors()})

	default:
		k, ok := findKeyByID(keyID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的本地 KEY"})
			return
		}
		model := strings.TrimSpace(body.Model)
		if model == "" {
			model = strings.TrimSpace(k.Model)
		}
		proto := strings.TrimSpace(body.Protocol)
		if proto == "" {
			proto = strings.TrimSpace(k.Protocol)
		}
		if proto == "" && strings.EqualFold(k.GroupPlatform, "anthropic") {
			proto = "anthropic"
		}
		ep := endpointForKeyEntry(k)
		entry, err := sched.UpsertMonitor(
			k.ID,
			strings.TrimSpace(k.Label),
			stripURLHost(ep),
			model,
			proto,
			body.Enabled,
			body.IntervalMinutes,
			body.TestFakeFirstToken,
		)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if body.RunNow && body.Enabled {
			ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
			defer cancel()
			if ran, runErr := sched.RunNow(ctx, k.ID); runErr == nil {
				entry = ran
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       true,
			"monitor":  entry,
			"monitors": sched.ListMonitors(),
		})
	}
}
